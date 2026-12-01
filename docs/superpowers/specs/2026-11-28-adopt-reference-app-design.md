# Adopt reference-app as the videoconv skeleton

Date: 2026-11-28 · Branch: `web-ui`

## Intent

videoconv is becoming a web-based video conversion app with a UI. This first step lays the skeleton only: replace
the current CLI application layer with the server, web UI, docs, build and release setup of
`/home/bott/.datos/edit/programacion/bumbu/reference-app` (module `github.com/go-bumbu/reference-app`), stripped of
everything videoconv will not use. Video conversion features (wiring the transcoder into jobs, a conversion UI) come
in later steps, not in this one.

## Goals

- Delete the whole current `app/` layer: `app/cmd` (`run`, `init`, `probe`, root) and `app/videoconv` (incl. its
  config package and testdata).
- Keep the videoconv internal packages untouched in behaviour: `internal/ffmpegtranscode`, `internal/ffprobe`,
  `internal/tmpl` (and their testdata). They import nothing from `app/`; their only external deps are
  `Masterminds/sprig/v3` and `google/go-cmp` (tests).
- Copy every **git-tracked** file of reference-app into this repo (not `.git`, `.tokensave`, `coverage.out`,
  `node_modules`, build output).
- From the copy, remove:
  - **Notes and tags**: `internal/notes` (incl. tags/tagstore), notes/tags handlers and routes, spec paths, client
    code, web UI views/components/composables/libs/tests for notes, tags, note drag, tag tree, search.
  - **The whole auth layer**: `app/router/auth.go`, `keyauth.go`, the auth guard, `Auth` config section and its
    normalisation/logging, `go-bumbu/userauth` (headerauth, pat), API keys (`app/cmd/apikeys.go`,
    `handlers/apikeys.go`, the `/api/key/v0` mount, `libs/keyscope`, `libs/client/apikeys.go`, Settings → API keys
    UI), `/me` (handler, route, spec, UI profile menu), `app/reqctx` identity plumbing if nothing else uses it.
  - **Tenancy, completely** (decided): `internal/tenants`, `tenant_id` in job params, `jobs.Actor`, the
    "one waiting/running run per tenant and job" rule, tenant-isolation tests, tenant wording in docs/config.
- Keep the jobs runner: `internal/jobs` on `go-bumbu/tempo` (queue, scheduler, schedules, file logs, progress), the
  `/jobs` and `/job-runs` API, `libs/client/jobs.go`, and Settings → Jobs in the UI.
- Keep everything else reference-app provides: CLI `start`/`version`, layered config, structured logging, HTTP
  server with graceful shutdown, observability server, problem+json, request ids, OpenAPI contract tests + spectral,
  SQLite/Postgres via `go-bumbu/db/gormdb`, embedded SPA, Settings → Appearance and About, goreleaser/zarf/deb/docker,
  CI workflows, Makefile gates.

## Non-goals

- No video conversion job, no transcode/probe API, no conversion UI yet.
- No new features beyond reference-app minus the removed parts.
- No auth of any kind (not even `none` mode as a concept: the app simply has no identity).

## Anti-goals

- Leftover half-removed auth/tenant code: dead `Actor` structs, `tenant_id` params, `TODO replace` placeholders
  still saying `refapp`, docs describing tenancy or API keys.
- Changing the behaviour of the three kept internal packages.
- Losing reference-app's gates: after the change `make verify` must pass.

## Constraints

- Module path becomes `github.com/AndresBott/videoconv`; every import of `github.com/go-bumbu/reference-app/...` is
  rewritten. Go version follows reference-app (`go 1.26.0`); the merged `go.mod` keeps sprig (+ go-cmp for tests)
  and drops viper, logrus, spew and the old cobra pin (reference-app's cobra is used), then `go mod tidy`.
- Dependency direction stays `app/` → `internal/` → `libs/`; `internal/jobs` must not import the media packages
  (nothing needs to yet).
- `make verify` gates apply to the result: lint, license check (`zarf/allowedLicenses.json`; sprig and its deps must
  pass it — if one fails, stop and ask, do not widen the list silently), spectral, UI tests, and the 70% per-package
  coverage gate on `internal/` and `libs/`.
- **The media packages are temporarily outside the gates** (user decision, 2026-11-28). Today
  `internal/ffmpegtranscode` fails `TestGetCmd` (expects `[]string`, code returns a string) at 24% coverage,
  `internal/ffprobe` fails `TestProbeVideo` (durations/bitrates captured with an older ffmpeg; local is 8.0.1), and
  lint reports gosec G204 (`trascoder.go`, `ffprobe.go`), G304 and a `reflect.Ptr` → `reflect.Pointer` hint
  (`tmpl.go`). Their source and tests stay untouched in this step. Instead:
  - exclude `internal/ffmpegtranscode`, `internal/ffprobe`, `internal/tmpl` from the coverage gate;
  - exclude the two failing packages from the test run of `make test`/`make verify` and CI (`tmpl` passes and may
    stay in the run; builder's call) — narrowest mechanism that works, e.g. a package filter in the Makefile;
  - add path exclusions for these packages in `.golangci.yaml`;
  - each exclusion carries a comment pointing at the TODO entry below, and `TODO.md` gets an item at the top:
    "Fix the media libraries: repair `TestGetCmd` and `TestProbeVideo`, bring `ffmpegtranscode` to 70% coverage,
    resolve the gosec/govet lint findings, then remove the temporary test, coverage and lint exclusions."
- **Vendoring stays** (user decision): videoconv tracks `vendor/`. After rewriting `go.mod`, regenerate it with
  `go mod tidy && go mod vendor`, so it matches the new dependency set. Check that reference-app's Makefile,
  goreleaser and CI work with `-mod=vendor` (the go tool's default when `vendor/` exists), including the license
  check, and that `webui/node_modules` is not affected.
- **License is LGPL-3.0** (user decision): keep videoconv's `LICENSE`; change the copied `.goreleaser.yaml` labels
  (nfpm `license`, OCI `org.opencontainers.image.licenses`) and any other `GPL-3.0` mentions to `LGPL-3.0-only`.
- Pure Go, `CGO_ENABLED=0` stays.

## Approaches

1. **Copy git-tracked reference-app files, then strip in place (chosen).** Keeps the working wiring, tests, CI and
   docs; removal is mechanical and each gate tells us what we broke.
2. Port reference-app piece by piece into videoconv — rebuilds what already works, slower, easier to miss glue.
3. Keep the old CLI next to the new server — contradicts "remove the whole app layer".

## Decisions (the user's)

- Remove `app/` entirely; keep the three media packages; copy all of reference-app; remove notes, tags, auth; keep
  jobs.
- Remove tenancy completely (rather than pinning everything to a `default` tenant).

## Decisions (my calls, accepted by the user in conversation)

- **Placeholder job.** With `scan-notes` gone the catalogue would be empty. Replace it with one job `example`
  (title/description say it is a placeholder) that takes no params, logs a few lines and reports progress over a
  short loop, so the Jobs page, catalogue test and engine test keep exercising tempo. Mark it
  `// TODO replace with the transcode job`. It is the only job; `jobs.Cfg` loses `Notes`/`NoteSource`.
- **Jobs without tenancy.** Runs and schedules are global. Keep "at most one waiting or running run per job" (now
  per job, not per tenant) — equivalent to tempo's `WithSingleton`; use whichever is simpler, the builder's call.
  Run/schedule lookups no longer filter by tenant; unknown ids stay `404`.
- **Web UI.** Keep the shell (nav/layout, theme), Settings → Appearance, Jobs, About, NotFound. The home route `/`
  becomes a placeholder view titled "Videoconv" (empty state text, e.g. "Video conversion coming soon"). Remove the
  profile menu, search field and sidebar tag tree from the nav; keep the nav's link to Settings.
- **Database stays** for tempo's `tempo_tasks` / `tempo_schedules`; no module tables remain.
- **Names.** Binary, deb package, systemd unit (`zarf/packaging/refapp.service` → `videoconv.service`), docker image,
  goreleaser project, env var prefix (`REFAPP_` → `VIDEOCONV_`), `appName`, `problemBaseURI`, and every other
  `// TODO replace` placeholder become videoconv values. Repo/owner references in goreleaser and workflows point at
  `AndresBott/videoconv`.
- **Docs.** Copy and rewrite `docs/agents/*` for videoconv (architecture, features, api, database, server-lifecycle,
  web-ui, testing, releasing); delete `auth-and-tenancy.md` and every link to it; record the two removal decisions
  (no auth, no tenancy) and the placeholder job in architecture/features. Drop `docs/reference/` (the guide for
  copying reference-app) and reference-app's `docs/superpowers/specs/2026-11-12-api-keys-design.md`. Keep
  `AGENTS.md` / `CLAUDE.md`, minus the "building a different app" pointer.
- **TODO.md.** Do not copy reference-app's TODO.md wholesale; carry over only the items still relevant
  (verify/code-quality direction, layer enforcement) and drop notes/tags/auth/API-key items.
- **Old videoconv files.** Replace `.goreleaser.yml`, `makefile` and `.gitconfig` with reference-app's
  `.goreleaser.yaml`, `.goreleaser-darwin.yaml`, `Makefile`. Keep `LICENSE`, keep `README.md` (rewritten briefly to
  say it is becoming a web app; the CLI usage it documents is gone). Keep `zarf/templates/*.tmpl.json` alongside
  reference-app's `zarf/` content. Merge `.gitignore`: reference-app's entries plus videoconv's still-useful ones
  (`sample-data/*`, `.idea/`); drop `videoconv.yaml` and narrow the bare `templates` entry (it matches any folder
  named `templates`, e.g. a future `webui/src/templates`) to a root-anchored `/templates`.

## Left to the builder

- Order of removal, commit slicing (commits are done only when the user asks).
- Exact shape of the placeholder job and placeholder home view.
- Whether `app/reqctx` survives (only if request-id or other non-identity use remains).
- Pruning `docs/openapi/api-v0.yaml` to the remaining routes (`/info`, `/jobs…`, `/job-runs…`) and keeping the
  contract tests green.
- Rewording of config comments in `zarf/config.yaml`, `zarf/docker/config.yaml`, `zarf/packaging/config.yaml`.

- reference-app's `seed` command and the Makefile demo-data target: notes-only, removed with the notes.

## Done when

- `app/videoconv` and the old commands are gone; `videoconv start` serves the UI and `/api/v0/info`, `/jobs`,
  `/job-runs`.
- No reference to notes, tags, tenants, auth, API keys, `refapp` or `go-bumbu/reference-app` remains
  (`grep -ri` clean, except deliberate history in docs).
- The three media packages are byte-for-byte unchanged (source and tests).
- `make verify` passes with the temporary media-package exclusions, and the TODO.md item for removing them exists.
- `vendor/` matches `go.mod` (`go mod verify` and a `-mod=vendor` build succeed).
