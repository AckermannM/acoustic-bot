# syntax=docker/dockerfile:1

# The acoustic-bot image: the Go binary with the web UI embedded, an LGPL
# build of FFmpeg and yt-dlp from PyPI (PRD 3.4). Built natively per
# architecture (linux/amd64, linux/arm64); see .github/workflows/image.yml.
#
# Base images are pinned by tag and digest, which Renovate keeps current
# (.github/renovate.json5). FFmpeg is updated by hand: docs/releasing.md.

ARG FFMPEG_VERSION=9.1
ARG FFMPEG_SHA256=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433

# --- Web UI -----------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:24.23.0-alpine3.24@sha256:da569d43a16b0fb87cfd57abdbf55e8bf7175a19683ebca4328bbddb68061a4c AS web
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
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS go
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
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS ffmpeg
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
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS ytdlp
RUN apk add --no-cache python3
COPY docker/yt-dlp-requirements.txt /tmp/requirements.txt
RUN python3 -m venv /opt/yt-dlp \
    && /opt/yt-dlp/bin/pip install --no-cache-dir --no-deps --require-hashes -r /tmp/requirements.txt \
    && mkdir -p /opt/notice \
    && /opt/yt-dlp/bin/yt-dlp --version > /opt/notice/VERSION \
    && cp /opt/yt-dlp/lib/python3*/site-packages/yt_dlp-*.dist-info/licenses/LICENSE /opt/notice/LICENSE

# --- Runtime ----------------------------------------------------------------
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN apk add --no-cache ca-certificates tzdata python3 opus gnutls zlib \
    && addgroup -S -g 10001 acoustic \
    && adduser -S -D -H -u 10001 -G acoustic acoustic \
    && mkdir -p /data && chown acoustic:acoustic /data

COPY --from=ffmpeg /opt/ffmpeg/bin/ffmpeg /opt/ffmpeg/bin/ffprobe /usr/local/bin/
COPY --from=ytdlp /opt/yt-dlp /opt/yt-dlp
RUN ln -s /opt/yt-dlp/bin/yt-dlp /usr/local/bin/yt-dlp
COPY --from=go /out/acoustic-bot /usr/local/bin/acoustic-bot

COPY LICENSE docker/NOTICE /usr/share/doc/acoustic-bot/
COPY --from=ffmpeg /opt/notice/ /usr/share/doc/acoustic-bot/ffmpeg/
COPY --from=ytdlp /opt/notice/ /usr/share/doc/acoustic-bot/yt-dlp/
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
