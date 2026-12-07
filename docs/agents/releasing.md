# Releasing — git tags, goreleaser, packages, container image

Releases are built in CI by goreleaser when a `v*.*.*` git tag is pushed. This doc covers the mechanics and the traps;
the gates a change must pass first are in [testing.md](testing.md).

    make tag version="v1.2.3"   # on main with a clean tree; (re)creates and pushes the tag

- `make tag` refuses unless you are on `main`, the tree has no unstaged changes, and the version looks like
  `v1.2.3` (optionally `-rc.1`). It **does not run `make verify`**: a release is cut from a `main` built from PRs that
  already passed the `go` and `webui` workflows (those run on PRs only, not on `main` or tags). It deletes and
  re-pushes an existing tag of the same name — never re-tag a version that has been published.
- `check-git-clean` uses `git diff --quiet`: untracked files do not block a tag (debt, in `TODO.md`).
- Never tag or push on your own; releasing is the maintainer's call.

## What the tag publishes (`.github/workflows/release.yml`)

Both jobs run `make package-ui` first, then goreleaser:

| Job | Config | Publishes |
|---|---|---|
| `linux + windows` | `.goreleaser.yaml` | the GitHub release; `videoconv_*` zips for linux (amd64 v1/v3, arm64) and windows (amd64 v1/v3); `videoconv` debs; `videoconv-spa.zip`; the container image |
| `macos` | `.goreleaser-darwin.yaml` | darwin zips (amd64, arm64), appended to the same release |

- **Pure Go, `CGO_ENABLED=0` everywhere**: static binaries with no glibc floor, cross-compiled from any host. Adding
  a CGO dependency breaks this; pick a pure-Go alternative (as with `gormdb/sqlite`, not `gormdb/sqlitecgo`).
- **GOAMD64 v1 and v3 only** on linux and windows (darwin builds v2 and v3): v1 runs on any x86-64 CPU; v4 would not
  start on CPUs without AVX-512.
- **Build metadata** goes in through `-ldflags -X github.com/AndresBott/videoconv/app/metainfo.{Version,BuildTime,ShaVer}`;
  keep the import path in both goreleaser configs in step with the module path.
- **The embedded UI is whatever `app/spa/files/ui` holds at build time**, so every release path keeps the
  `package-ui → goreleaser` order ([web-ui.md](web-ui.md)).

## Debian package (`zarf/packaging/`)

`/usr/bin/videoconv`; a dependency on the `ffmpeg` package, which provides the ffprobe load folder runs (and the
ffmpeg the transcode job will run); `/etc/videoconv/config.yaml` as a conffile (edits survive upgrades); a hardened systemd unit
(`videoconv.service`) running as the `videoconv` system user; the database under `/var/lib/videoconv`. A purge keeps
`/var/lib/videoconv`. Maintainer scripts: `preinstall.sh`, `postinstall.sh`, `preremove.sh`, `postremove.sh`.

## Container image (`zarf/docker/`)

`ghcr.io/andresbott/videoconv`, linux/amd64 + arm64: Alpine plus the prebuilt binary (not built inside the image)
and Alpine's `ffmpeg` (for ffprobe; it makes the image about 175 MB),
uid 1000, the database in the `/var/lib/videoconv` volume, the media in the `/data` volume (the folder picker's root), listening on `0.0.0.0:8080`. Docker image tags: the exact
version always; `MAJOR.MINOR` and `latest` only move on non-prerelease versions. The first push creates a
**private** package; making it public is a one-time step in the package settings.

## License

videoconv is licensed under LGPL-3.0 (`LICENSE`; `LGPL-3.0-only` in the package metadata). The license text ships in
every release archive, in the deb (`/usr/share/doc/videoconv/LICENSE`, plus the nfpm `license` field) and as the
image's `org.opencontainers.image.licenses` annotation. Changing the license means changing all of them.

## Try it locally

    make build                                               # current OS/arch into dist/, UI included
    make package-ui && goreleaser release --snapshot --clean # the whole release, nothing published
