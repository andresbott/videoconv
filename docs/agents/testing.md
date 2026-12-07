# Testing — gates, test layers, conventions

How to verify a change before calling it done, and what each test layer protects.
See [architecture.md](architecture.md) for the tiers the layers follow.

## Gates

| Target | What it runs |
|---|---|
| `make test` | `go test` on every package but `MEDIA_PKGS` (see below) — the fast suite, SQLite only; writes the cover profile `coverage.out` |
| `make test-alldbs` | the same packages with `-cover` and `TESTDBS_ALL=1`: module tests on Postgres too (needs docker) |
| `make coverage` | the coverage gate on `coverage.out`; runs no tests, so run `make test` first |
| `make lint` | `golangci-lint run` (v2; CI pins v2.13.2) |
| `make spec-lint` | spectral on `docs/openapi/api-v0.yaml` with `.spectral.yaml`, failing on warnings |
| `make ui-test` | `vue-tsc --noEmit` + `vitest run` + `prettier --check src/` (`npm run format:check`; fix with `npm run format`) in `webui/` |
| `make verify` | `test` + `license-check` + `lint` + `coverage` + `spec-lint` + `ui-test`; runs every check, then fails if any failed; benchmarks are not part of it, run `make benchmark` |

**Before calling work done run `make verify`, plus `make test-alldbs` when a store or migration changed.**
`verify` does not stop at the first failure: it runs every check and reports all failures in one run.

- **Coverage gate**: every package under `internal/` and `libs/` must reach **70%** on its own
  (`COVERAGE_THRESHOLD`), except those in `COVERAGE_SKIP` (below); `app/` is not gated. It reads the profile
  `make test` wrote, so `verify` runs the suite once; a package with no data in the profile fails. If a package falls
  below, write the missing tests — never lower the threshold or exclude the package.
- **License check**: `go-licence-detector` against `zarf/allowedLicenses.json`, indirect dependencies included. A new
  dependency with a license outside the list fails; ask before widening the list.
- **Lint**: `standard` linters plus `nolintlint`, `gocyclo` (15), `gocognit` (15), `nestif` (6) and `gosec`;
  complexity linters are skipped in `_test.go`. The `gofmt` formatter is enabled, so a file `gofmt` would change
  fails `make lint` (fix it with `gofmt -w`). A `//nolint` must name the linter and explain itself — fix the code
  instead when you can.

## Temporary exclusions: the media packages

The two media packages kept from the old CLI are outside the gates until they are repaired (`TODO.md` → "Fix the
media libraries"). This is the one sanctioned exception to "never exclude a package"; do not add to it. The third,
`internal/ffprobe`, left it on 2026-12-07: it was replaced by `libs/ffprobe`, which is inside every gate.

| Package | Tests (`make test`) | Coverage gate | Lint |
|---|---|---|---|
| `internal/ffmpegtranscode` | skipped (`MEDIA_PKGS`: `TestGetCmd` fails) | skipped (`COVERAGE_SKIP`; below 70%) | linters excluded (`.golangci.yaml` `linters.exclusions.paths`); `gofmt` checked |
| `internal/tmpl` | run | skipped (`COVERAGE_SKIP`) | linters excluded; `gofmt` checked |

Both packages are excluded from the linters but still checked by `gofmt`: golangci-lint v2 applies
`linters.exclusions.paths` to linters only, not to formatters. Both are `gofmt` clean, so keep them that way rather
than excluding them from the formatter too.

The lint findings behind the exclusion are gosec G204/G304 and govet's `reflect.Ptr`. `make benchmark` and
`make cover-report` still run `./...`, media packages included. Fixing them means repairing the test, bringing
`ffmpegtranscode` to 70%, resolving the lint findings, then deleting `MEDIA_PKGS` / `COVERAGE_SKIP` in the `Makefile`
and the `paths` entries in `.golangci.yaml`.

## CI vs local (known debt)

CI (`.github/workflows/go.yml`, `webui.yml`) runs on every PR, and only on PRs (a merge to `main` is
not re-checked; it already passed as a PR): `make test` + `make coverage` (after installing ffmpeg, so
`libs/ffprobe`'s test on real files runs; it skips where ffprobe is missing), the
golangci-lint action, `make license-check`, `make spec-lint`, and `make ui-test` + `make package-ui`. It does not run
`make verify` or the benchmarks, and it never runs Postgres. The planned fixes are in `TODO.md` → "Fix the verify
process"; follow them rather than inventing another scheme.

## Test layers

| Layer | Where | Protects |
|---|---|---|
| Modules | `internal/jobs/…_test.go`, `internal/pipelines/…_test.go` | business rules and persistence on every db: the example job's steps, failing and cancelled runs, coalesced triggers and schedule fires, pipeline schedules (fires that run their pipeline, per-pipeline coalescing, ownership, the cap, bulk delete), pipeline previews (the executor gets the real run id, one per pipeline beside a real run, listed in a pipeline's runs but never its `lastRun`), the queue limit, schedule validation, runs surviving a restart, shutdown stopping a running run; a pipeline validation that stores nothing and shares the shape check of a save; a list property's pick (an empty or non-option one refused as a default or run value) wired into load folder's optional extensions input for a run and a preview, and a graph saved before those reading back as sent; load folder probing each file through a fake prober (`fakeProber` in `fake_test.go`; its probed media in a preview, a probe failure or a file without video, cover art only included, on `failed` with a message starting with the path, a missing ffprobe or a service without a prober failing the whole source (in a run and a preview, an empty folder too, a missing folder reporting itself first), the per-file timeout, a canceled run), load folder's `failed` error output (a file the fake fails, wired as a handled failure that a run logs as a warning, unwired failing the run, a failed file through a Re-encode and a Container, its unknown media kept, a clashing sink on the error path being unhandled), a preview with only handled failures completing, a stored preview without the handled flag reading as unhandled, and the Re-encode nodes' prediction from their settings (each quality mode, scaling, each H.265 and H.264 profile, H.264's auto with a 10-bit source and each encoder, an already-small track copied only in the node's own codec and one in another codec re-encoded at the target, scaled rather than failing, on each node, cover art kept, an unknown bit rate estimated from the file's, or from its size, or re-encoded at the target, the copy and scale conflict as an item error, the quality factor staying positive over a codec's level range, H.264's quality level 0–51 and AV1's 0–63, AV1's bit depths (auto with an 8-bit, a 10-bit and a 4:2:2 source, always 4:2:0 Main, on each encoder; 10-bit through a preview into an mkv Container, `TestPreviewThroughReencodeAV1`), level 63 and the copy of an AV1 source only, each node's labels, encoder labels, settings and copy hint naming its codec, a node saved with the old quality setting invalid, one saved with the dropped Codec select valid), Re-encode's output keeping only the video tracks (cover art included) and refused by Save to folder, and the Container's join (tracks of each input's kind, video, audio, subtitle, in instance number order, renumbered; name, tags and source of the lowest video input; unknown media kept; a missing or unknown input an error; a folder of a good and a broken file, the broken one sent through a wired **Failed** to a Container, a handled failure only in a run and a preview (`TestMixedFolderThroughContainer`); a Container fed by both load folder outputs, a good file failing at it for the missing `video_2` item and a broken one, already handled, skipped silently, in a run and a preview (`TestFilesAndFailedIntoOneContainer`)), and the If node (`flow_test.go`: each measure of the media, the main video skipping cover art, an unknown video bit rate estimated or failing, a file bit rate from the size, no video failing every measure, each operator at and around the value; a run and a preview routing a 4K and a 720p file by height to their branches, a file from **Failed** failing at the If instead of taking **Else**, an unwired **Else** a problem), and the Merge node (`flow_test.go`: the two If branches joined by one Merge into one Container in a run and a preview, a file reaching one Merge on two wires failing at the Container, a Type that breaks a wire on either side, a stored Type that is not an option leaving the ports video, its numbered input refusing two wires into one instance and a wire into the bare `in`) |
| Router | `app/router/*_test.go` | the real jobs module on one SQLite file, no mocks but the pipelines' prober (`fakeProber`: one video track, a probe failure for a name containing `broken`): request ids, the problem log, client ip, `404` vs `405`, UI catch-all, identity headers ignored, the removed `/profiles` routes answering `404` |
| Contract | `app/router/openapi_test.go` | spec ⇄ routes coverage and response schemas ([api.md](api.md)); a preview held running by a wrapping executor (`heldPreviews`, `newDepsWith`) for the `200` reuse, the `404` before the end and a canceled preview; a preview listed in the pipeline's runs; a graph validation that stores nothing and refuses a broken shape with the pointers of a save (`TestValidatePipelineContractDetails`); a list property's defaults, run and preview values (request bodies checked against the spec too, `validateRequestBody`) and load folder's optional extensions input in the catalogue; `error` on every port of the catalogue (true only on load folder's `failed`) and a preview with a handled failure (`TestNodeTypesErrorOutput`, `TestPreviewHandledError`); `repeat` on every port of the catalogue, true only on the Container's `video`, `audio` and `subtitle` inputs and the Merge's `in` (`TestNodeTypesRepeatableInputs`); `typeFrom` only on the Merge node's `in` and `out` (`TestNodeTypesTypeFrom`); a setting's range, whole-number flag, show-when rule, option labels and help in the catalogue, the three Re-encode nodes' with no codec setting (`TestNodeTypesSettingRules`) |
| Client | `app/router/client_test.go`, `libs/client` | `libs/client` against the real router (load folder's error output, a handled preview failure and the Merge ports' `TypeFrom` read through it included); client error decoding |
| Process | `app/cmd/*_test.go` | config precedence and validation, bind errors, forced close of stuck handlers, one failing server stopping all, `runServer` wiring, the startup sweep of orphaned pipeline schedules |
| Libs | `libs/**/…_test.go` | each lib alone, no app fixtures; `libs/ffprobe` parses recorded ffprobe output (`testdata/*.json`), runs a fake `#!/bin/sh` ffprobe for its arguments, errors and cancellation, and probes the sample videos with the real binary (`TestProbeRealFiles`, skipped without ffprobe) — the only test that runs it |
| UI | `webui/src/__tests__/` | the shell (the editor's top bar in the same column as every page's, read from `App.vue`'s styles), the nav, the home page, the settings (no Profiles entry, `/settings/profiles` not found), the one `.sr-only` utility (`srOnly.spec.ts`, read from `main.css` and the views that use it), the router, `apiError.ts`, the jobs helpers, the runs table's hover and pointer (rows of both runs lists open their run on a click; `runsTableStyle.spec.ts` reads the cursor rules from `JobRunsTable.vue`), the preview calls of `api.ts`, the preview result (an item error sent to the error output marked as handled, an input with unknown media reading "media unknown" with no summary in its details) and the run dialog's Result and Log tabs, the folder field (`PathInput`), the multi-select with its "All" checkbox (`MultiSelectAll`), the pipeline page's Run form with a list property (fake timers: the pick saved 600 ms after the last change or when the dropdown closes, an emptied pick saved as `null` and flagged on Run, an equal pick's settled save keeping the server's message), the node settings form (its multi-select, folder picker, a list property's options and default (the picks of removed options dropped on the field's `change`, not while typing), and a wired optional input hiding its setting), its fields in the order of the node's value sockets on the canvas (`nodeFieldOrder.spec.ts`, for every node type of the fixture catalogue) and the node edit dialog's Escape with the picker open (real transitions, so PrimeVue binds its listener) and its Apply of a list default trimmed on the options field's blur (jsdom moves no focus on a click, so the test sends the `change` itself), each wire coloured like its socket and each socket type with a colour of its own (`wireColours.spec.ts`, read from the two components' styles), a repeatable input's handles (`inputHandles` and `instancePort` in `pipelineGraph.spec.ts`; in `pipelineEditor.spec.ts` a free Video 2 once Video 1 is wired, and a free Merge In 2 once In 1 is wired, with `updateNodeInternals` called for that node only, and a removed middle wire relabelling the others, the same after a reload; in `pipelineNodeRemeasure.spec.ts` the node asking Vue Flow to measure it again when its input handles change, once the new handle is rendered, and not otherwise), a wire into a port its node no longer has selected from the problems dialog and removed by Delete sent from the focused element, the **Invalid** button the dialog gives the focus back to (`pipelineEditorMissingPort.spec.ts`, the one editor spec on the real Vue Flow, not the stub, with real transitions, which `mountWithApp`'s `stubs` turns on), the wires a node edit drops (in `pipelineEditor.spec.ts`: a wire that already did not fit keeps its problem when another node or its own is edited, a property's type change drops its wires, a Merge's Type change drops its video wires), ports typed by a setting (`portType`, `inputsOf`, `outputsOf`, `inputHandles` of a Merge, a stored Type that is not an option giving video, `canConnect` and `fittingEdges` following its Type, in `pipelineGraph.spec.ts`), an error output marked on the canvas (`pipelineNodeErrorOutput.spec.ts`: its label's class and tooltip, its socket keeping its type's colour), the editor's **Preview** (its place before Save, disabled while unsaved, invalid or deleted with its hint, `previewPipeline('p1', {})` opening the run dialog on Result in the editor and following the run, a reused preview's toast and its status as the request answered it while the cached runs still list it as waiting, or while a runs fetch left in flight by the closed dialog answers late with it waiting, a `422`'s Run-tab link, any other failure's toast) and its header's narrow rules, `@container` rules on the header (icon only at 720px, tighter at 280px) (`editorHeaderStyle.spec.ts`, read from the view's styles), the editor's check of its unsaved changes (fake timers: 600 ms after the last graph edit, none for a node move, a stale answer ignored, back to the saved status after a save or an undo, a failed check's "Not checked" tag and reason) (Vitest + jsdom) |

## Conventions

- **Module tests use the real database, not mocks**: `TestMain` registers the testdbs targets, `forEachDB` runs the
  body once per db with a fresh database ([database.md](database.md)).
- **No sleeping on real work**: inject the slow part instead (`jobs.Cfg.ExampleStep` replaces the 50 ms stub step);
  a future module injects its clock through `Cfg.Now` instead of comparing with `time.Now`.
- **Handler-level tests go through the router** built with `router.New`, so middleware and problem+json mapping are
  exercised as in production.
- **Test files resolve repo files relative to themselves** (`runtime.Caller`), never relative to `go test`'s working
  directory (see `specDoc` in `openapi_test.go`).
- Table-driven tests are welcome; their branching is why the complexity linters skip test files.
