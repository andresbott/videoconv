# Adopt reference-app as the videoconv skeleton — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace videoconv's CLI app layer with reference-app's server, web UI, docs and release setup, stripped of
notes, tags, auth, API keys and tenancy, keeping the tempo jobs runner and the three media packages.

**Architecture:** Copy reference-app's git-tracked files over this repo, make the copy build under
`github.com/AndresBott/videoconv` with everything still present (checkpoint), then remove features one at a time —
API keys, notes/tags (jobs gets a placeholder job first), auth + tenancy — each task leaving the Go and UI suites
green. Docs and packaging are cleaned last.

**Tech Stack:** Go 1.26 (`go-bumbu/*`, tempo, gorm/SQLite, cobra, gorilla/mux), Vue 3 + PrimeVue + TanStack Query +
Vitest, goreleaser, spectral.

**Spec:** `docs/superpowers/specs/2026-11-28-adopt-reference-app-design.md` — read it before Task 1.

Paths: `REF=/home/bott/.datos/edit/programacion/bumbu/reference-app` (read-only source),
repo root `/home/bott/.datos/edit/programacion/andresbott/videoconv` (branch `web-ui`).

## Global Constraints

- Module path `github.com/AndresBott/videoconv`; `go 1.26.0` in `go.mod`.
- `internal/ffmpegtranscode`, `internal/ffprobe`, `internal/tmpl` and their testdata stay byte-for-byte unchanged.
  Check with `git diff --stat main -- internal/ffmpegtranscode internal/ffprobe internal/tmpl` → empty.
- `vendor/` is kept and regenerated with `go mod tidy && go mod vendor` whenever `go.mod` changes.
- License is LGPL-3.0 (`LICENSE` unchanged; packaging labels `LGPL-3.0-only`).
- Names: app/binary/deb/image/service `videoconv`, env prefix `VIDEOCONV`, problem base URI
  `https://videoconv.local/probs`.
- Dependency direction `app/` → `internal/` → `libs/`; `internal/jobs` imports no media package.
- `zarf/allowedLicenses.json` is never widened without asking Andrés.
- Commits: one-line message, no Co-Authored-By, `git add` separate from `git commit`, run `git status` first; commit
  only when Andrés asks (the commit steps below are where a commit belongs if he does). Never push.
- Each task ends with `make test` and `make ui-test` green (lint/coverage/spec-lint fully green from Task 5 on).

## Review Focus

1. Removed API paths (`/api/v0/notes`, `/api/v0/tags`, `/api/v0/me`, `/api/v0/api-keys`, `/api/key/v0/...`) must
   answer a problem+json `404`, not the SPA's `index.html` — Task 5 adds `TestRemovedRoutesAre404`.
2. Without tenant filtering, an unknown run or schedule id must still be `404` (and a malformed one too) — Task 5
   keeps/adapts `TestUnknownJob` and adds an HTTP-level check in `TestJobsUnknownIDs`.
3. A second trigger (manual or schedule fire) while a run of the same job waits or runs must reuse it — Task 3/5
   `TestTriggerCoalesces`, `TestScheduleFiresCoalesce`.
4. Old deep links in the UI (`/notes/3`, `/settings/api-keys`) must land on the NotFound view, not a blank page —
   Task 4/2 UI router tests.
5. `VIDEOCONV_*` env vars override config and `REFAPP_*` no longer do — Task 1 adapts the config precedence test.

---

### Task 1: Import reference-app under the videoconv module path

**Files:**
- Delete: `app/` (whole tree), `main.go`, `makefile`, `.goreleaser.yml`, `.gitconfig`
- Create (copied): every file from `git -C $REF ls-files`, except `LICENSE`, `README.md`, `TODO.md`,
  `coverage.out`, `docs/superpowers/specs/2026-11-12-api-keys-design.md`
- Modify: `go.mod`, `go.sum`, `vendor/`, `.gitignore`, `Makefile`, `.golangci.yaml`, `.github/workflows/go.yml`,
  `app/cmd/root.go` (`appName`), `app/cmd/config.go` (`EnvVarPrefix`), `app/router/api_v0.go` (`problemBaseURI`),
  `zarf/packaging/refapp.service` → `zarf/packaging/videoconv.service`, `.goreleaser*.yaml`, `webui/package.json`
  (`name`), `zarf/**/config.yaml`, `zarf/docker/Dockerfile`, `zarf/packaging/*.sh`
- Add to `TODO.md` (new file, see step 6)

**Interfaces:**
- Produces: a repo that builds and tests exactly like reference-app, under the new module path; Makefile variable
  `MEDIA_PKGS` (see step 4) later tasks leave untouched.

- [ ] **Step 1: Copy.** Delete the files listed above, then
  `git -C $REF ls-files -z | grep -zvE '^(LICENSE|README.md|TODO.md|coverage.out|docs/superpowers/specs/2026-11-12-api-keys-design.md)$' | rsync -a --from0 --files-from=- $REF/ ./`.
  Expected: `git status` shows `LICENSE`, `README.md` and the media packages unmodified.
- [ ] **Step 2: Rename.** Replace `github.com/go-bumbu/reference-app` → `github.com/AndresBott/videoconv` in every
  tracked non-vendor file; `appName = "videoconv"`, `EnvVarPrefix = "VIDEOCONV"`,
  `problemBaseURI = "https://videoconv.local/probs"`; every remaining `refapp`/`REFAPP` (binary, service unit file
  and its name, deb, image, goreleaser `project_name`, Dockerfile, packaging scripts, sample configs,
  `webui/package.json`) → `videoconv`/`VIDEOCONV`; goreleaser/workflow repo owner → `AndresBott/videoconv`.
  Remove the `// TODO replace` markers you resolved.
- [ ] **Step 3: go.mod + vendor.** Take `$REF/go.mod` (with the new module line), add
  `github.com/Masterminds/sprig/v3` and `github.com/google/go-cmp`, then `go mod tidy && go mod vendor`.
  Expected: `go mod verify` → `all modules verified`; `go build -mod=vendor ./...` succeeds; `vendor/` no longer
  contains viper, logrus, spew.
- [ ] **Step 4: Temporary media-package exclusions.** In `Makefile`, define
  `MEDIA_PKGS := ./internal/ffmpegtranscode ./internal/ffprobe` and
  `TEST_PKGS := $(filter-out $(MEDIA_PKGS),...)` so `make test` and `make test-alldbs` run every package except
  those two (computed from `go list ./...`); make the `coverage` gate skip all three media packages
  (`internal/ffmpegtranscode`, `internal/ffprobe`, `internal/tmpl`); in `.golangci.yaml` add `exclusions.paths`
  for the three package dirs; make `.github/workflows/go.yml` call the same make targets / package list. Each
  exclusion gets the comment `# temporary: see TODO.md "Fix the media libraries"`.
- [ ] **Step 5: .gitignore.** reference-app's entries + `sample-data/in/*`, `sample-data/out/*`,
  `sample-data/tmp/*`, `sample-data/fail/*`, `.directory`, `.idea/`, `*.iml`, `dist`, `target`, and `/templates`
  (root-anchored; drop the bare `templates` and `videoconv.yaml`). Expected: `git check-ignore zarf/templates/x`
  prints nothing.
- [ ] **Step 6: TODO.md.** Create with first section:
  `## Fix the media libraries` — "repair `TestGetCmd` and `TestProbeVideo`, bring `ffmpegtranscode` to 70%
  coverage, resolve the gosec G204/G304 and govet `reflect.Ptr` lint findings, then remove the temporary test,
  coverage and lint exclusions (Makefile `MEDIA_PKGS`, coverage gate, `.golangci.yaml`, CI)." Below it, copy
  reference-app's TODO.md sections "Verify and code quality" and layer enforcement only.
- [ ] **Step 7: Config precedence test.** In `app/cmd/config_test.go`, the env-override cases use
  `VIDEOCONV_` and one case asserts a `REFAPP_` var is ignored.
- [ ] **Step 8: Verify.** Run `make test && make ui-prepare && make ui-test && make lint`. Expected: all pass;
  `grep -rIl "reference-app\|refapp" --exclude-dir={vendor,node_modules,.git,docs} .` → no output (docs are
  rewritten in Task 6).
- [ ] **Step 9: Commit** — `chore: import reference-app skeleton under the videoconv module path`

### Task 2: Remove API keys

**Files:**
- Delete: `app/cmd/apikeys.go`, `app/cmd/apikeys_test.go`, `app/router/keyauth.go`, `app/router/apikeys_test.go`,
  `app/router/handlers/apikeys.go`, `libs/keyscope/`, `libs/client/apikeys.go`, `libs/client/apikeys_test.go`,
  `webui/src/views/settings/ApiKeysView.vue`, `webui/src/components/apikeys/`, `webui/src/lib/apiKeys.ts`,
  `webui/src/__tests__/ApiKeysView.spec.ts`, `webui/src/__tests__/apiKeys.spec.ts`
- Modify: `app/router/router.go` (`Cfg.APIKeys`, `Cfg.KeyOwners`, the `rules` map return of `newRoutes`),
  `app/router/api_v0.go` (`apiMount.protected` loses the `keyscope.Rule` param; no key mount),
  `app/router/openapi_test.go` (drop `TestOpenAPIKeyScopes`), `app/cmd/server.go`, `docs/openapi/api-v0.yaml`
  (`/api-keys*`, key security scheme, `x-key-scope` extensions), `webui/src/router/index.ts`,
  `webui/src/components/settings/SettingsSidebar.vue`, `webui/src/composables/useApi.ts`
  (`useApiKeysEnabled`, key queries), `webui/src/lib/api/*`, `webui/vite.config.ts` (`/api/key` passthrough),
  `webui/src/__tests__/Settings.spec.ts`

**Interfaces:**
- Produces: `func (m apiMount) protected(method, path string, h http.Handler)`; `router.Cfg` without `APIKeys`/
  `KeyOwners`; `go-bumbu/userauth/service/pat` no longer imported (headerauth still is until Task 5).

- [ ] **Step 1: UI test.** In `webui/src/__tests__/Settings.spec.ts`: the sidebar lists exactly
  `['Appearance', 'Jobs', 'About']`; navigating to `/settings/api-keys` renders the NotFound view
  (`data-test` of NotFoundView present).
- [ ] **Step 2:** `make ui-test` → FAIL (API keys entry still listed).
- [ ] **Step 3:** Delete/modify the files above.
- [ ] **Step 4:** `go mod tidy && go mod vendor`; `make test && make ui-test && make spec-lint` → PASS.
- [ ] **Step 5: Commit** — `refactor: remove API keys and the key-only mount`

### Task 3: Replace the scan-notes job with a placeholder `example` job

**Files:**
- Delete: `internal/jobs/scannotes.go`
- Create: `internal/jobs/example.go`
- Modify: `internal/jobs/jobs.go` (`Cfg.Notes`, `NoteSource`, `Cfg.ScanNote`, `Service.notes/scanNote`, the
  `New` check), `internal/jobs/jobs_test.go`, `app/cmd/server.go` (`jobs.Cfg` without `Notes`),
  `webui/src/__tests__/jobs.spec.ts` (fixtures naming `scan-notes`)

**Interfaces:**
- Produces:
  - `const Example = "example"` (job name), title `"Example job"`, description
    `"Placeholder that logs a few lines and reports progress; replaced by the transcode job."`
    with `// TODO replace with the transcode job`.
  - `Cfg.ExampleStep func(ctx context.Context, i int) error` — the work of one step; nil is the default stub
    (sleeps `50ms`, honouring ctx). Tests inject their own.
  - `const exampleSteps = 5`; the run reports progress `{Done: i, Total: 5, Stage: "Working"}` and logs
    `"step i of 5"` per step. Still tenant-scoped for now (the definition's `run` keeps its `tenantID` arg).

- [ ] **Step 1: Tests.** Rewrite the scan-notes tests in `jobs_test.go` against `Example` with a `blockingStep`
  / `recorder` injected via `Cfg.ExampleStep`:
  - `TestExampleJobRunsAllSteps`: run completes; recorder saw steps `0..4`; log tail contains `"step 5 of 5"`.
  - `TestFailingStepFailsTheRun`: step 2 returns an error → run status `failed`.
  - `TestExampleStepStub`: the default stub returns `ctx.Err()` when ctx is cancelled.
  - `TestNewRequiresItsDependencies`: no longer expects a `Notes is required` error.
  - Keep the tenant tests as they are (renamed off `ScanNotes`); Task 5 removes them.
- [ ] **Step 2:** `go test ./internal/jobs/` → FAIL (`Example` undefined).
- [ ] **Step 3:** Implement `example.go` and strip `NoteSource` from `jobs.go`.
- [ ] **Step 4:** `make test && make ui-test` → PASS; `go test -cover ./internal/jobs/` ≥ 70%.
- [ ] **Step 5: Commit** — `refactor(jobs): replace scan-notes with a placeholder example job`

### Task 4: Remove notes and tags (API, module, seed, UI)

**Files:**
- Delete: `internal/notes/`, `app/router/handlers/notes.go`, `noteserrors.go`, `tags.go`, `app/cmd/seed.go`,
  `seed_test.go`, notes/tags parts of `libs/client` (keep `client.go`, `jobs.go` + tests),
  `webui/src/views/NotesView.vue`, `NoteView.vue`, `webui/src/components/NoteDialog.vue`, `SearchField.vue`,
  `components/tags/`, `composables/useNoteDrag.ts`, `useTagDrag.ts`, `useTagExpansion.ts`, `lib/noteDrag.ts`,
  `lib/tagDrag.ts`, `lib/tagTree.ts`, and their specs (`NoteDialog`, `NoteView`, `NotesView`, `TagsDialog`,
  `noteDrag`, `tagTree`)
- Create: `webui/src/views/HomeView.vue`, `webui/src/__tests__/HomeView.spec.ts`
- Modify: `app/router/router.go` (`Cfg.Notes`, `Cfg.Tags`), `api_v0.go` (`attachApiV0` loses notes/tags),
  router tests that used notes as their probe route (switch them to `/jobs`), `app/router/client_test.go`,
  `app/cmd/server.go` (`modules.notes`), `app/cmd/root.go` (`seed` command), `Makefile` (`run` target drops the
  seed/`DEMO_DATA_MARKER`; `clean` drops the marker), `docs/openapi/api-v0.yaml`, `webui/src/router/index.ts`,
  `webui/src/App.vue` (search field, `?q=`), `webui/src/components/AppNav.vue`, `useApi.ts`, `lib/api/*`,
  `__tests__/App.spec.ts`, `AppNav.spec.ts`

**Interfaces:**
- Produces: `attachApiV0(m apiMount, jobs handlers.JobsService, ...)` (remaining params as today minus notes/tags);
  UI route `{ path: '/', name: 'home', component: HomeView }`.
- HomeView: heading `Videoconv`, text `Video conversion coming soon.`, `data-test="home"`.
- AppNav: keeps the rail layout with one link "Home" (`pi pi-home`, to `{ name: 'home' }`); no tag tree, no edit
  dialog.

- [ ] **Step 1: UI tests.** `HomeView.spec.ts`: renders `Videoconv` and `Video conversion coming soon.`.
  `App.spec.ts`/router: `/` shows `[data-test=home]`; `/notes/3` shows the NotFound view; no search field rendered.
  `AppNav.spec.ts`: one link labelled `Home`, no `[data-test=edit-tags]`.
- [ ] **Step 2:** `make ui-test` → FAIL.
- [ ] **Step 3:** Delete/modify the files above (Go and UI).
- [ ] **Step 4:** `go mod tidy && go mod vendor` (drops `go-bumbu/closure-tree`); `make test && make ui-test &&
  make spec-lint` → PASS; `go run . start -c zarf/config.yaml` serves `/` and `/api/v0/info` (stop it by its PID).
- [ ] **Step 5: Commit** — `refactor: remove notes and tags`

### Task 5: Remove auth and tenancy

**Files:**
- Delete: `internal/tenants/`, `app/router/auth.go`, `app/router/auth_test.go`, `app/router/handlers/me.go`,
  `webui/src/components/ProfileMenu.vue`
- Modify: `app/reqctx/` (drop identity; delete the package if nothing remains — request id lives in
  `app/router/requestid.go`), `app/router/router.go` (`Cfg.Tenants`, `Cfg.Auth`, `TenantProvisioner`),
  `api_v0.go` (`apiMount` loses `guard`; `protected` becomes plain registration — merge into `public` as one
  `handle` method), `app/router/handlers/jobs.go` (no `jobsActor`/`actor`; `JobsService` without `jobs.Actor`),
  `app/cmd/config.go` + `config_test.go` (`Auth` section, `normalizeAuthCfg`, `parseTrustedProxies` only if
  `Server.TrustedProxies` no longer needs it — it does, keep it), `app/cmd/server.go` (`logAuthMode`,
  `modules.tenants`), `internal/jobs/*` (no `Actor`, no tenant params), `docs/openapi/api-v0.yaml` (`/me`,
  security schemes, 401 responses), `webui/vite.config.ts` (identity headers, `DEV_USER`/`DEV_TENANT`),
  `webui/src/App.vue`, `useApi.ts` (`useMe`), `Makefile` (`run`/`ui-dev` comments and `RUN_AUTH`), `zarf/*/config.yaml`
  (`Auth:` sections), `go.mod` (`go-bumbu/userauth` gone)

**Interfaces:**
- Produces in `internal/jobs`:
  - `func (s *Service) Jobs(ctx context.Context) ([]Job, error)`
  - `func (s *Service) Trigger(ctx context.Context, job string) (run Run, reused bool, err error)`
  - `func (s *Service) Runs(ctx context.Context) ([]Run, error)`
  - `func (s *Service) Run(ctx context.Context, id string) (Run, error)`
  - `func (s *Service) Cancel(ctx context.Context, id string) error`
  - `func (s *Service) Log(ctx context.Context, id string, tail int) ([]LogLine, error)`
  - `func (s *Service) CreateSchedule(ctx context.Context, job string, in ScheduleInput) (Schedule, error)`
  - `func (s *Service) UpdateSchedule(ctx context.Context, job, id string, p SchedulePatch) (Schedule, error)`
  - `func (s *Service) DeleteSchedule(ctx context.Context, job, id string) error`
  - runs carry empty params (`nil`); "at most one waiting or running run per job" kept in `enqueue(job string)`
    (or `tempo.WithSingleton()` if it gives the same reuse semantics including the `reused` flag — implementer's
    call); `ErrTooManySchedules` message `"a job has at most %d schedules"`; `ErrNoTenant` removed.
  - definition `run func(ctx context.Context, log *slog.Logger, prog tempo.Progress) error`.
- `handlers.JobsService` mirrors the signatures above.

- [ ] **Step 1: Module tests.** In `internal/jobs/jobs_test.go`: delete `TestRunTenantIsolation`,
  `TestScheduleTenantIsolation`, `TestNoTenantFailsClosed`, the `acme`/`globex` actors; rename
  `TestTriggerCoalescesPerTenant` → `TestTriggerCoalesces` (second trigger while running returns the same ID with
  `reused == true`; a trigger after completion queues a new run) and `TestScheduleFiresCoalescePerTenant` →
  `TestScheduleFiresCoalesce` (fire with `nil` params twice → same ID, second `reused`); `TestUnknownJob` still
  returns the unknown-job/`ErrRunNotFound` errors for a random UUID and for `"not-a-uuid"`.
- [ ] **Step 2: Router tests.** `TestRemovedRoutesAre404`: `GET /api/v0/notes`, `/api/v0/tags`, `/api/v0/me`,
  `/api/v0/api-keys`, `/api/key/v0/jobs` → `404`, `Content-Type: application/problem+json`. `TestJobsUnknownIDs`:
  `GET /api/v0/job-runs/<random uuid>` and `/api/v0/job-runs/not-a-uuid` → `404` problem+json. A request with
  `Remote-User` header is served the same as one without.
- [ ] **Step 3:** `go test ./internal/jobs/ ./app/...` → FAIL (signatures).
- [ ] **Step 4:** Implement the removals and new signatures.
- [ ] **Step 5:** `go mod tidy && go mod vendor`; `make verify` → PASS (media packages excluded per Task 1).
  `grep -rIiE "tenant|actor\b|userauth|keyscope|api.?key|/me\b" app internal libs webui/src docs/openapi zarf`
  → no hits.
- [ ] **Step 6: Commit** — `refactor: remove auth and tenancy`

### Task 6: Docs, packaging labels and final sweep

**Files:**
- Delete: `docs/reference/`, `docs/agents/auth-and-tenancy.md`
- Modify: `docs/agents/{architecture,features,api,database,server-lifecycle,web-ui,testing,releasing}.md`,
  `AGENTS.md` (drop the "Building a *different* app" line), `DEVELOPMENT.md`, `README.md`, `.goreleaser.yaml` +
  `.goreleaser-darwin.yaml` (license `LGPL-3.0-only`, nfpm `license`, OCI `org.opencontainers.image.licenses`,
  description), `zarf/*/config.yaml` comments, `.go-deps-view.config` (unchanged unless it names removed packages)

**Interfaces:** none (docs only).

- [ ] **Step 1: Rewrite `docs/agents/`.** Architecture: videoconv identity (module, binary, purpose), layering
  with `internal/jobs`, `internal/ffmpegtranscode`, `internal/ffprobe`, `internal/tmpl`, `libs/client`; design
  decisions dated 2026-11-28: "no auth — single-user, run behind your own network boundary", "no tenancy", "jobs
  are global with one waiting/running run per job", "`example` is a placeholder job"; known debt adds the media
  package exclusions (pointing at TODO.md). Features table: remove every notes/tags/auth/tenant/API-key row, add
  the placeholder job and the media packages (status "kept from the CLI, not yet wired"). Testing: document the
  temporary exclusions. Remove every link to `auth-and-tenancy.md` and `../reference/`.
- [ ] **Step 2: README.md.** Short: what videoconv is becoming (web-based video conversion), that the CLI
  (`run`/`init`/`probe`) is gone, `make run-ui` to try it; link `DEVELOPMENT.md`; license line LGPL-3.0.
- [ ] **Step 3: Packaging labels.** Set the license fields; `goreleaser check` → no errors.
- [ ] **Step 4: Final sweep.**
  - `grep -rIiE "notes?\b|tags?\b|tenant|api.?key|refapp|reference-app|GPL-3.0-only" --exclude-dir={vendor,node_modules,.git,superpowers} .`
    → only intended hits (e.g. `LGPL-3.0-only`, git `tag` in Makefile/release docs, HTML/Vue `tag` usages).
  - `git diff --stat main -- internal/ffmpegtranscode internal/ffprobe internal/tmpl` → empty.
  - `go mod verify && go build -mod=vendor ./...` → OK.
  - `make verify` → PASS.
- [ ] **Step 5: Commit** — `docs: rewrite agent docs for videoconv and set LGPL packaging labels`
