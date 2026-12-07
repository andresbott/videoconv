# API — contract-first `/api/v0`, problem+json, the Go client

The API is designed first: [`../openapi/api-v0.yaml`](../openapi/api-v0.yaml) (OpenAPI 3.1) is the hand-written
contract, and `app/router/api_v0.go` implements it. Three independent consumers — the handlers, `libs/client` and
the web UI — each map the wire format with their own types, and tests hold all of them to the spec.
See [architecture.md](architecture.md) for the tiers.

The API has no authentication: videoconv is a single-user app, meant to run behind your own network boundary
([architecture.md](architecture.md) → design decisions). Every route is open to whoever reaches the port, and the
spec documents no `401` or `403`.

| Endpoint | Description |
|---|---|
| `GET /api/v0/info` | version, build time, commit, Go version |
| `GET /api/v0/jobs` | the jobs the app defines, each with its schedules |
| `POST /api/v0/jobs/{jobName}/runs` | queue a run: `202` + `Location`, or `200` with the job's run already waiting or running; `429` when the queue is full |
| `POST /api/v0/jobs/{jobName}/schedules` | add a cron schedule; `201` + `Location`; `422` for a bad cron, one firing more than once a minute, or a 6th schedule |
| `PATCH` / `DELETE /api/v0/jobs/{jobName}/schedules/{scheduleId}` | change the cron or pause / resume (absent fields untouched); delete, `204` |
| `GET /api/v0/job-runs` | every job's runs, newest first, with progress while running |
| `GET /api/v0/job-runs/{runId}` | one run |
| `POST /api/v0/job-runs/{runId}/cancel` | cancel a waiting run or stop a running one; `204`, also for a run that already ended |
| `GET /api/v0/job-runs/{runId}/log` | `text/plain`, the last `?tail=` lines (1–1000, default 1000) |
| `GET` / `POST /api/v0/pipelines` | the pipelines (without graph), ordered by name then id, each with its `lastRun` (`{id, status, endedAt}`, the run of the hidden job `pipeline` queued last; absent when it never ran or its runs left the history, `jobs.Service.LatestPipelineRuns`); create one (experimental): `201` + `Location`, a missing `graph` is an empty one, `422` only for the name, the description length and the document shape |
| `GET` / `PUT` / `DELETE /api/v0/pipelines/{pipelineId}` | one pipeline with its graph, `valid` and `problems` (computed on read) and its `lastRun` (as in the list; also on the `PUT` answer); `PUT` replaces name, description and graph; delete, `204`, also deletes the pipeline's schedules (a failure there is logged at error level and still a `204`; the startup sweep removes what is left, [server-lifecycle.md](server-lifecycle.md)) |
| `POST /api/v0/pipelines/{pipelineId}/runs` | run a pipeline with `{"properties": {name: value}}` (a missing one uses its default), as a run of the hidden job `pipeline`: `202` + `Location` under `/job-runs`, or `200` with the pipeline's run already waiting or running; `422` when the pipeline has problems, or on `/properties/<name>` for each property with neither a value (`null` is none) nor a default or with a value of the wrong type (`must be a <type> value`, the check of the defaults; for a `list` property an empty list is `pick at least one` and an item not among its options `must be one of the options: …`, blank options neither matching nor listed; a stored default that would be used is checked the same way), nothing queued then; values for names no property has are ignored; `429` when the queue is full |
| `POST /api/v0/pipelines/{pipelineId}/previews` | preview (dry-run) a pipeline with `{"properties": {...}}`, as a run of the hidden job `pipeline-preview`: the body, the checks and the `400` / `404` / `422` are those of `POST .../runs` (one shared handler path, `PipelinesHandler.queue` and `checkRunnable`); `202` + `Location` under `/job-runs`, or `200` with the pipeline's preview already waiting or running (a real run of the pipeline does not count, the two run side by side); `429` when the queue is full. `GET .../runs` and `GET /job-runs` list it (`job` is `pipeline-preview`), but it is never the pipeline's `lastRun` |
| `GET /api/v0/pipelines/{pipelineId}/previews/{runId}` | what the preview run found (`PipelinePreview`): `status` (`complete`, `failed` with `error`, `canceled`), `inputs` and `outputs` (`PreviewFile`: `path`, an output's `source`, `media` with container, duration, size, bit rate and `tracks`), the failed items (`PreviewItemError`, each with `handled`: true when the item continued on a wired error output, so it does not fail the preview; only an unhandled one makes the status `failed`), and `inputsTotal`, `outputsTotal`, `truncated` (each list holds at most 1000); a failed or canceled preview is a `200` with what it found until it stopped. `404` (`preview <runId> of pipeline <pipelineId> not found`) until the preview has been stored (at the end of the preview, so a `200` may come while its run still shows `running`; once the run has ended, a `404` is final), for an unknown run, one of another pipeline, one that ended before the preview started, and one of the 5 kept per pipeline dropped for newer ones. No list of past previews |
| `PATCH /api/v0/pipelines/{pipelineId}/defaults` | store `{"properties": {name: value}}` (a string, number, boolean, list of strings or `null`) as the defaults of the named property nodes (every node with that name; `null` removes the default): `204`; `422` on `/properties/<name>` for an unknown name or a value not of the property's type (for a `list` property also an empty list, `pick at least one`, or an item not among its options, `must be one of the options: …`, blank options neither matching nor listed), nothing stored then. Allowed on a pipeline with problems; `updatedAt` is not changed. The Run form saves edits through it |
| `GET` / `POST /api/v0/pipelines/{pipelineId}/schedules` | the pipeline's cron schedules, oldest first (`PipelineScheduleList` of `JobSchedule`); add one (`JobScheduleInput`): `201` + `Location`; `422` for a bad cron or a 6th schedule (`MaxSchedulesPerPipeline`, 5). A fire runs the pipeline with its stored defaults as a run of the hidden job `pipeline`, skipped while a run of the same pipeline is waiting or running; a pipeline with problems or a property without a usable default makes the fired run fail, with the reason in its log. The schedules never show in `GET /jobs` |
| `PATCH` / `DELETE /api/v0/pipelines/{pipelineId}/schedules/{scheduleId}` | change the cron or pause / resume (`JobSchedulePatch`, absent fields untouched); delete, `204`. A schedule of another pipeline (or of a job) is a `404` |
| `GET /api/v0/pipelines/{pipelineId}/runs` | the pipeline's runs (`JobRun` with `pipelineId`), newest first: its real runs (`job` `pipeline`) and its previews (`job` `pipeline-preview`, `jobs.Service.PipelineRuns`); their log and cancel are the `/job-runs` ones |
| `POST /api/v0/pipeline-validations` | check a graph (`{"graph": Graph}`, `PipelineValidationInput`) as saving would and store nothing: `200` with `PipelineValidation` (`valid`, `problems` as `GraphProblem`, pointing into the graph sent); `422` only for the document shape or a missing `graph`, with the pointers of `PUT /pipelines/{pipelineId}` (`pipelines.Service.Validate` and saving share `prepareGraph`); `400` for a malformed body or an unknown field. The web editor checks its unsaved changes with it |
| `GET /api/v0/pipeline-node-types` | the catalogue of node types (ports and settings); only the mock nodes ship. A type's `inputs` and `settings` are in display order, which the web editor depends on: it draws the input sockets and lists the edit dialog's input fields in the order of `inputs` (load folder: `extensions`, then `folder`), after the settings that have no input socket, in the order of `settings`. Every port carries `error`, true only on an error output: a stream output a node sends the items it fails down (load folder's `failed`, after `files`); wired, such a failure is handled and does not fail the run, unwired it fails the run, and the validator does not require it wired. A port's `optional` (sent only when true) marks a value input that shadows the node's setting of the same name: unwired the setting applies, wired the value replaces it for the run, and it takes no inline value (load folder's `extensions`, a `list` input). Every port carries `repeat`, true only on a repeatable stream input: a group the graph's edges wire as instances `<name>_<n>` (`audio_1`, `audio_2`, …; `n` from 1, no leading zero), each of the group's type and taking one wire; the group needs a wired instance unless it is also `optional`. The Container's `video`, `audio` and `subtitle` inputs are repeatable (the last two also `optional`), and so is the Merge node's `in`, a fan-in: its instances take one wire each like any group, but the Merge passes on each item that arrives on any of them, so an instance that gets no item fails nothing. A port's `typeFrom` (sent only when set) names a `select` setting of the same type whose value is the port's type for each node (the setting's default when the stored value is not an option); `type` is the type with that default. The Merge node's `in` and `out` carry `typeFrom: type`, so its **Type** setting types both. A setting's `kind` is `text`, `number`, `bool`, `path`, `select` (one of `options`), `textList` (a list of strings), `multiSelect` (a list of strings, each one of `options`; load folder's `extensions`) or `value`; a required list setting that is empty counts as missing. A `number` setting may carry `min` and `max` (inclusive bounds) and `integer` (sent only when true: a whole number); a value that breaks them is a problem on the setting. A setting's `showWhen` (`{setting, values}`, absent when always active) names a `select` setting of the same type: the setting is active only while that select holds one of `values` (its stored value, else its default; a value that is not an option makes it inactive). An inactive setting is not required, not checked, not passed to the node when it runs, and hidden by the editor. A `select` setting may carry `optionLabels` (option → the text the editor shows, absent options shown raw; every key is an option, no label is blank, no two options show the same text) and any setting a `help` text; both are for display only, values are stored, sent and checked as the raw options. One `property` type: its `type` setting (`text`, `number`, `bool`, `path`, `list`: a list of strings) types its `value` output and its `default` (setting kind `value`); its `options` setting (`textList`) holds the choices of a `list` property, whose default must be a non-empty pick of them (other types ignore it) |
| `GET /api/v0/fs/directories?path=&hidden=` | the subfolders of a server folder (`{path, parent, entries: [{name, path}]}`, sorted by name, no files, dot-folders only with `hidden=true`); an empty `path` lists the configured roots (`Files.Roots`; none with `Files.Disabled`, where every other `path` is outside the roots); `404` for a missing folder, `422` on `/path` for a relative path, one holding a NUL byte, one outside the roots (also when a symlink on the way leads outside a root, whether its target exists or not, so nothing outside the roots can be probed), a path naming no folder (a file, a path through a file, a symlink loop, a name too long; its `/path` detail is `not a folder`, which the folder picker relies on to go to the parent) or an unreadable folder; `hidden=false` only filters dot-folders out of the listing, it is not access control: a dot-folder inside a root asked for by its `path` is listed; `400` for a repeated `path` or a `hidden` other than `true`/`false`. The web UI's folder picker uses it; the logic is `libs/fsbrowse` |

Run and schedule ids are tempo's UUID strings; a malformed one is a `404`, like an unknown one. The conversion
profiles (`/profiles`) were removed on 2026-12-07: their encoding settings are the Re-encode node's, and every
`/profiles` path is a `404` (`TestProfilesRouteIsGone`).

## Invariants

- **The spec and the router must match exactly.** `TestOpenAPICoversAllRoutes` fails when a mounted
  (method, path) is undocumented or a documented one is not mounted. `TestOpenAPIResponseContract` sends real
  requests and validates status, content type and body against the spec with kin-openapi — a renamed field, a
  dropped `required` or an undocumented status fails there.
- **Spec paths are mount-relative.** `/api/v0` lives only in the spec's `servers` entry and in `apiV0MountPrefix`;
  `.spectral.yaml`'s `no-hardcoded-api-base` rule rejects `/api` in a `paths` key. Every operation needs an
  `operationId`, a defined tag and a description (spectral errors).
- **Routes are registered with their full path on the root router, not on a `PathPrefix` subrouter**
  (`apiMount.handle`). With gorilla/mux a later subrouter match clears an earlier "method mismatch", turning `405`
  into `404`. For the same reason the UI catch-all puts its not-the-API matcher first (`attachUI`).
- **All of `/api` belongs to the API** (`isAPIPath`): an unknown path under it — including the reference app's
  removed `/api/v0/notes` or `/api/key/v0/...` — is a problem+json `404`, never the UI's `index.html`
  (`TestUIIsTheCatchAllOutsideTheAPI`).
- **Handlers hold no business logic.** They decode, call the module, map the result. Wire structs
  (`jobResponse`, `runResponse`, ...) are mapped explicitly from module types, never the module types themselves.
- **Every error is RFC 9457 problem+json** (`go-bumbu/http/problemjson`, type base `https://videoconv.local/probs`),
  including unknown API paths (`404`) and wrong methods (`405`). Outside `/api` they stay plain text.
  `Env.Production: true` switches the writer to masked mode: status and instance only.
- **Every problem is logged unmasked, with a reference.** `withRequestID` (`app/router/requestid.go`) wraps the whole
  handler: it keeps a well-formed inbound `Request-Id` or generates one, and echoes it on the response. The request
  log's `req-id`, the problem body's `reference` and the `problem` log line (`logProblem`, `OnProblem` hook: full
  detail, field errors; error level for 5xx, info otherwise) all carry it, so a masked answer stays traceable.
- **Internal errors are logged, never returned.** Handlers log the real error and answer a generic
  `500 internal "unexpected error"`.

## Error mapping

| Source | Status | Slug |
|---|---|---|
| body not one valid JSON object, unknown field, over 1 MiB (`decodeJSON`) | 400 | `bad_request` |
| `jobs.ErrJobNotFound`, `ErrRunNotFound`, `ErrScheduleNotFound` | 404 | `not_found` |
| `jobs.ErrQueueFull` | 429 | `queue_full` |
| `jobs.ErrTooManySchedules` (`MaxSchedulesPerJob`, 5; `JobsHandler.writeError`, detail `a job has at most 5 schedules`) | 422 | `validation_error`, no field |
| `jobs.ErrTooManySchedules` on a pipeline (`MaxSchedulesPerPipeline`, 5; `PipelinesHandler.writeError`, detail `a pipeline has at most 5 schedules`) | 422 | `validation_error`, no field |
| `jobs.ErrScheduleNotFound` on a pipeline, a schedule of another pipeline included | 404 | `not_found` |
| a `tail` that is not one integer from 1 to 1000 | 400 | `bad_request` |
| a repeated `path`, or a `hidden` other than `true` / `false` (`FoldersHandler.List`) | 400 | `bad_request` |
| `fsbrowse.ErrNotFound` | 404 | `not_found` |
| `fsbrowse.ErrOutsideRoots`, `ErrNotDirectory`, `ErrNotReadable` (pointer `/path`) | 422 | `validation_error` |
| `jobs.*ValidationError` (`WriteValidation`, pointer `/<field>`) | 422 | `validation_error` |
| `pipelines.ErrNotFound` (an unknown or malformed id) | 404 | `not_found` |
| `pipelines.*ValidationError` (pointer `/<field>`, e.g. `/name`, `/graph/edges/0/to/node`), from a save or a validation | 422 | `validation_error` |
| a `PUT /pipelines/{pipelineId}` or `POST /pipeline-validations` body without `graph` (`PipelinesHandler.writeGraphRequired`, pointer `/graph`) | 422 | `validation_error` |
| running or previewing a pipeline that is not `valid` (`PipelinesHandler.checkRunnable`, pointer `/graph`) | 422 | `validation_error` |
| `pipelines.ErrNotFound` from `GetPreview` (`PipelinesHandler.GetPreview`, detail `preview <runId> of pipeline <pipelineId> not found`) | 404 | `not_found` |
| running or previewing a pipeline with a property that has neither a value nor a default, or a value of the wrong type, an empty list pick or a list item not among the options (`pipelines.Pipeline.CheckProperties`, pointer `/properties/<name>`) | 422 | `validation_error` |
| a defaults body without `properties` (`PipelinesHandler.SetDefaults`, pointer `/properties`) | 422 | `validation_error` |
| anything else | 500 | `internal` |

The jobs handler maps every `internal/jobs` error in one place, `JobsHandler.writeError`
(`app/router/handlers/jobs.go`); the pipelines handler likewise in `PipelinesHandler.writeError`
(`app/router/handlers/pipelines.go`, which also maps the `internal/jobs` errors of a pipeline's runs and
schedules), and the folders handler in `FoldersHandler.writeError`
(`app/router/handlers/folders.go`). A graph that breaks rules other than the document shape is saved, not a `422`:
the broken rules come back as `problems` (`{pointer, detail}`) and `valid` is false. A validation answers them the
same way, with nothing stored.

## Adding or changing an endpoint

1. Edit the spec; run `make spec-lint`.
2. Add the module method (business rules, typed errors) — [database.md](database.md).
3. Add the handler in `app/router/handlers/<area>.go`: extend the consumer-side interface, map wire structs.
4. Mount it in `attachApiV0` with `m.handle(method, path, handler)`.
5. Add a case to the contract test in `app/router/openapi_test.go` for every documented status you can trigger.
6. Add the method to `libs/client` and cover it in `app/router/client_test.go` (runs the client against the real
   router).
7. Update `webui/src/lib/api/types.ts` and `api.ts` if the UI uses it — [web-ui.md](web-ui.md).

The contract test validates a `text/plain` response (a run's log) by its documented media type only; every other
body is validated against its schema.

## Go client (`libs/client`)

Hand-written against the spec, stdlib only, shares no types with the server. It covers four areas:

- the server: `Info`;
- jobs: `Jobs`, `RunJob`, `JobRuns`, `JobRun`, `CancelJobRun`, `JobRunLog` and the schedule methods;
- pipelines: `Pipelines`, `Pipeline`, `CreatePipeline`, `UpdatePipeline`, `DeletePipeline`, `PipelineNodeTypes`,
  `ValidatePipelineGraph` (a `PipelineValidation`; a broken shape is `ErrValidation`, nothing is stored),
  `RunPipeline`, `SetPipelineDefaults`, `PipelineRuns` (a run is a `JobRun` with `PipelineID`, previews included, told apart by `Job`; follow it with `JobRun` / `JobRunLog`),
  `PreviewPipeline` (a `JobRun` of `pipeline-preview`, `reused` on a `200`) and `PipelinePreview` (its result, with
  `PreviewFile`, `MediaInfo`, `MediaTrack` and `PreviewItemError` (`Handled` on a failure sent to a wired error output), once the run ended),
  `PipelineNodeTypes` returns `NodeType` with `NodePort` (`Optional` on a shadowing value input or a repeatable input that may stay unwired, `Error` on an error output, `Repeat` on a repeatable stream input, `TypeFrom` on a port typed by a setting) and `NodeSetting`;
  a list property's value is a `[]string` in `RunPipeline`, `PreviewPipeline` and `SetPipelineDefaults`;
  `PipelineSchedules`, `CreatePipelineSchedule`, `UpdatePipelineSchedule`, `DeletePipelineSchedule` (with the jobs'
  `JobSchedule`, `JobScheduleInput` and `JobSchedulePatch` types);
  `Pipeline` and `PipelineSummary` carry `LastRun` (nil when the pipeline has no run in the history).
  `PipelineInput.Graph` is omitted when nil, and `UpdatePipeline` needs it. A graph is sent with `{}` and `[]`
  where its maps and slices are nil, never `null`;
- files: `Directories` (the server's folders inside the roots).

API failures come back
as `*client.Problem`, matching `client.ErrNotFound`, `ErrValidation` and `ErrQueueFull` (and `ErrUnauthorized`,
`ErrForbidden`, `ErrConflict` for what a proxy in front of the server may answer) with `errors.Is`. `RunJob` reports
a `200` (a run already in flight) as `reused`. `WithHeader` adds a header to every request, e.g. for such a proxy.

## Versioning

`v0` makes no stability promise. A breaking `v1` is a new spec file, a new `attachApiV1` with its own mount prefix
and its own contract tests; `isAPIPath` already covers every prefix under `/api`.
