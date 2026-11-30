# Web UI — Vue SPA embedded in the binary

`webui/` is a small Vue 3 single-page app on the stack of [aether](https://github.com/andresbott/aether): TypeScript,
Vite, PrimeVue (Aura preset, `c` prefix), TanStack Query for server state, axios, Vitest. Today it is the shell the
video conversion UI will grow into: a placeholder home page and the settings (appearance, jobs, about). `app/spa`
embeds its build into the Go binary. See [api.md](api.md) for the contract it consumes.

## Layout

| Path | Role |
|---|---|
| `src/lib/api/types.ts` | wire types, hand-written from the spec (like `libs/client`, no shared types) |
| `src/lib/api/client.ts`, `api.ts` | one axios instance on `/api/v0`; one function per operation |
| `src/lib/apiError.ts` | **the one place** that reads problem+json: `apiErrorMessage`, `apiErrorStatus`, `fieldErrors` |
| `src/composables/useApi.ts` | TanStack Query hooks and `queryKeys`; mutations invalidate exactly what they change |
| `src/App.vue` | the shell: a full-width top bar in the accent colour (brand linking home on the left, a **Settings** cog on the right, highlighted on the settings pages) over the scrolling content. Bar and pages share one centred column (`--app-content-max-width`). No sidebar, no search, no profile menu; the server version is in Settings → About |
| `src/views/HomeView.vue` | the home page `/`: a placeholder ("Videoconv", "Video conversion coming soon.") |
| `src/composables/useTheme.ts` | module-level UI preferences kept in `localStorage`: light / dark / auto mode and accent theme (`src/theme.ts` holds the palettes) |
| `src/views/settings/`, `src/components/settings/` | the settings, after codex: `SettingsShell` (title + left nav, `SettingsSidebar`) around Appearance (theme, mode), Profiles, Jobs and About (server version and commit) |
| `src/views/settings/ProfilesView.vue`, `src/components/profiles/ProfileDialog.vue`, `src/lib/profiles.ts` | the conversion profiles: a card listing each profile with a one-line summary (`profileSummary`), **New profile** / edit open `ProfileDialog`, delete asks through the app's `ConfirmDialog`. The dialog shows only the chosen quality mode's numbers, takes bitrates in kbps, disables subtitle copy for MP4 and puts each `422` field message under its input. `lib/profiles.ts` holds the pure form mapping: `toProfileForm` (bps → kbps, defaults of a new profile) and `toProfileInput` (only the chosen mode's numbers, kbps → bps, subtitles off for MP4) |
| `src/views/settings/PipelinesView.vue`, `src/components/pipelines/NewPipelineDialog.vue` | the pipelines list page: a card with each pipeline's name, description, `n nodes` and an `Invalid` tag when `!valid`; a row opens the `pipeline-editor` route (`/pipelines/:id`, a placeholder until the editor view lands), **New pipeline** asks for a name (a `422` shows under the field), creates an empty pipeline and opens its editor, delete asks through `ConfirmDialog` |
| `src/views/settings/JobsView.vue`, `src/components/jobs/`, `src/lib/jobs.ts` | the jobs page, after aether's Tasks page: a Jobs tab (each job's last run or live stage, schedule summary, **Run now** that turns into the run's progress; a `200` answer toasts "Already in progress") and a Runs tab (`JobRunsTable`: status counts, cancel a waiting or running run, a row opens `JobRunLogDialog`). `JobScheduleDialog` lists, adds, edits and removes the job's schedules, with 6-field presets and a `422` shown under the cron field. `lib/jobs.ts` holds the pure helpers (status labels, progress text, the latest run per job) |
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
- **The job runs poll only while one is active**: `useJobRuns` refetches every second while a run is waiting or
  running, and stops when none is; a run's log polls only while its dialog is open. Query keys are a factory in
  `useApi.ts`: `['info']`, and every jobs key starts with `jobs` (`['jobs']`, `['jobs','runs']`,
  `['jobs','runs',id,'log']`); a schedule change refetches `['jobs']` alone. Profiles live under `['profiles']`; every
  profile change refetches it. Pipelines live under `['pipelines']` (one pipeline is `['pipelines', id]`, so a pipeline
  change invalidating the list covers it); the node catalogue is `['pipeline-node-types']` and never goes stale.
- **A caller that needs every call's outcome uses `mutateAsync`**: `mutate`'s per-call callbacks fire for the latest
  call of the observer only.
- **Views never parse errors themselves**; they call `apiError.ts`. A `422` maps to per-field messages through the
  problem's JSON pointers (`/cron` → `cron`).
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
