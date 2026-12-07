# Server lifecycle — CLI, config, composition root, graceful shutdown

`app/cmd` owns the process: the cobra CLI, config loading, the composition root (`runServer`) and every
`http.Server`. `app/router` only builds `http.Handler`s and never owns a listener.
See [architecture.md](architecture.md) for the tiers, [database.md](database.md) for the db section of the config.

## CLI

- `videoconv start [-c file]` runs the servers; `videoconv version` prints the build metadata (`app/metainfo`, set by
  goreleaser `-ldflags`; `dev-build` otherwise). The old CLI's `run`, `init` and `probe` are gone.
- The root command sets `SilenceUsage` and `SilenceErrors`: a runtime error (bad config, port in use) is not a usage
  error, so `Execute` prints it once and exits `1`.

## Config (`app/cmd/config.go`)

- Precedence, low to high: `defaultCfg` → `.env` in the working directory → config file → env vars prefixed
  `VIDEOCONV_` (e.g. `VIDEOCONV_ENV_LOGLEVEL=debug`, `VIDEOCONV_DB_POSTGRES_PASSWORD`), via `go-bumbu/config`.
- **`-c <file>` is mandatory when given**: a missing file fails loudly, never falls back to defaults. Without `-c`,
  the first existing of `./config.yaml` (development) and `/etc/videoconv/config.yaml` (packaged) is used; with none,
  defaults and env vars only.
- Sections: `Server` (`BindIp`, `Port` 8080, `TrustedProxies`), `Observability`, `DB`, `Jobs`, `Files` (`Roots`, `Disabled`),
  `Tools` (`Ffprobe`), `Env` (`LogLevel`, `Production`). A section the app does not know (e.g. an old `Auth:`) is ignored (`TestGetAppCfgIgnoresAuth`).
- **Validation and normalization belong to the loader** (`getAppCfg` → `parseTrustedProxies`, `normalizeDBCfg`,
  `normalizeJobsCfg`, `normalizeFilesCfg`): `runServer` only ever sees a valid config.
- Each section is mapped onto its consumer's config by a method (`dbCfg.gormCfg`), so the file format stays the
  app's own.
- `go-bumbu/config` walks every field, unexported ones included: never cache parsed values on a config struct.
- Loader messages are buffered in `AppCfg.Msgs` and logged once the logger exists.
- Three sample configs must stay in step with `AppCfg`: `zarf/config.yaml` (`make run`), `zarf/packaging/config.yaml`
  (deb), `zarf/docker/config.yaml` (image).

## Logging (`app/logger`)

`log/slog`: a console handler on a TTY, JSON on stdout otherwise. Every log line carries
`slog.String("component", ...)`. Never log secrets or the Postgres DSN.

## Startup (`runServer`, `app/cmd/server.go`)

    resolve config file → getAppCfg → logger → startup + buffered config logs
      → openDB (deferred Close) → newModules (prober, pipelines, jobs, profiles) → newMainHandler (UI, metrics, router.New)
      → servers: main (+ observability if enabled) → jobs.Start → sweepPipelineSchedules
      → serveWithGracefulShutdown

- Every step returns an error; nothing panics. Constructors validate required dependencies (`router.New` refuses a
  nil `Jobs`; `jobs.New` a nil db or an empty `LogDir`).
- Modules are built in `newModules` and migrate their own tables in `New`; a module that needs another gets it
  there, through its interface.
- **Background workers start last** (`jobs.Start`: the runner's workers, then the scheduler), once nothing else can
  fail before serving. A failing `Start` shuts the jobs down again and ends the command.
- **Orphaned pipeline schedules are swept at startup** (`sweepPipelineSchedules`, `app/cmd/sweep.go`): right after
  `jobs.Start` (tempo deletes schedules only on a started scheduler), every pipeline with schedules
  (`jobs.Service.ScheduledPipelines`) that `pipelines.Service.Get` reports as `ErrNotFound` loses them
  (`DeletePipelineSchedules`). Deleting a pipeline deletes its schedules already; the sweep catches what a failed
  cleanup (logged, still a `204`) or a schedule created while its pipeline was deleted leaves behind, which the API
  cannot reach and whose fires would fail. It never fails startup: each failure is logged at error level and the
  schedules concerned are kept. The two modules stay apart: `app/cmd` asks each through a small interface.
- The `Jobs` section (`Parallelism` 2, `QueueSize` 100, `HistorySize` 100, `LogDir` `data/job-logs`, made absolute
  by `normalizeJobsCfg`) configures `internal/jobs`. One log directory and one database per server process: tempo's
  queue, schedules and log sweep are not shared between processes.
- `Files.Roots` are the folders `GET /fs/directories` (the UI's folder picker) may list, with everything below them.
  `normalizeFilesCfg` drops blank entries and makes the others absolute; unset or empty (`go-bumbu/config` turns
  `[]` into unset) means the home folder of the user running the server, none without one. Not settable through an
  env var. There is no authentication, so anyone who can reach the port can list every folder under the roots,
  including dot-folders by direct path; narrow `Roots` on shared networks (keep them to the media folders); the
  config samples say so above `Files.Roots`. **The roots do not limit pipelines**: the mock load-folder source
  (`internal/pipelines`) lists any folder the server process can read, so a run or a preview can name files outside
  them (root limits come with the transcode job). `newMainHandler` builds `libs/fsbrowse` on them and logs them. The image's sample uses `/data`, a
  volume of the image (`VOLUME /data`, next to `/var/lib/videoconv`).
- `Files.Disabled` (default `false`, also `VIDEOCONV_FILES_DISABLED`) turns browsing off: `normalizeFilesCfg` leaves no
  roots (whatever `Roots` says), so the list of roots is empty and every path is outside them (`422`); startup logs
  "file browsing is off". `Roots: []` still means the home folder, not off. The config samples carry it commented out.
- `Tools.Ffprobe` (default empty, also `VIDEOCONV_TOOLS_FFPROBE`, trimmed by `getAppCfg`) is the ffprobe binary
  load folder probes its files with: a path, or a name looked up on `PATH`; empty means `ffprobe` on `PATH`.
  `newProber` (`server.go`) builds `libs/ffprobe` on it and hands `pipelines.FFProber` to `pipelines.New`. A binary
  that is not found does not stop the startup: one warning ("ffprobe not available, load folder will fail", with
  the binary and the error) and a `pipelines.UnavailableProber`, so every load folder fails as a whole source with
  `ffprobe not available: <reason>` while the rest of the app works. The image and the deb ship ffmpeg, which
  provides ffprobe ([releasing.md](releasing.md)).
- Servers set `ReadHeaderTimeout: 5s` (gosec G112, Slowloris).

## Servers and shutdown (`app/cmd/serve.go`)

- `serveHTTP` binds the listener **before** serving, so a bind error is returned, not lost in a goroutine.
- All servers run in one `errgroup` under a `SIGINT`/`SIGTERM` context: a signal or a failing server cancels it and
  every server shuts down (`TestServeWithGracefulShutdownStopsAllOnFailure`).
- Each server gets 10 s (`serverShutdownTimeout`). `http.Server.Shutdown` only *waits* for in-flight handlers, it
  never cancels them; when the grace period ends, `Close` drops the remaining connections, which is what cancels a
  stuck handler's context (`TestServeHTTPForceClosesStuckHandler`).
- The shutdown hook gets 30 s (`appShutdownTimeout`) to stop background workers: `jobs.ShutDown` stops the scheduler
  (no new fires), then the runner, which cancels running runs and waits for them. The hook runs on every exit of
  the servers, a failed bind included. A new worker stops in the same hook.
- The db closes last, through the `defer`, after everything that uses it stopped, also after a failed startup step.
- A second Ctrl-C during shutdown kills the process: the signal context is cancelled first, restoring default
  signal handling.

## Observability server

Opt-in (`Observability.Enabled`, default port 9090), on its own port so it can stay off the public interface:
`/metrics` (Prometheus), `/health`, `/ready`. Both probes are a static `OK` today. When making them real: `ready`
reflects startup work (caches, migrations); do **not** tie `health` to the database, or one network blip restarts
every replica. Request metrics come from `go-bumbu/http/middleware/metrics`
(`requests_http_duration_seconds`), created once in `newMainHandler` and only when the observability server is
enabled. gorilla/mux does not set `r.Pattern`, so `reportRoute` in `app/router/router.go` (a router-level `r.Use`)
hands the matched path template (`/api/v0/job-runs/{runId}`) to the middleware with `middleware.SetRoute`. 404 and
405 match no route and are labelled `unmatched`; the raw path is never a label.
