# Releasing

Pushing a version tag releases. The tag is the version's only source: there is no VERSION file.

## Versions

- [SemVer](https://semver.org/). Every 0.x release is a beta, `vX.Y.Z-beta.N`, and each PRD phase shipped bumps the minor. 1.0.0 needs PRD v1 complete *and* proven; it doesn't follow by itself. Plain versions, `vX.Y.Z`, start at 1.0.0.
- One version for everything: the Host, the Egress and the Stream Deck plugin. The binaries get it through `-ldflags "-X main.version=…"` (the `VERSION` build argument of both Dockerfiles), so `acoustic-bot version`, `/api/v1/about` and `acoustic-bot-egress version` report it. The plugin build stamps it into the packed manifest, which takes four parts: `X.Y.Z-beta.N` becomes `X.Y.Z.N`, and a plain `X.Y.Z` becomes `X.Y.Z.1000`, so it sorts after its betas. The `0.1.0.0` in the repo's manifest is a placeholder. N runs from 1 to 999.

## What a tag does

The [Image and release workflow](../.github/workflows/image.yml) runs on every `v*` tag. Before it builds or publishes anything, it refuses the tag unless:

1. it is `vMAJOR.MINOR.PATCH`, with an optional `-beta.N`;
2. the tagged commit is on `main`;
3. `CHANGELOG.md` has a section for the version;
4. `deploy/compose.yaml` and `deploy/egress/compose.yaml` pin exactly that version.

Checks 1, 3 and 4 are [`scripts/release.mjs`](../scripts/release.mjs). Its tests run with the Stream Deck plugin's (`pnpm run check` in `stream-deck/`), and CI checks on every pull request that the Compose files pin one version that has a changelog section. Then the workflow:

- builds both images for linux/amd64 and linux/arm64 with the version and smoke-tests them, builds the Stream Deck plugin and the standalone Egress binaries, and checks that each reports the version;
- publishes `ghcr.io/ackermannm/acoustic-bot` and `ghcr.io/ackermannm/acoustic-bot-egress` tagged with the exact version without the `v` (`0.1.0-beta.1`), plus `beta` and `latest`. Until 1.0 both follow the newest release. From 1.0, `latest` follows the newest plain release, along with `1` and `1.0`, and `beta` the newest beta;
- creates a GitHub Release, a **Pre-release** for a beta, whose notes are the version's changelog section. Attached: `io.github.ackermannm.acoustic-bot.streamDeckPlugin`, `acoustic-bot-egress-linux-amd64`, `acoustic-bot-egress-linux-arm64` and `SHA256SUMS`.

Between releases, running the workflow by hand on `main` still publishes `:main` and `:sha-<commit>`.

## Checklist

1. **CI is green on `main`.**
2. **A release-prep pull request** that moves the changelog's Unreleased entries into a new section, `## [X.Y.Z-beta.N] - YYYY-MM-DD`, and sets the exact version in both Compose files. The section is the release notes: write any change to `/api/v1` or the Companion App contract into it, and use absolute links, since relative ones break on the release page.
3. **The plugin smoke test** in [`stream-deck/README.md`](../stream-deck/README.md#smoke-test-before-a-release), with the plugin from that commit's CI run.
4. **Deploy that commit's `:main` to our Host**, after backing up the data volume ([deployment.md](deployment.md#upgrading-and-rolling-back)). Run the workflow by hand on `main` to publish it.
5. **Push an annotated tag** on that commit:

   ```sh
   git switch main && git pull
   git tag -a vX.Y.Z-beta.N -m "acoustic-bot X.Y.Z-beta.N"
   git push origin vX.Y.Z-beta.N
   ```

If the workflow refuses the tag, nothing was published: delete the tag (`git push origin :refs/tags/vX.Y.Z-beta.N` and `git tag -d vX.Y.Z-beta.N`), fix the cause on `main` and tag again.

## Dependency updates

[Renovate](https://docs.renovatebot.com/) opens a pull request for every dependency update, configured in [`.github/renovate.json5`](../.github/renovate.json5): Go modules and the Go toolchain, both pnpm packages, Node, the Docker base images, yt-dlp, the GitHub Actions, golangci-lint and go-licenses. It runs early on Monday mornings, opens at most 2 pull requests an hour and keeps at most 5 open; npm packages and Go modules wait 3 days after their release first. Its **Dependency Dashboard** issue lists everything pending. Dependabot only raises vulnerability alerts, and Renovate turns each into a security pull request straight away, whatever the schedule and limits.

Not updated by Renovate: the Stream Deck plugin's Node beyond major 20 (`stream-deck/.nvmrc`, the oldest Node OpenDeck runs plugins with), the image pins in `deploy/`, which release prep sets, and FFmpeg, [below](#updating-ffmpeg).

### Reviewing a Renovate pull request

Nothing merges by itself. For each pull request:

1. **Read the release notes** Renovate links, for breaking changes and anything that changes what acoustic-bot does.
2. **Wait for CI and the image builds to go green.** The image workflow builds both images for amd64 and arm64 and smoke-tests them, which catches a base image, FFmpeg or yt-dlp that no longer fits.
3. **Squash-merge it.**

At release prep, give the changelog a line for security fixes and for bumps people can notice at runtime: yt-dlp, FFmpeg, or a base image that fixes a CVE. Routine bumps get none.

### Updating FFmpeg

The image builds FFmpeg from its source tarball, pinned by version and SHA-256 in the `Dockerfile`, and updated by hand. A new release shows up on the Dependency Dashboard as a reminder; Renovate opens no pull request for it unless asked from there, and that one still needs the hash.

1. Pick the release from [ffmpeg.org/releases](https://ffmpeg.org/releases/) and download `ffmpeg-X.Y.tar.xz` with its `.asc` signature. Check the signature against FFmpeg's release key.
2. Set `ARG FFMPEG_VERSION` and `ARG FFMPEG_SHA256` (`sha256sum ffmpeg-X.Y.tar.xz`) in the `Dockerfile`. `scripts/image-smoke-test.sh` reads the version from there.
3. Open a pull request. The image workflow's smoke test checks that FFmpeg is still an LGPL build that encodes Opus and ships its source and notices.
