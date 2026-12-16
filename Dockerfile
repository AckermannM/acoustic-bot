# syntax=docker/dockerfile:1

# The acoustic-bot image: the Go binary with the web UI embedded, an LGPL
# build of FFmpeg and yt-dlp from PyPI (PRD 3.4), with its challenge solver
# scripts and Deno to run them. Built natively per
# architecture (linux/amd64, linux/arm64); see .github/workflows/image.yml.

ARG ALPINE_VERSION=3.24
ARG GO_VERSION=1.27.4
ARG NODE_VERSION=24.23.0
ARG FFMPEG_VERSION=9.1
ARG FFMPEG_SHA256=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433

# --- Web UI -----------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine${ALPINE_VERSION} AS web
WORKDIR /src/web
# corepack runs the pnpm version pinned in package.json's packageManager.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
# The bundled Inter font is OFL-1.1, whose text must ship with it.
RUN pnpm run build \
    && mkdir -p /out/notice \
    && cp -L node_modules/@fontsource-variable/inter/LICENSE /out/notice/Inter-OFL.txt

# --- Go binary --------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine${ALPINE_VERSION} AS go
ARG TARGETOS TARGETARCH
# The release version without its v (docs/releasing.md), or sha-<commit>.
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist/ui ./web/dist/ui
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/acoustic-bot ./cmd/acoustic-bot

# --- FFmpeg, LGPL build -----------------------------------------------------
# Built from the release tarball so the licence is ours to control: Alpine's
# and Debian's packages are built with --enable-gpl.
FROM alpine:${ALPINE_VERSION} AS ffmpeg
ARG FFMPEG_VERSION FFMPEG_SHA256
RUN apk add --no-cache build-base nasm pkgconf opus-dev gnutls-dev zlib-dev
WORKDIR /build
ADD --checksum=sha256:${FFMPEG_SHA256} \
    https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz ffmpeg.tar.xz
RUN tar -xJf ffmpeg.tar.xz --strip-components=1
# No --enable-gpl, --enable-nonfree or --enable-version3: LGPL-2.1-or-later.
# --disable-autodetect keeps optional (possibly GPL) libraries out unless
# listed here.
RUN ./configure \
        --prefix=/opt/ffmpeg \
        --disable-autodetect \
        --disable-debug \
        --disable-doc \
        --disable-ffplay \
        --disable-avdevice \
        --enable-libopus \
        --enable-gnutls \
        --enable-zlib \
    && make -j"$(nproc)" \
    && make install \
    && ./ffmpeg -L | grep -q 'GNU Lesser General Public' \
    && mkdir -p /opt/notice \
    && cp COPYING.LGPLv2.1 LICENSE.md /opt/notice/ \
    && mv ffmpeg.tar.xz /opt/notice/ffmpeg-${FFMPEG_VERSION}.tar.xz \
    && { echo "Source: ffmpeg-${FFMPEG_VERSION}.tar.xz in this directory, from https://ffmpeg.org/releases/"; \
         echo "SHA-256: ${FFMPEG_SHA256}"; \
         echo "Modifications: none"; \
         echo "Configure flags: $(/opt/ffmpeg/bin/ffmpeg -hide_banner -buildconf | tr -s ' \n' ' ')"; \
       } > /opt/notice/SOURCE

# --- yt-dlp from PyPI -------------------------------------------------------
# With its challenge solver scripts (yt-dlp-ejs), which the runtime image's
# Deno runs: without them yt-dlp can't solve YouTube's JS challenges, and
# YouTube refuses some formats with HTTP 403.
FROM alpine:${ALPINE_VERSION} AS ytdlp
RUN apk add --no-cache python3
COPY docker/yt-dlp-requirements.txt /tmp/requirements.txt
# The scripts bundle astring (MIT) and meriyah (ISC); their names, copyright
# lines and licence texts in full are the header comment of lib.min.js.
RUN python3 -m venv /opt/yt-dlp \
    && /opt/yt-dlp/bin/pip install --no-cache-dir --no-deps --require-hashes -r /tmp/requirements.txt \
    && mkdir -p /opt/notice/yt-dlp /opt/notice/yt-dlp-ejs \
    && site=$(echo /opt/yt-dlp/lib/python3*/site-packages) \
    && /opt/yt-dlp/bin/yt-dlp --version > /opt/notice/yt-dlp/VERSION \
    && cp "$site"/yt_dlp-*.dist-info/licenses/LICENSE /opt/notice/yt-dlp/LICENSE \
    && /opt/yt-dlp/bin/python -c 'import importlib.metadata as m; print(m.version("yt-dlp-ejs"))' > /opt/notice/yt-dlp-ejs/VERSION \
    && cp "$site"/yt_dlp_ejs-*.dist-info/licenses/LICENSE /opt/notice/yt-dlp-ejs/LICENSE \
    && awk '{ print } /\*\// { exit }' "$site"/yt_dlp_ejs/yt/solver/lib.min.js > /opt/notice/yt-dlp-ejs/BUNDLED-LICENCES.txt \
    && grep -q 'Name: astring' /opt/notice/yt-dlp-ejs/BUNDLED-LICENCES.txt \
    && grep -q 'Permission is hereby granted, free of charge' /opt/notice/yt-dlp-ejs/BUNDLED-LICENCES.txt \
    && grep -q 'Name: meriyah' /opt/notice/yt-dlp-ejs/BUNDLED-LICENCES.txt \
    && grep -q 'Permission to use, copy, modify, and/or distribute' /opt/notice/yt-dlp-ejs/BUNDLED-LICENCES.txt

# --- Runtime ----------------------------------------------------------------
FROM alpine:${ALPINE_VERSION}
# yt-dlp finds Deno on the PATH and runs YouTube's challenges in it,
# sandboxed. Deno's PyPI wheel is for glibc, so it comes from Alpine.
RUN apk add --no-cache ca-certificates tzdata python3 deno opus gnutls zlib \
    && addgroup -S -g 10001 acoustic \
    && adduser -S -D -H -u 10001 -G acoustic acoustic \
    && mkdir -p /data && chown acoustic:acoustic /data

COPY --from=ffmpeg /opt/ffmpeg/bin/ffmpeg /opt/ffmpeg/bin/ffprobe /usr/local/bin/
COPY --from=ytdlp /opt/yt-dlp /opt/yt-dlp
RUN ln -s /opt/yt-dlp/bin/yt-dlp /usr/local/bin/yt-dlp
COPY --from=go /out/acoustic-bot /usr/local/bin/acoustic-bot

COPY LICENSE docker/NOTICE /usr/share/doc/acoustic-bot/
COPY --from=ffmpeg /opt/notice/ /usr/share/doc/acoustic-bot/ffmpeg/
COPY --from=ytdlp /opt/notice/ /usr/share/doc/acoustic-bot/
COPY --from=web /out/notice/ /usr/share/doc/acoustic-bot/fonts/

USER acoustic
ENV ACOUSTIC_BOT_DATA_DIR=/data \
    ACOUSTIC_BOT_LISTEN=:8080
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
    CMD ["acoustic-bot", "healthcheck"]
ENTRYPOINT ["acoustic-bot"]
CMD ["serve"]
