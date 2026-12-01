# Web UI — Vue SPA embedded in the binary

`webui/` is a small Vue 3 single-page app on the stack of [aether](https://github.com/andresbott/aether): TypeScript,
Vite, PrimeVue (Aura preset, `c` prefix), TanStack Query for server state, axios, Vitest. Today it is the shell the
video conversion UI will grow into: the pipelines (the home page, each pipeline's page, and their editor) and the settings (appearance, profiles, jobs, about). `app/spa`
embeds its build into the Go binary. See [api.md](api.md) for the contract it consumes.

## Layout

| Path | Role |
|---|---|
| `src/lib/api/types.ts` | wire types, hand-written from the spec (like `libs/client`, no shared types) |
| `src/lib/api/client.ts`, `api.ts` | one axios instance on `/api/v0`; one function per operation |
| `src/lib/apiError.ts` | **the one place** that reads problem+json: `apiErrorMessage`, `apiErrorStatus`, `fieldErrors` |
| `src/composables/useApi.ts` | TanStack Query hooks and `queryKeys`; mutations invalidate exactly what they change |
| `src/App.vue` | the shell: a full-width top bar in the accent colour (brand linking home on the left, a **Settings** cog on the right, highlighted on the settings pages) over the scrolling content. Bar and pages share one centred column (`--app-content-max-width`). A route with `meta.fullWidth` (the pipeline editor) drops the column and the padding and gets the whole area under the bar, which it lays out and scrolls itself. No sidebar, no search, no profile menu; the server version is in Settings → About |
| `src/composables/useDebouncedSave.ts` | collects changes by key and sends them in one batch a delay after the last one (`change`, `flush`); batches go out in order, each to the target (`target()`) read when it was taken; `busy(key)` tells reactively whether a key has a change pending or in a batch not settled yet; what is pending is flushed on unmount, and on `pagehide` the batches still waiting their turn and what is pending are merged in order (newer values win) and go at once, outside the queue, to the optional `sendOnPageHide(target, changes)`, one call per target (the listener is added during setup and removed on unmount); the queue then skips those waiting batches, so a page restored from the back/forward cache does not send their older values after it, and their keys stay `busy` until that send settles. It can still race the batch already being sent for the same key, and an older value may then land last. The pipeline page saves property defaults with it |
| `src/composables/useQueryTab.ts` | the open tab of a page kept in the URL as `?tab=`: a writable computed over the allowed tabs that reads the default for a missing, unknown or repeated value, and on a set replaces the URL (`router.replace`, other query keys kept; setting the open tab does nothing). The pipeline page and the jobs page use it |
| `src/composables/useTheme.ts` | module-level UI preferences kept in `localStorage`: light / dark / auto mode and accent theme (`src/theme.ts` holds the palettes) |
| `src/views/settings/`, `src/components/settings/` | the settings, after codex: `SettingsShell` (title + left nav, `SettingsSidebar`) around Appearance (theme, mode), Profiles, Jobs and About (server version and commit) |
| `src/views/settings/ProfilesView.vue`, `src/components/profiles/ProfileDialog.vue`, `src/lib/profiles.ts` | the conversion profiles: a card listing each profile with a one-line summary (`profileSummary`), **New profile** / edit open `ProfileDialog`, delete asks through the app's `ConfirmDialog`. The dialog shows only the chosen quality mode's numbers, takes bitrates in kbps, disables subtitle copy for MP4 and puts each `422` field message under its input. `lib/profiles.ts` holds the pure form mapping: `toProfileForm` (bps → kbps, defaults of a new profile) and `toProfileInput` (only the chosen mode's numbers, kbps → bps, subtitles off for MP4) |
| `src/views/PipelinesView.vue`, `src/components/pipelines/NewPipelineDialog.vue`, `src/components/pipelines/PipelineStatusTags.vue` | the home page `/` (route `home`): pipelines are the app's main object, listed in a table after the jobs page of ifmrip: title with a count (`n pipelines, m invalid`), **New pipeline**, columns name (a real link), description, status (`PipelineStatusTags`: a `Valid` / `Invalid` tag and, beside it, a tag with the state of the pipeline's `lastRun`, labelled and coloured by `statusLabel` / `statusSeverity` of `lib/jobs.ts`, its end time in the tooltip; no run tag when the pipeline has no `lastRun`), updated, and run / edit graph / duplicate / delete actions; a row (or the name) opens the `pipeline` route (`/pipelines/:id`), run (disabled when invalid) posts `{properties: {}}` at once, so the server uses the stored defaults, and toasts "Run queued" or, on a `200`, "Already running"; a `422` naming properties (`propertiesOfRunErrors`) shows a warning in the view's own toast group `pipelines-run` that names them and links to the pipeline's Run tab (`?tab=run`), any other failure an error toast; edit opens the `pipeline-editor` route (`/pipelines/:id/edit`), duplicate copies the pipeline as "Name (copy)" (`copyName` picks a free name; `useDuplicatePipeline` reads the pipeline and creates the copy) and toasts, **New pipeline** asks for a name (a `422` shows under the field), creates an empty pipeline and opens its editor, delete asks through `ConfirmDialog` |
| `src/views/PipelineDetailView.vue` | a pipeline's page `/pipelines/:id` (route `pipeline`), in the centred column: back link, name with the same `PipelineStatusTags` (validity and last run), description and **Edit graph** (duplicating is on the pipelines list); a warning with the problem count when invalid; then two tabs, the open one in the URL (`?tab=run\|runs`, anything else is `run`, through `useQueryTab`): a Run tab with a field per property (`propertiesOf`: name, type, its default as the starting value; a property with neither a value nor a default is flagged under its field and not sent, and a run's `422` on `/properties/<name>` (no value, wrong type) shows the server's message under that field with a "Some properties need a valid value" toast (`runErrorsByProperty`); every edit is saved as the property's new default through `PATCH /pipelines/{id}/defaults` with no save step: text and number 600 ms after the last change or on blur, a toggle at once, a cleared field removes the default; a folder (`path`) property has a browse button next to its input that opens `FolderPickerDialog` at the typed folder, and the folder chosen there fills the input and is saved at once, like a toggle; `useDebouncedSave` batches the changes and flushes them before Run (which does not wait for the save), on route leave or update and on unmount, and when the browser unloads the page (`pagehide`) sends them with `fetch(..., {keepalive: true})` (`setPipelineDefaultsKeepalive`; axios requests are dropped on unload), with no leave prompt; a failed save toasts (the server's message and "The change was not saved.") and the field shows the stored default again (the save refetches `['pipelines', id]` whether it succeeded or failed; a successful one, through axios or the keepalive `fetch` alike, also writes the saved defaults into that cached pipeline at once, so a refetch that fails keeps them, and a failed refetch keeps the page on the pipeline already loaded, with the refresh notice, instead of the load error). The form resets from the pipeline when its id or its property names and types change; otherwise it follows the server except for edits in progress: on every refetch (each second while a run is active, every 15 seconds otherwise) a field shows its stored default unless `busy` (its change is pending or in a batch still being sent), so a default changed elsewhere shows up and typing is never overwritten) and **Run** in an action row (disabled when invalid; a `200` toasts "Already running"; once the run is accepted the page switches to Runs, unless the page has been unmounted (the user left it, even if they came back to the same pipeline) or now shows another pipeline), and a Runs tab (`JobRunsTable` without the Job column, cancel, a row opens `JobRunLogDialog`). The form's values and the runs query live in the view, not in the panels, so they survive a tab switch and the runs keep polling while hidden |
| `src/views/PipelineEditorView.vue`, `src/components/pipelines/` (`NodePalette`, `PipelineNode`, `NodeDetailsPanel`, `NodeEditDialog`, `NodeSettingsForm`, `ProblemsPanel`), `src/lib/pipelines.ts` | the visual pipeline editor on `@vue-flow/core`, route `pipeline-editor` (`/pipelines/:id/edit`), a top-level `fullWidth` route outside the settings: a header (back link to the pipeline's page, name, description, an "Unsaved changes" tag, **Save**), the catalogue on the left grouped by category (drag onto the canvas, or click to add at the viewport centre), the canvas (one custom node type `pipeline`: a handle per port named after it and coloured by type, a property's output by its `type` setting (`outputsOf`), the value of each value input with no wire shown read only; wires only where `canConnect` allows; Delete or Backspace removes the selection with its wires), the selected node read only on the right (`NodeDetailsPanel`: `nodeFields`, a wired input shows the node it comes from, **Edit**, **Delete node**) and the saved version's problems below, which also outline their nodes and wires in red. A double click on a node, or **Edit**, opens `NodeEditDialog`: `NodeSettingsForm` on a copy of the node's settings and unwired inputs (a form by setting `kind`; `textList` is one value per line; a property's `type` is a dropdown and its `default` (kind `value`) is edited as that type, a default the new type cannot hold is dropped), applied on **Apply** and dropped on **Cancel**; after Apply, `fittingEdges` drops the wires a property's type change broke. The canvas state is the view's own `nodes`/`edges` refs (passed to Vue Flow as `:nodes`/`:edges`, taking its changes back through `@update:nodes`/`@update:edges`); Save sends `fromFlow(...)` and a `422` shows under the name or description field and in a toast. While nothing is unsaved, a refetch whose `updatedAt` or name, description or graph differs from the loaded version reloads the canvas (the comparison ignores object key order, as the server answers settings and inputs with sorted keys; saving a property default from the pipeline page leaves `updatedAt` alone, so the content check keeps a later Save from putting the old default back). Leaving with unsaved changes asks first (`onBeforeRouteLeave`/`Update`, `beforeunload`). `lib/pipelines.ts` holds the pure parts: `toFlow`/`fromFlow` (drops dangling wires and inline values of wired inputs), `newNode` (defaults, unique property names `property`, `property2`, …), `propertyType` / `outputsOf` / `fittingEdges`, `propertiesOf` (the run form's fields), `propertiesOfRunErrors` (the property names of a run's `422`), `copyName`, `nodeFields`, `canConnect`, `problemsByElement` (pointer → node or edge id), `nodeTitle`, `groupByCategory` |
| `src/components/files/FolderPickerDialog.vue` | the folder picker of the Run form: lists the server's folders through `GET /fs/directories` (`useDirectories`, fetched only while open, never retried, never stale), opens at `start` (empty: the roots; a missing folder falls back to its nearest existing parent, a path naming a file (a `422` whose `/path` detail is `not a folder`, compared trimmed and case-insensitively) to its parent, any other `422` to the roots, with a note naming it), a click on a folder opens it, **Up** goes to the parent (from a root, to the roots), "Show hidden folders" adds the dot-folders, **Select this folder** emits `select` with the shown folder and closes. Only the Run form uses it; the editor's `NodeSettingsForm` path inputs have no picker |
| `src/views/settings/JobsView.vue`, `src/components/jobs/`, `src/lib/jobs.ts` | the jobs page, after aether's Tasks page, with the open tab in the URL (`?tab=jobs\|runs`, anything else is `jobs`, through `useQueryTab`): a Jobs tab (each job's last run or live stage, schedule summary, **Run now** that turns into the run's progress; a `200` answer toasts "Already in progress") and a Runs tab (`JobRunsTable`: status counts, cancel a waiting or running run, a row opens `JobRunLogDialog`). `JobScheduleDialog` lists, adds, edits and removes the job's schedules, with 6-field presets and a `422` shown under the cron field. `lib/jobs.ts` holds the pure helpers (status labels, progress text, the latest run per job) |
| `src/views/NotFoundView.vue` | the catch-all route of the client router |
| `src/views/`, `src/router/` | screens and routes |
| `src/__tests__/` | Vitest specs (kept despite the `**/__tests__` gitignore rule, via an explicit exception) |

## Invariants

- **Server state lives in TanStack Query; there is no client-side store.** Query defaults in `main.ts`: no refetch on
  focus, `retry: 1`, `staleTime` 30 s; mutations never retry. `useInfo` never goes stale: the server's build does not
  change under a running page.
- **UI state lives in the URL or in a composable, not a store.** The mode and theme are a `useTheme` singleton
  kept in `localStorage` (`useTheme`, applied in `main.ts` after PrimeVue
  installs, whose install would reset a swapped primary palette).
- **The job runs poll fast only while one is active**: `useJobRuns` refetches every second while a run is waiting
  or running, and every 15 seconds (`IDLE_POLL_MS`) when none is, so a run started elsewhere shows up (the jobs
  list `useJobs` does not poll); a run's log polls only while its dialog is open. Query keys are a factory in `useApi.ts`: `['info']`, and every jobs key starts with `jobs`
  (`['jobs']`, `['jobs','runs']`, `['jobs','runs',id,'log']`); a schedule change refetches `['jobs']` alone. Profiles
  live under `['profiles']`; every profile change refetches it. Pipelines live under `['pipelines']` (one pipeline is
  `['pipelines', id]`, so a pipeline change invalidating the list covers it; saving property defaults refetches only
  `['pipelines', id]`, as the list shows none); the node catalogue is `['pipeline-node-types']` and never goes stale.
  The server's folders are `['fs', 'directories', path, hidden]`, refetched on every open of the folder picker. A
  pipeline's runs are `['jobs', 'runs', 'pipeline', id]`, under the runs key, so running or canceling (which
  invalidate `['jobs', 'runs']`) refetches them; they poll every second while one is active. The pipeline list
  and one pipeline carry each pipeline's `lastRun`, so they poll every second too while a `lastRun` they hold is
  waiting or running. Otherwise these three poll every 15 seconds (`IDLE_POLL_MS`), because `refetchOnWindowFocus`
  is off (`main.ts`) and a run started elsewhere (another tab, the CLI, a schedule) would never show on an open page;
  like every poll, not while the tab is hidden (`refetchIntervalInBackground: false`). Running a pipeline also
  invalidates the list `['pipelines']` and that pipeline `['pipelines', id]` (both `exact`; the Run form survives the
  refetch, as it resets only when the property names or types change and otherwise only takes server defaults into
  fields with no edit in progress); canceling any run invalidates all of `['pipelines']`.
- **A failed refetch never replaces what is shown.** The pipeline list, a pipeline's page and the editor show the
  full load error only while nothing is loaded; when a poll (or any refetch) fails after a successful load they keep
  the loaded data (the rows, the Run form, the canvas with its unsaved changes) and show a small `warn` message
  (`data-test="refresh-error"`, above the table, the tabs or the canvas), not closable, which the next successful
  refetch clears: "Could not refresh the pipelines: …" on the list, and `pipelineRefreshError` on a pipeline ("This
  pipeline no longer exists." on a `404`, otherwise "Could not refresh this pipeline: …"). A pipeline's Runs tab does
  the same for its runs: the rows stay and "Could not refresh the runs: …" (`data-test="runs-refresh-error"`) shows
  above the table. A `404` on one pipeline
  is final: `usePipeline` never retries it (other failures are retried once) and stops polling, and the page
  (`deleted`) disables Run and the defaults autosave, the editor its Save; the loaded data and the notice stay, and a
  mutation's invalidation still refetches it, so the page recovers if the pipeline exists again.
- **A caller that needs every call's outcome uses `mutateAsync`**: `mutate`'s per-call callbacks fire for the latest
  call of the observer only.
- **Views never parse errors themselves**; they call `apiError.ts`. A `422` maps to per-field messages through the
  problem's JSON pointers (`/cron` → `cron`).
- **Problems come from the server only.** The editor shows the `problems` of the last pipeline the server answered
  (load or Save) and never re-validates on the client; `canConnect` is only the canvas's drawing guard. It accepts
  an edge already on the canvas, because Vue Flow re-runs `isValidConnection` on every edge it is handed and would
  otherwise drop a saved wire the server flags.
- **Same origin in production**: the UI is served by the Go binary, so no CORS and no base URL config.
- **The router mounts the UI as the catch-all for GET/HEAD outside `/api`**, after the API routes, so deep links and
  reloads reach `index.html` while an unknown API path stays a problem+json `404` (`TestUIIsTheCatchAllOutsideTheAPI`).

## Build and embed

- `make package-ui` runs `npm ci && npm run build` and copies `webui/dist/` into `app/spa/files/ui`, which
  `app/spa` embeds with `go:embed`. Its contents are gitignored except `.gitkeep`.
- A binary built without it serves a `503` "not built" page instead of failing, so a plain `go build` keeps working.
- `make build`, `make run-ui` and the release workflow run `package-ui` first — every release path must keep the
  `package-ui → goreleaser` order ([releasing.md](releasing.md)).

## Development

- `make ui-prepare` once, then `make run` in one terminal and `make ui-dev` in another: Vite hot reload, proxying
  `/api` to `BACKEND_URL` (default `http://localhost:8081`, the `make run` port). The proxy adds no headers: the API
  has no authentication.
- `make run-ui` builds the UI, then serves it embedded on `:8081`, no Vite involved.
- `make ui-test` runs `vue-tsc --noEmit` and `vitest run`; it is part of `make verify` and the `webui` workflow.
  `webui/vitest.config.ts` starts the test workers with `--no-experimental-webstorage`: Node 25+ ships a global
  `localStorage` that shadows jsdom's and is undefined without `--localstorage-file`.
