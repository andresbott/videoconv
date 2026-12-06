# Features — what exists, what is partial, what is deliberately missing

Status of every capability, and where it lives. Check here before adding one: the gap may be deliberate, or
already catalogued with a direction in `TODO.md`. Layering and decisions: [architecture.md](architecture.md).

## Status

| Feature | Status | Where |
|---|---|---|
| CLI: `start`, `version` | Implemented | `app/cmd/root.go`, `app/cmd/server.go` — cobra |
| Old CLI commands `run`, `init`, `probe` | Removed | the web app replaces them; the media packages they used are kept |
| Video conversion | Not implemented yet | the transcode job will replace the placeholder `example` job |
| Media packages: `ffprobe`, `ffmpegtranscode`, `tmpl` | Kept from the CLI, not wired yet | `internal/ffprobe`, `internal/ffmpegtranscode`, `internal/tmpl`; sample templates in `zarf/templates/`; temporarily outside the test, coverage and lint gates (`TODO.md` → "Fix the media libraries") |
| Layered config (defaults → `.env` → file → `VIDEOCONV_*` env) | Implemented | `app/cmd/config.go` — [server-lifecycle.md](server-lifecycle.md) |
| Structured logging | Implemented | `app/logger` — console handler on a TTY, JSON otherwise |
| Main HTTP server + graceful shutdown | Implemented | `app/cmd/serve.go` |
| Observability server (`/metrics`, `/health`, `/ready`) | Implemented, opt-in | `app/router/observability.go`; `Observability.Enabled` |
| Real health / readiness checks | Partial | both probes answer a static `OK`; wire real state when startup work appears |
| Background jobs: queue, workers, cron schedules, per-run logs and progress | Implemented | `internal/jobs` on `go-bumbu/tempo` (tables `tempo_tasks`, `tempo_schedules`; logs in `Jobs.LogDir`); started last in `runServer`, stopped in the shutdown hook |
| Job `example`: placeholder | Implemented, stub work | `internal/jobs/example.go`; 5 steps of 50 ms (`Cfg.ExampleStep`, injectable in tests), one `step N of 5` log line each, progress stage `Working`; marked `// TODO replace with the transcode job` |
| One waiting or running run per job | Implemented | `jobs.Service.enqueue`: a manual trigger answers the run in flight (`200`), a schedule fire is skipped |
| Up to 5 schedules per job | Implemented | `jobs.MaxSchedulesPerJob`; a 6th is `422` |
| Missed schedule fires replayed after a restart | Not implemented, by tempo's design | a fire due while the server was down is skipped |
| Jobs across several server processes | Not implemented | one process per database and log directory: tempo's queue and scheduler hold within one process |
| Request logging, panic recovery, Prometheus request metrics | Implemented | `go-bumbu/http/middleware` wrapping the whole router in `router.New`; metrics only with `Observability.Enabled`, labelled by gorilla route template (`reportRoute`), `unmatched` for 404/405 |
| Conversion profiles: CRUD, validation, two starter profiles | Implemented | `internal/profiles` (table `profiles`): codec (H.265), encoder (software / VAAPI / NVENC), container (MKV / MP4), quality mode (bitrate by height / fixed bitrate / quality level), max height, H.265 profile, copy subtitles (off for MP4); starters "H.265 VAAPI" and "H.265 NVENC" seeded only when the table is created |
| Pipelines: CRUD of named node graphs, validity computed on read | Implemented, experimental | `internal/pipelines` (table `pipelines`, the graph is one JSON document); `GET`/`POST /pipelines`, `GET`/`PUT`/`DELETE /pipelines/{pipelineId}`; a graph breaking rules is saved with `problems` and `valid: false` |
| Pipeline engine: graph model, validation, sequential runner | Implemented | `libs/flowgraph`, agnostic of video; run by `pipelines.Service.Execute` (and `Preview`) |
| Pipeline node types: the mock nodes | Implemented, experimental | `internal/pipelines/nodes.go`, `GET /pipeline-node-types`; one property node (its `type` setting picks text, number, toggle or folder) and the mock nodes (load folder, re-encode, container, save folder), which do no real work; pipelines built from them carry no compatibility promise (the four per-type property nodes were dropped 2026-11-30) |
| Running a pipeline | Implemented, mock nodes only | `POST /pipelines/{id}/runs`, a run of the hidden job `pipeline` (`internal/jobs/pipeline.go`) that calls `pipelines.Service.Execute`; its log lists the outputs written and the failed items; one waiting or running run per pipeline; a property with neither a value nor a stored default, or with a value of the wrong type, is refused with a `422` before anything is queued; each pipeline (list and single) carries its latest run (`lastRun`: id, status, end time) while that run is in the runs history (`jobs.DefaultHistorySize`, 100, by default) |
| Previewing a pipeline (dry run) | Implemented, mock nodes only | **Preview** on the pipeline page queues a preview run and switches to the Runs tab, where it is a row with a **Preview** tag (cancel it there like a run); opening it shows the run dialog on a **Result** tab (`PipelinePreviewResult`: the inputs on the left, the outputs on the right, a file's container and tracks on click) beside its **Log**; no preview dialog, by choice; `POST /pipelines/{id}/previews`, a run of the hidden job `pipeline-preview` (`internal/jobs/preview.go`) that calls `pipelines.Service.Preview`: nothing is written, the inputs found and the outputs planned (with their predicted media and tracks) are logged and stored under the run id, read with `GET /pipelines/{id}/previews/{runId}` once the run ended (a failed or canceled one too); same checks and `422`s as a run; one waiting or running preview per pipeline, beside its real runs; previews show in the pipeline's runs (`GET /pipelines/{id}/runs`, told apart by `job`) and in Settings → Jobs → Runs (as "Pipeline preview", with the same Result tab), but never as the pipeline's `lastRun` or home-page status, so a good preview does not hide a failed run; a result no longer kept (a `404`) says "This preview's result is no longer kept; see the log."; a run that ended before it started (no `startedAt`) says "This preview did not start, so it has no result." and its result is not read; 5 kept per pipeline, at most 1000 inputs, outputs and item errors each (`truncated`, totals); past previews are listed in the pipeline's Runs tab; only the last 5 keep their result |
| Scheduling a pipeline | Implemented | up to 5 cron schedules per pipeline (`/pipelines/{id}/schedules`, `jobs.MaxSchedulesPerPipeline`), managed from the **Schedule** action on the home page and the pipeline page (`PipelineScheduleDialog`); a fire runs the pipeline with its stored defaults, is skipped while that pipeline has a run waiting or running, and fails (logged in the run) when the pipeline is invalid or a property has no valid default, which the dialog warns about; deleting a pipeline deletes its schedules |
| Turning a profile into an ffmpeg command | Not implemented yet | comes with the transcode job; the audio is meant to be copied, no audio settings yet |
| Browsing the server's folders (`GET /fs/directories`) | Implemented, folders only | `libs/fsbrowse`, `app/router/handlers/folders.go`: subfolders confined to `Files.Roots` (default the home folder; `Files.Disabled` turns browsing off: no roots), symlinks resolved and followed only inside a root, dot-folders left out of listings unless asked (a filter, not access control); no files, no writes |
| REST API `/api/v0`: `info`, jobs, job runs, schedules, profiles, pipelines and their schedules, folders | Implemented | `app/router/api_v0.go` — [api.md](api.md) |
| Authentication, users, tenants, API keys | Not implemented, by design | single-user app behind your own network boundary — [architecture.md](architecture.md) |
| RFC 9457 problem+json errors, masked in production | Implemented | `go-bumbu/http/problemjson`; `Env.Production` |
| Request ids, unmasked problem log | Implemented | `withRequestID` (`app/router/requestid.go`): `req-id` in the request log = problem `reference` = `Request-Id` response header; `logProblem` logs every problem in full |
| Client ip behind a reverse proxy | Implemented | `Server.TrustedProxies` → `middleware.ClientIPFromXFF`; empty logs the direct peer |
| OpenAPI contract tests + spectral lint | Implemented | `app/router/openapi_test.go`, `make spec-lint` |
| Go API client | Implemented | `libs/client` (`Info`, the jobs, the profiles, the pipelines, the folders) |
| SQLite (default) / Postgres persistence | Implemented | `github.com/go-bumbu/db/gormdb` — [database.md](database.md) |
| Versioned schema migrations | Not implemented | tempo migrates its own tables at startup |
| Vue web UI, embedded in the binary | Implemented | `webui/`, `app/spa` — [web-ui.md](web-ui.md) |
| Web UI home page: the pipelines | Implemented, experimental | `webui/src/views/PipelinesView.vue` (`/`): a table of every pipeline (name, description, valid / invalid and, beside it, the state of its latest run, followed live while it runs, updated) with **New pipeline**, run (at once, with the stored defaults; a missing value links to the Run tab), schedule (the pipeline's schedules, in a dialog), edit graph, duplicate and delete; a row opens the pipeline's page |
| Web UI pipeline page | Implemented, experimental | `webui/src/views/PipelineDetailView.vue` (`/pipelines/:id`): name, description, validity and the latest run's state, a Run tab (a field per property, filled with its default, each edit saved automatically as the new default, a folder picker next to each folder property, **Run**, **Preview** and **Schedule**) and a Runs tab (the pipeline's runs and previews with cancel and log, a preview's result too), the tab in `?tab=run\|runs`, **Edit graph** (duplicate is on the home page) |
| Web UI settings: theme, light / dark / auto mode | Implemented, per device | `webui/src/views/settings/`; kept in `localStorage`, no user settings API |
| Web UI settings: Profiles | Implemented | `webui/src/views/settings/ProfilesView.vue`, `components/profiles/ProfileDialog.vue`, `lib/profiles.ts`: list, create, edit, delete conversion profiles |
| Web UI pipeline editor | Implemented, experimental | `webui/src/views/PipelineEditorView.vue` on `@vue-flow/core` (`/pipelines/:id/edit`): back link, a name button (the name with a pencil, the description as its tooltip) that edits the name and description in a dialog, **Invalid** and **Save** in the app's top bar, palette, canvas with typed sockets, a read-only panel of the selected node, an edit dialog (double click or **Edit**) for its settings and unwired inputs, the server's problems in a dialog opened by **Invalid**; runs happen from the pipeline page |
| Web UI settings: Jobs | Implemented | `webui/src/views/settings/JobsView.vue`, `components/jobs/`, `components/schedules/ScheduleDialog.vue`, after aether's Tasks page: a Jobs tab (run now with progress, schedules) and a Runs tab (the runs with cancel and log), the tab in `?tab=jobs\|runs` |
| Web UI settings: About | Implemented | `webui/src/views/settings/AboutView.vue`: server version and commit |
| Build metadata (`version`, `GET /info`) | Implemented | `app/metainfo`, set by goreleaser `-ldflags` |
| Release: zips, debs, container image, UI zip | Implemented | goreleaser — [releasing.md](releasing.md) |
| docker compose setup | Not implemented | `TODO.md` → "pending" |
| Layer rules enforced in lint | Not implemented | `.go-deps-view.config` only visualizes; depguard planned in `TODO.md` |

## Not implemented (catalogued in TODO.md)

`TODO.md` → "Fix the media libraries" holds the repair of the three media packages and the removal of their
temporary gate exclusions. `TODO.md` → "Verify and code quality" holds the chosen direction for: a formatting gate,
pinning tool versions in one place, CI calling the same make targets, `go-test-coverage` instead of the awk parser,
`check-git-clean` catching untracked files, `govulncheck`, `-race -shuffle=on`, extra linters, and workflow / secret /
spelling checks. Implement from there; do not redesign them.
