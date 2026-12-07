# Architecture — tiers, package roles, design decisions

`videoconv` (module `github.com/AndresBott/videoconv`, binary `videoconv`) is becoming a web-based video conversion
app with a UI. This step is the skeleton: a Go service with a CLI, layered config, a contract-first REST API,
background jobs on `go-bumbu/tempo` and an embedded Vue UI, released as zips, debs and a container image. The
conversion itself is not wired in yet: the job catalogue holds one placeholder job, and the media packages kept from
the old CLI wait in `internal/`. The docs in this folder are for working **on this repo**.

Start here, then read the topic doc for the area you change:

| Doc | Read before changing |
|---|---|
| [features.md](features.md) | anything user-facing — check whether a gap is deliberate first |
| [api.md](api.md) | routes, handlers, the OpenAPI spec, `libs/client` |
| [database.md](database.md) | `go-bumbu/db/gormdb`, a module's store, migrations |
| [server-lifecycle.md](server-lifecycle.md) | `app/cmd`: CLI, config, startup, shutdown, logging |
| [web-ui.md](web-ui.md) | `webui/`, `app/spa` |
| [testing.md](testing.md) | before calling any change done |
| [releasing.md](releasing.md) | goreleaser, `zarf/`, workflows, release tags |

## Layering

    main.go ─► app/cmd        CLI, config loading, composition root, server lifecycle
                 │
               app/router     routes, problem+json, UI mount, observability handler
               app/router/handlers   HTTP ⇄ module translation, wire structs
               app/spa  app/logger  app/metainfo
                 │
               internal/jobs  internal/pipelines     business modules
               internal/ffmpegtranscode  internal/tmpl     media packages, kept from the CLI, not wired yet
                 │
               libs/client  libs/flowgraph  libs/fsbrowse  libs/ffprobe        foundation
               (external: go-bumbu/db/gormdb, go-bumbu/http (middleware, problemjson, spa), go-bumbu/config, go-bumbu/tempo, ...)

Dependencies only point down: `app/` → `internal/` → `libs/`. `.go-deps-view.config` lays the graph out along these
tiers for [go-deps-view](https://github.com/candy-tools/go-deps-view); nothing enforces them in lint yet (see debt).

- **`app/` is glue, never business logic.** It instantiates shared resources (logger, db), wires modules into
  handlers, and translates requests or triggers into module calls. Sharing inside `app/` is fine: one handlers
  package, one file per area. If a handler starts deciding *business* rules, the rule belongs in a module.
- **`internal/<module>` owns one concern: its logic, its tables, a small public API.** Modules never import `app/`
  and never import each other. When a module needs another's capability it declares a small interface and `app/`
  passes the implementation in. `internal/jobs` and `internal/pipelines` are the wired modules today. The
  conversion profiles module, `internal/profiles`, was removed on 2026-12-07: its encoding settings moved onto the
  Re-encode node.
- **The media packages are kept, not wired.** `internal/ffmpegtranscode` (builds and runs an `ffmpeg` command) and
  `internal/tmpl` (loads and renders the conversion templates, samples in `zarf/templates/`) come from the old CLI.
  Nothing in `app/` imports them yet; the transcode job will. Until they are repaired they are outside the coverage
  gate and the linters (`gofmt` still checks both), and `internal/ffmpegtranscode`'s tests are skipped
  ([testing.md](testing.md), `TODO.md` → "Fix the media libraries"). The third, `internal/ffprobe`, was replaced by
  `libs/ffprobe` (2026-12-07).
- **`libs/ffprobe` runs ffprobe and parses its output, nothing more** (2026-12-07): `New(Cfg{Binary})` resolves the
  binary (empty means `ffprobe` on `PATH`), `Probe(ctx, path)` returns the format and every stream with ffprobe's
  own index, numbers parsed (unknown ones are 0). A failed probe is an `*ffprobe.Error` whose message starts with the
  path; a done context kills ffprobe. What a stream means to a pipeline (which ones are tracks, what "has video"
  means) is `internal/pipelines`' policy, not the library's.
- **Interfaces live on the consumer side.** `handlers.JobsService` is declared in `app/`, where it is used, so
  handlers test against fakes and modules export concrete `*Service` types.
- **`libs/` is agnostic foundation.** Describable without a business word; never imports `internal/` or `app/`;
  every app-specific value is injected through a `Cfg` or interface; minimal dependencies; no logger unless
  unavoidable (then a `*slog.Logger` from the caller). `libs/client` is the one lib that names domain concepts: it is
  the public SDK of the wire contract and still imports nothing from `app/` or `internal/`.
- **Shared runtime dependencies are created once, in `app/cmd/server.go` (`runServer`).** Modules and libs never
  open a db, build a logger or read config themselves.

Other top-level folders: `webui/` (Vue sources, see [web-ui.md](web-ui.md)); `zarf/` (everything that "holds" the
project: sample config, conversion templates, Dockerfile, deb packaging); `docs/` (these docs and the OpenAPI
contract in `docs/openapi/`).

## Design decisions

Inherited from the reference app this skeleton was copied from (bootstrapped 2026-11-09) unless dated otherwise.

- **No authentication** (2026-11-28): videoconv is a single-user app, meant to run behind your own network boundary
  (a LAN, a VPN, a reverse proxy that does its own login). The API and the UI serve whoever reaches the port; an
  identity header a proxy sets is ignored (`TestIdentityHeadersMeanNothing`). Bind the server to a trusted
  interface.
- **No tenancy** (2026-11-28): removed together with authentication. There is one global set of jobs, runs and
  schedules, and no tenant or user anywhere in the data.
- **The API is contract-first**: the hand-written `docs/openapi/api-v0.yaml` is the source of truth and tests fail
  when routes or responses drift from it — [api.md](api.md).
- **Wire types are never shared**: handlers, `libs/client` and `webui/src/lib/api/types.ts` each map their own
  structs, so a module's model can change without changing the wire format.
- **Persistence models are private to their module**; the domain types carry no GORM tags —
  [database.md](database.md).
- **Pure Go, `CGO_ENABLED=0`**: SQLite through `go-bumbu/db/gormdb/sqlite` (glebarez), static binaries cross-compiled
  from any host — [releasing.md](releasing.md).
- **Errors, not panics, at startup**: every constructor (`router.New`, `jobs.New`, `gormdb.Open`) validates its
  dependencies and returns an error, so a bad wiring fails the `start` command with one message.
- **Background jobs are a module on `go-bumbu/tempo`** (2026-11-10, made global 2026-11-28): `internal/jobs` holds
  tempo's runner, scheduler, file logs and progress, and the job catalogue (one placeholder job, `example`, until the
  transcode job replaces it). A job has at most one waiting or running run (manual runs and schedule fires alike),
  so a schedule cannot pile runs up in the queue. The jobs API (`/jobs`, `/job-runs`) is the app's API, not an ops
  port, because the web UI drives it.
- **Pipelines: the graph is one JSON document, validity is computed on read, the generic engine lives in libs**
  (2026-11-30, experimental): `internal/pipelines` stores a pipeline's graph as a JSON document and recomputes
  `valid` and `problems` on every read, so saving never fails for a broken rule (only the name and the document
  shape are a `422`). `pipelines.Service.Validate` (2026-12-06) checks a graph the same way and stores nothing; it
  and saving share one shape check (`prepareGraph`), so they accept the same documents. The web editor checks its
  unsaved changes with it. The engine (model, validation, runner) is `libs/flowgraph`, with no video words; the node
  catalogue is the module's. Only mock nodes ship, and pipelines built from them carry no compatibility promise.
  There is one property node type; its `type` setting chooses the type of its value (`flowgraph.PropertyNodeType`,
  resolved by the validator and the runner from the node, not the type). A `list` property (2026-12-06) has an
  `options` setting, and its default and every run value must be a non-empty pick of those options
  (`Registry.CheckPropertyValue`, the one place that knows the rule; a blank option counts as none, so a blank item
  is never a valid pick and the `422` message leaves it out; a list property without a non-blank option is a graph
  problem). The catalogue has a **preview mode**
  (2026-12-01, `execEnv` in `nodes.go`): the same node types, built for one run or one preview, where in a preview
  no node writes anything, the sources log the files they find and the sinks the files they would write. Every node
  predicts the media of its item (the source lists the real folder, 2026-12-06, and probes each file with ffprobe,
  2026-12-07), so a preview shows inputs and outputs with their tracks; `pipelines.Service.Preview` stores the
  result (`pipeline_previews`, [database.md](database.md)). Validation builds a run catalogue without a prober (it
  never emits), so it is the same in both modes. The mock source lists any folder the server process can read, ignoring `Files.Roots`. With no
  authentication, anyone who reaches the port can list file names through a preview. Root limits come with the
  transcode job.
- **A value input may be optional** (2026-12-06, `flowgraph.Port.Optional`): it shadows the node's setting of the
  same name; unwired, the setting applies, wired, the value replaces it for the run (written over the setting after
  validation, so the setting's options do not constrain it, and a node relying on them must check the value itself).
  An optional input takes no inline value, and while it is wired the setting it shadows is not checked. The registry
  refuses an optional output, an optional plain stream input (a repeatable one may be optional, see
  `flowgraph.Port.Repeat`), and an optional value input without a same-named setting whose kind holds its type. Wiring is an exact type match. Load folder's `extensions` is the first one: a wired `list`
  property picks the extensions of a run or preview, normalized by `listVideos`. Old graphs, with no such wire,
  keep their setting and stay valid.
- **A setting may carry a range, a whole-number flag and a show-when rule** (2026-12-07, `flowgraph.Setting`):
  `Min`, `Max` and `Integer` apply to a number setting, and a value that breaks them is a problem on the setting.
  `ShowWhen` names a select setting of the same type and some of its options; the setting is active only while
  that select's stored value, else its default, is one of them (`flowgraph.SettingActive`), and an invalid select
  value makes its dependents inactive (the select's own problem says what is wrong). An inactive setting is not
  required, not checked, left out of `NodeContext.Settings` by the runner, and hidden by the editor. The registry
  refuses a broken rule: a range or whole-number flag on another kind, `Min` above `Max`, a default that breaks
  them, or a show-when naming a missing setting, a non-select, the setting itself, a setting with a show-when of
  its own, a value that is not an option, or a setting an optional input shadows (on either side). These are
  generic, so every node type gets them with no code of its own. A setting may also carry option labels
  (`OptionLabels`, select only; an option without one shows as itself) and a help text (`Help`); both are
  presentation only: the validator, the runner and stored graphs use the raw option. The registry refuses a repeated
  option (select or multiSelect), labels on another kind, a label for a value that is not an option, a blank label,
  and two options of a select that would show the same text, labelled or not.
- **A node may have several stream outputs and error outputs** (2026-12-07, `flowgraph.Port.Error`): each item a
  node produces takes exactly one output, chosen by the node (`Process` returns the item, the output and an error;
  `Emit` returns one `flowgraph.Emitted` per item, plus an error for the whole source); the default output, taken
  when the node names none, is its first stream output that is not an error output, and a source or transform must
  have one. A failed item sent to a wired error output continues there as a handled failure
  (`ItemError.Handled`), which does not count in `Report.Failed`; unwired, or on a node without an error output, the
  failure is unhandled and ends the item's path, as before. Naming an unknown output, or an error output without an
  error, is an unhandled failure. The validator does not require a wire on an error output; an unwired ordinary
  stream output of a non-sink is still a problem. The runner keeps successors per (node, output port). A done
  context stops a run before the next node call, or right after a failed one, handled or not (a source's
  whole-source `Emit` error included: it is recorded, then the run returns `ctx.Err()` instead of going on to the
  next source); `Run` returns `ctx.Err()` with the report so far.
- **A node may join several stream inputs: repeatable inputs and join nodes** (2026-12-07, `flowgraph.Port.Repeat`,
  `flowgraph.IsJoin`, `NodeType.Combine`): a repeatable stream input `p` stands for the inputs `p_1`, `p_2`, … (a
  whole number ≥ 1 without a leading zero, `flowgraph.InstanceGroup`), each of the group's type and taking one wire;
  the group needs a wired instance unless it is `Optional`. A transform with a repeatable input, or more than one
  stream input, is a join and sets `Combine` instead of `Process`; the registry refuses anything else. The one
  exception is a fan-in group (`flowgraph.Port.FanIn`, 2026-12-07, the Merge node's input): its instances take one
  wire each and the editor draws them like a join's, but the node is no join. It sets `Process` and handles each
  item that arrives on any instance on its own, so an instance that gets no item fails nothing. A fan-in group must
  be the node's only stream input, and only a repeatable stream input can be one. A join's plain
  stream input takes one wire too (each further wire is a problem, `input "p" has more than one wire`); any other
  node's stream input takes several (a fan-in). Every source that reaches one of a join's wired inputs must reach
  all of them (else `inputs come from different sources`), so several sources may feed one join and each source item
  is joined on its own; a wired input no source reaches does not count when an unwired required stream input
  upstream of it is reported already (that problem explains it), and counts as reached by no source otherwise (behind
  a transform without a stream input, or a join whose optional inputs are all unwired). The runner stays depth first: an
  item that reaches a join is parked there, and after the source item's traversal the joins that source reaches
  run in topological order (computed once per run), so a join downstream of another runs after it.
  `Combine` gets one item per wired input, keyed by instance name, and its result is routed like `Process`'s;
  `ItemFinished` follows the joins. A wired input with more than one item (an upstream fan-in) is an unhandled
  failure on the join (`input "p_1" got 2 items for one source item`). A join none of whose inputs got the source
  item is skipped silently: which way an item takes is routing, not failure, so a folder may send good files to a
  save node and broken ones through a join. A wired input with no item while another input got one is an unhandled
  failure (`input "p_1" got no item`), unless the source item already failed, handled or not (the earlier failure
  explains it). A done context stops the joins before the next call.
- **A port may take its type from a select setting** (2026-12-07, `flowgraph.Port.TypeFrom`, `flowgraph.PortType`):
  a stream port with `TypeFrom` has as its type the node's stored value of that setting when it is one of the
  setting's options, else the setting's default; `Port.Type` must equal that default, so code that ignores
  `TypeFrom` still sees a sensible type, and a repeatable input's instances share the rule. The registry refuses
  `TypeFrom` on a value port (so a property's value output keeps its own rule) and a named setting that is missing,
  is not a select, has no default, has a show-when rule or is shadowed by an optional input. The validator resolves
  both ends of every edge with the nodes' settings before the exact type match, so a wire a Type change breaks is the
  usual edge problem (`cannot connect video to audio`), and an invalid value is the select's own setting problem
  while the ports take the default. The runner needs nothing: it does not check types. The engine knows no type
  names; the catalogue's option values are the types (the Merge node's `type`). The Property node keeps its own
  `type` setting rule (`propertyType`): a property node's output uses that rule only, never this one.
- **Load folder probes through `pipelines.Prober`** (2026-12-07): the interface is declared in `internal/pipelines`
  and returns the module's own `Media`; `FFProber` maps `libs/ffprobe`'s output onto it (`media.go`: which streams
  are tracks, what "has video" means), and `app/cmd` passes it in through `pipelines.Cfg.Prober`, so pipeline tests
  run a fake and only `libs/ffprobe`'s own test runs the binary. A file that fails the probe, or holds no video
  track, is a per-file failure on load folder's `failed` output, its message starting with the file's path (an
  item error names no file otherwise). A prober that cannot probe at all (`ErrProberUnavailable`: ffprobe missing,
  or a service built without a prober) fails load folder as a whole source, as no file can be judged and one
  failure is clearer than one per file; it does so after listing the folder (a folder error comes first) and also
  when no file matched, so a broken setup never passes as an empty folder. Each probe has a 60 second timeout on
  top of the run's context, so a hung probe fails one file instead of blocking the run.
- **A pipeline runs as a job** (2026-11-30, scheduled 2026-12-01): `internal/jobs` has a hidden job `pipeline` (not
  listed, triggered or scheduled by name) whose run params carry the pipeline id and property values; it calls the
  `jobs.PipelineExecutor` interface, which `pipelines.Service.Execute` satisfies and `app/cmd` passes in. So a
  pipeline run gets the jobs' queue, log, cancel and history; one pipeline has at most one waiting or running run.
  A pipeline is scheduled through the same tempo scheduler as the jobs, not a scheduler of its own: a pipeline
  schedule is a schedule of the `pipeline` job whose params hold only `{pipeline}`, so a fire runs it with its
  stored defaults (checked before the run; a missing or invalid one fails the run with one log line each) and is
  deduped per pipeline. The jobs module owns these schedules (at most 5 per pipeline) and the API reaches them
  under `/pipelines/{id}/schedules`; deleting a pipeline deletes them, and `app/cmd` sweeps the ones of pipelines
  gone at startup ([server-lifecycle.md](server-lifecycle.md)). A schedule may point at an invalid pipeline: the
  web UI warns, and the next fire after a fix succeeds.
- **A pipeline preview runs as a job of its own** (2026-12-01): the hidden job `pipeline-preview`
  (`internal/jobs/preview.go`) calls `jobs.PipelineExecutor.Preview` (`pipelines.Service.Preview`), which dry-runs
  the pipeline in the catalogue's preview mode and stores the result under the id of the job run. One pipeline has at
  most one waiting or running preview, independent of its real runs (the two run side by side, as a preview writes
  nothing and a shared limit could skip schedule fires). Previews are listed in the job runs and in the pipeline's
  runs (`PipelineRuns`, told apart by the job; changed 2026-12-06, so a preview shows in the pipeline page's Runs tab
  like any run), but are never its `lastRun` (`LatestPipelineRuns`), so a good preview cannot hide a failed real run. tempo does not hand a handler its task id, so the
  run looks itself up: `RunPreview` puts a random nonce in the params and `runPreview` finds the task carrying it in
  the runner's list (the nonce is not part of the one-per-pipeline check). When tempo passes the id, only
  `runPreview` changes. Previews take slots of tempo's run history like any run.

## Known debt

- Layer rules are documented and visualized, not enforced: depguard (or go-arch-lint) is planned in `TODO.md`.
- CI does not call `make verify` — details and the planned fixes in [testing.md](testing.md).
- The media packages (`internal/ffmpegtranscode`, `internal/tmpl`) are temporarily excluded from the coverage gate
  and the linters, and `internal/ffmpegtranscode` from the tests too (still checked by `gofmt`, as golangci-lint's
  formatters ignore `linters.exclusions.paths`); repairing them and removing the exclusions is `TODO.md` → "Fix the
  media libraries" — [testing.md](testing.md).
- Schema changes rely on GORM `AutoMigrate` only; there are no versioned migrations — [database.md](database.md).
- `/health` and `/ready` always answer `OK` — [server-lifecycle.md](server-lifecycle.md).
