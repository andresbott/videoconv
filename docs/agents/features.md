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
| Pipeline engine: graph model, validation, sequential runner | Implemented | `libs/flowgraph`, agnostic of video; run by `pipelines.Service.Run` |
| Pipeline node types: the mock nodes | Implemented, experimental | `internal/pipelines/nodes.go`, `GET /pipeline-node-types`; the mock nodes (property, load folder, re-encode, container, save folder) ship and do no real work; pipelines built from them carry no compatibility promise |
| Running a pipeline | Not exposed yet | `Service.Run` exists but has no endpoint; jobs will run pipelines |
| Turning a profile into an ffmpeg command | Not implemented yet | comes with the transcode job; the audio is meant to be copied, no audio settings yet |
| REST API `/api/v0`: `info`, jobs, job runs, schedules, profiles, pipelines | Implemented | `app/router/api_v0.go` — [api.md](api.md) |
| Authentication, users, tenants, API keys | Not implemented, by design | single-user app behind your own network boundary — [architecture.md](architecture.md) |
| RFC 9457 problem+json errors, masked in production | Implemented | `go-bumbu/http/problemjson`; `Env.Production` |
| Request ids, unmasked problem log | Implemented | `withRequestID` (`app/router/requestid.go`): `req-id` in the request log = problem `reference` = `Request-Id` response header; `logProblem` logs every problem in full |
| Client ip behind a reverse proxy | Implemented | `Server.TrustedProxies` → `middleware.ClientIPFromXFF`; empty logs the direct peer |
| OpenAPI contract tests + spectral lint | Implemented | `app/router/openapi_test.go`, `make spec-lint` |
| Go API client | Implemented | `libs/client` (`Info`, the jobs, the profiles, the pipelines) |
| SQLite (default) / Postgres persistence | Implemented | `github.com/go-bumbu/db/gormdb` — [database.md](database.md) |
| Versioned schema migrations | Not implemented | tempo migrates its own tables at startup |
| Vue web UI, embedded in the binary | Implemented | `webui/`, `app/spa` — [web-ui.md](web-ui.md) |
| Web UI home page | Placeholder | `webui/src/views/HomeView.vue`: "Video conversion coming soon." |
| Web UI settings: theme, light / dark / auto mode | Implemented, per device | `webui/src/views/settings/`; kept in `localStorage`, no user settings API |
| Web UI settings: Profiles | Implemented | `webui/src/views/settings/ProfilesView.vue`, `components/profiles/ProfileDialog.vue`, `lib/profiles.ts`: list, create, edit, delete conversion profiles |
| Web UI settings: Pipelines, and the pipeline editor | Implemented, experimental | `webui/src/views/settings/PipelinesView.vue` (list, create, delete) and `webui/src/views/PipelineEditorView.vue` on `@vue-flow/core` (`/pipelines/:id`): palette, canvas with typed sockets, node settings, the server's problems; no run button (pipelines are not runnable yet) |
| Web UI settings: Jobs | Implemented | `webui/src/views/settings/JobsView.vue`, `components/jobs/`, after aether's Tasks page: run now with progress, schedules, runs with cancel and log |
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
