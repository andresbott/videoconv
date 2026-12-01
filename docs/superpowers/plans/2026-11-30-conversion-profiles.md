# Conversion Profiles Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** CRUD of conversion profiles (name, codec, encoder, container, quality mode + numbers, max height, H.265
profile, copy subtitles) through `/api/v0/profiles` and a Settings → Profiles page.

**Architecture:** A new business module `internal/profiles` owns its table, validation and seeding. `app/` wires it
into a new `ProfilesHandler` behind the contract-first spec; `libs/client` and the Vue UI each map the wire format
with their own types. Nothing runs ffmpeg in this change.

**Tech Stack:** Go, GORM via `go-bumbu/db/gormdb`, `go-bumbu/testdbs`, gorilla/mux, `go-bumbu/http/problemjson`,
kin-openapi contract tests, Vue 3 + PrimeVue + TanStack Query + Vitest.

**Spec:** `docs/superpowers/specs/2026-11-30-conversion-profiles-design.md`

## Global Constraints

- Layering `app/` → `internal/` → `libs/`; `internal/profiles` imports nothing from `app/` or `internal/jobs`.
- Persistence rules of `docs/agents/database.md`: private row type with `TableName()` = `"profiles"`, no GORM tags on
  domain types, GORM errors stop at the store, IDs generated in the module (`uuid.NewString()`, `github.com/google/uuid`
  already in go.mod), `Cfg.Now` injected, times UTC truncated to microseconds.
- Wire field names (camelCase, identical in spec, handlers, `libs/client`, `types.ts`): `id`, `name`, `videoCodec`,
  `encoder`, `container`, `qualityMode`, `bitrateSmall`, `bitrateMedium`, `bitrateHigh`, `bitrate`, `qualityLevel`,
  `maxHeight`, `h265Profile`, `copySubtitles`, `createdAt`, `updatedAt`.
- Enum values: videoCodec `h265`; encoder `software` | `vaapi` | `nvenc`; container `mkv` | `mp4`; qualityMode
  `bitrate_by_height` | `fixed_bitrate` | `quality_level`; h265Profile `auto` | `main` | `main10`.
- Limits: name trimmed, 1–64 characters, unique; bitrates in bits per second, integer 1–1 000 000 000; qualityLevel
  integer 0–51; maxHeight integer 144–4320 or absent.
- Mode rules: `bitrate_by_height` requires all three of `bitrateSmall/Medium/High`; `fixed_bitrate` requires `bitrate`;
  `quality_level` requires `qualityLevel`. A number belonging to another mode is a 422 on that field.
- `container: mp4` with `copySubtitles: true` is a 422 on `/copySubtitles`.
- `h265Profile` is optional on input, defaults to `auto`; always present in responses.
- Endpoints: `GET /profiles` (ordered by name, then id), `POST /profiles` (`201` + `Location`),
  `GET|PUT|DELETE /profiles/{profileId}` (`PUT` full replace, `DELETE` → `204`). Unknown or malformed id → `404`.
  Validation → `422` `validation_error` with one field error per broken field. No `409`.
- Starters seeded only when the module created the table in this start: "H.265 VAAPI" (h265, vaapi, mkv,
  bitrate_by_height 1500000/1900000/2200000, maxHeight 1080, copySubtitles true, h265Profile auto) and "H.265 NVENC"
  (same but nvenc, copySubtitles false, h265Profile main).
- UI: bitrates typed in kbps (integers), sent as bps; the form shows only the chosen mode's fields; the copy-subtitles
  toggle is disabled and off for MP4.
- Commits: one-line messages, `git add` as its own step, only on the `web-ui` branch (or a branch stacked on it).

## Review Focus

1. **Editing a profile without changing its name** must not trip the uniqueness rule — Task 2 test
   `TestUpdateKeepsOwnName`.
2. **Switching mode in the form after typing numbers** must not send the stale numbers (server would 422) — Task 5
   test `toProfileInput drops other modes' numbers`.
3. **Names differing only by surrounding whitespace** must clash, not create a lookalike — Task 2 test
   `TestNameTrimmedAndUnique`.
4. **Switching the container to MP4 while subtitles were on** must send `copySubtitles: false` — Task 5 test
   `toProfileInput forces copySubtitles off for mp4`.
5. **Deleting every profile, then restarting** must not bring the starters back — Task 2 test
   `TestSeedOnlyOnTableCreation`.

---

### Task 1: `internal/profiles` domain types and validation

**Files:**
- Create: `internal/profiles/profile.go`, `internal/profiles/validate.go`
- Test: `internal/profiles/validate_test.go`

**Interfaces:**
- Produces:
  - `type Input struct { Name, VideoCodec, Encoder, Container, QualityMode, H265Profile string; BitrateSmall, BitrateMedium, BitrateHigh, Bitrate *int64; QualityLevel, MaxHeight *int; CopySubtitles bool }`
  - `type Profile struct { ID string; Input; CreatedAt, UpdatedAt time.Time }`
  - String constants: `CodecH265`, `EncoderSoftware`, `EncoderVAAPI`, `EncoderNVENC`, `ContainerMKV`, `ContainerMP4`,
    `ModeBitrateByHeight`, `ModeFixedBitrate`, `ModeQualityLevel`, `H265Auto`, `H265Main`, `H265Main10`.
  - `type FieldError struct { Field, Msg string }` — `Field` is the wire name (`"bitrateSmall"`).
  - `type ValidationError struct { Errors []FieldError }` with `Error() string`.
  - `var ErrNotFound = errors.New("profile not found")`
  - `func normalize(in Input) (Input, error)` — trims name, defaults empty `H265Profile` to `auto`, returns
    `*ValidationError` listing every broken rule (all fields checked, not first-fail).

- [ ] **Step 1: Write the failing tests** — table-driven `TestNormalize` over a valid base input
  (`bitrate_by_height`, 1500000/1900000/2200000, mkv, vaapi) with cases, each asserting the exact set of `Field`s in
  the error (or no error):
  - valid base → nil, `H265Profile == "auto"`; `"  Foo  "` → name `"Foo"`
  - name `""`, `"   "`, 65 chars → `name`; 64 chars → ok
  - `videoCodec: "h264"` → `videoCodec`; `encoder: "qsv"` → `encoder`; `container: "avi"` → `container`;
    `qualityMode: "x"` → `qualityMode`; `h265Profile: "main12"` → `h265Profile`
  - bitrate_by_height missing `bitrateHigh` → `bitrateHigh`; `bitrateSmall: 0` → `bitrateSmall`;
    `1_000_000_001` → field error; `1_000_000_000` → ok
  - bitrate_by_height plus `qualityLevel: 22` → `qualityLevel`; plus `bitrate` → `bitrate`
  - fixed_bitrate with only `bitrate` → ok; missing → `bitrate`; with `bitrateSmall` → `bitrateSmall`
  - quality_level with `qualityLevel` 0 and 51 → ok; 52 or -1 → `qualityLevel`; missing → `qualityLevel`
  - `maxHeight` 143 / 4321 → `maxHeight`; 144, 4320, nil → ok
  - mp4 + `copySubtitles: true` → `copySubtitles`; mp4 + false → ok
  - two broken fields → both reported
- [ ] **Step 2: Run** `go test ./internal/profiles/ -run TestNormalize` — expect FAIL (undefined).
- [ ] **Step 3: Implement** the types in `profile.go` and `normalize` in `validate.go`. Keep each rule group in its
  own small helper so `gocyclo`/`gocognit` (15) stay green.
- [ ] **Step 4: Run** the same command — expect PASS.
- [ ] **Step 5: Commit** — `git add internal/profiles`, then `git commit -m "feat(profiles): domain types and validation"`.

### Task 2: `internal/profiles` store, service and seeding

**Files:**
- Create: `internal/profiles/profiles.go` (Service, Cfg, New), `internal/profiles/store.go` (row type, mapping)
- Test: `internal/profiles/profiles_test.go`
- Modify: `docs/agents/database.md` (first module with its own store: table `profiles`, seeding rule, unique index)

**Interfaces:**
- Consumes: Task 1 types, `normalize`.
- Produces:
  - `type Cfg struct { Now func() time.Time }` (nil → `time.Now`)
  - `func New(db *gorm.DB, cfg Cfg) (*Service, error)` — errors on nil db; checks `db.Migrator().HasTable` **before**
    `AutoMigrate`; seeds the two starters only when the table did not exist.
  - `func (s *Service) List(ctx context.Context) ([]Profile, error)` — order `name ASC, id ASC`; empty → non-nil empty slice.
  - `func (s *Service) Get(ctx context.Context, id string) (Profile, error)` — `ErrNotFound`; use `Take`.
  - `func (s *Service) Create(ctx context.Context, in Input) (Profile, error)`
  - `func (s *Service) Update(ctx context.Context, id string, in Input) (Profile, error)` — full replace, keeps
    `CreatedAt`, sets `UpdatedAt`.
  - `func (s *Service) Delete(ctx context.Context, id string) error` — `ErrNotFound` when nothing deleted.
  - Duplicate name: `gorm.ErrDuplicatedKey` → `&ValidationError{Errors: []FieldError{{"name", "a profile with this name already exists"}}}`.

Row: `profileRow` with columns mirroring `Input` (name `size:64` + `uniqueIndex`, enums `size:32`, nullable
`*int64`/`*int` numbers), `CreatedAt`/`UpdatedAt` stored UTC truncated to `time.Microsecond`.

- [ ] **Step 1: Write the failing tests**, using `TestMain` + `forEachDB` copied from `internal/jobs/jobs_test.go`
  and a fixed clock (`Cfg{Now: func() time.Time { return fixed }}`):
  - `TestSeedOnlyOnTableCreation`: `New` on a fresh db → `List` returns exactly `"H.265 NVENC"`, `"H.265 VAAPI"` (name
    order) with the Global Constraints values; delete both, call `New` again on the same db → `List` is empty.
  - `TestCreateGetList`: create a `fixed_bitrate` profile; `Get` returns it with non-empty `ID`, `CreatedAt == fixed`
    in UTC; it appears in `List`.
  - `TestCreateInvalid`: an input with name `""` → `*ValidationError` with field `name`; nothing stored.
  - `TestNameTrimmedAndUnique`: create `"Foo"`, then `"  Foo "` → `*ValidationError` field `name`.
  - `TestUpdateKeepsOwnName`: update a profile with the same name and new mode `quality_level`/22 → ok, the old
    bitrates are nil after `Get`, `CreatedAt` unchanged, `UpdatedAt` = new clock value.
  - `TestUpdateRenameClash`: rename B to A's name → `*ValidationError` field `name`.
  - `TestNotFound`: `Get`, `Update`, `Delete` on `"nope"` and on a random UUID → `errors.Is(err, ErrNotFound)`.
  - `TestDelete`: delete → `Get` is `ErrNotFound`.
  - `TestNameMaxFits`: a 64-character name round-trips on every db.
- [ ] **Step 2: Run** `go test ./internal/profiles/` — expect FAIL.
- [ ] **Step 3: Implement** `profiles.go` and `store.go`.
- [ ] **Step 4: Run** `go test ./internal/profiles/` and `make test-alldbs` (docker) — expect PASS on SQLite and Postgres.
- [ ] **Step 5: Update** `docs/agents/database.md`: replace "No module has a store of its own yet" with a short
  section on `internal/profiles` (table, unique name, seed-on-create rule).
- [ ] **Step 6: Commit** — `git add internal/profiles docs/agents/database.md`, then
  `git commit -m "feat(profiles): store, CRUD service and starter profiles"`.

### Task 3: API — spec, handlers, routing, wiring

**Files:**
- Modify: `docs/openapi/api-v0.yaml` (tag `profiles`, paths, schemas `Profile`, `ProfileInput`, `ProfileList`)
- Create: `app/router/handlers/profiles.go`
- Modify: `app/router/router.go` (`Cfg.Profiles handlers.ProfilesService`, required like `Jobs`),
  `app/router/api_v0.go` (`attachApiV0` takes it, mounts 5 routes), `app/cmd/server.go` (`modules.profiles`,
  `profiles.New(db, profiles.Cfg{})` in `newModules`, passed into `router.Cfg`)
- Test: `app/router/openapi_test.go` (`testDeps.profiles`, contract cases), `app/router/router_test.go` /
  `ui_test.go` (pass `Profiles` wherever `New(Cfg{...})` is built), `app/cmd` tests if they build `router.Cfg`
- Modify docs: `docs/agents/api.md` (endpoint rows, error mapping row for `profiles.ErrNotFound` /
  `*profiles.ValidationError`), `docs/agents/features.md` (new rows), `docs/agents/architecture.md` (layering
  diagram: `internal/profiles` as a wired module)

**Interfaces:**
- Consumes: Task 2 `*profiles.Service`.
- Produces:
  - `type ProfilesService interface { List(ctx) ([]profiles.Profile, error); Get(ctx, id string) (profiles.Profile, error); Create(ctx, in profiles.Input) (profiles.Profile, error); Update(ctx, id string, in profiles.Input) (profiles.Profile, error); Delete(ctx, id string) error }`
  - `type ProfilesHandler struct { Profiles ProfilesService; Problems *problemjson.Writer; Logger *slog.Logger }` with
    `List`, `Create`, `Get`, `Update`, `Delete` handler methods; `writeError` maps `ErrNotFound` → 404
    `"profile <id> not found"`, `*ValidationError` → `WriteValidation` with one `FieldError{Pointer: "/"+f.Field}` per
    error, else 500 `"unexpected error"`.
  - Wire structs `profileRequest` (numbers as pointers; `h265Profile` optional) and `profileResponse`
    (`omitempty` on absent numbers), decoded with the existing `decodeJSON` (unknown field → 400).
  - Spec: `ProfileInput` requires `name, videoCodec, encoder, container, qualityMode, copySubtitles`; `Profile` also
    requires `id, h265Profile, createdAt, updatedAt`; enums as in Global Constraints; numbers `integer` with the
    limits; `additionalProperties: false` on input.

- [ ] **Step 1: Edit the spec**; run `make spec-lint` — expect PASS.
- [ ] **Step 2: Run** `go test ./app/router/ -run TestOpenAPICoversAllRoutes` — expect FAIL (documented, not mounted).
- [ ] **Step 3: Write contract cases** in `TestOpenAPIResponseContract`: `GET /profiles` 200; `POST` valid 201 with
  `Location: /api/v0/profiles/<id>`; `POST` `{name:""…}` 422; `POST` unknown field 400; `GET /profiles/{id}` 200 and
  404; `PUT` 200, 422 (`mp4` + `copySubtitles: true`, pointer `/copySubtitles`), 404; `DELETE` 204 and 404. Add an
  internal-error case with a `failingProfiles` fake (500).
- [ ] **Step 4: Implement** the handler, mount, `router.Cfg.Profiles` (`"router: Profiles is required"`) and the
  `server.go` wiring.
- [ ] **Step 5: Run** `go test ./app/...` — expect PASS.
- [ ] **Step 6: Update** `api.md`, `features.md`, `architecture.md`.
- [ ] **Step 7: Commit** — `git add docs app`, then `git commit -m "feat(api): profiles CRUD endpoints"`.

### Task 4: `libs/client` profiles

**Files:**
- Create: `libs/client/profiles.go`, `libs/client/profiles_test.go`
- Modify: `app/router/client_test.go` (`testProfilesClient`), `docs/agents/api.md` (client section lists profiles)

**Interfaces:**
- Produces: `type Profile struct` and `type ProfileInput struct` with the wire fields (numbers as pointers);
  `func (c *Client) Profiles(ctx) ([]Profile, error)`, `Profile(ctx, id string) (Profile, error)`,
  `CreateProfile(ctx, in ProfileInput) (Profile, error)`, `UpdateProfile(ctx, id string, in ProfileInput) (Profile, error)`,
  `DeleteProfile(ctx, id string) error`; ids path-escaped like `runPath`.

- [ ] **Step 1: Write failing tests**: `libs/client/profiles_test.go` against a fake server (pattern of
  `jobs_test.go`): each method hits the right method+path, decodes the body, a 422 matches `ErrValidation`, a 404
  matches `ErrNotFound`, an id with `/` is escaped. `testProfilesClient` in `app/router/client_test.go`: list shows
  the two starters, create → get → update → delete → get is `ErrNotFound`.
- [ ] **Step 2: Run** `go test ./libs/client/ ./app/router/ -run 'Profile|TestClientAgainstRouter'` — expect FAIL.
- [ ] **Step 3: Implement** `libs/client/profiles.go`.
- [ ] **Step 4: Run** the same — expect PASS; `make coverage` keeps `libs/client` ≥ 70%.
- [ ] **Step 5: Commit** — `git add libs/client app/router/client_test.go docs/agents/api.md`, then
  `git commit -m "feat(client): profiles methods"`.

### Task 5: Web UI — Settings → Profiles

**Files:**
- Modify: `webui/src/lib/api/types.ts` (`Profile`, `ProfileInput`, enum union types), `webui/src/lib/api/api.ts`
  (`listProfiles`, `createProfile`, `updateProfile`, `deleteProfile`), `webui/src/composables/useApi.ts`
  (`queryKeys.profiles = ['profiles']`, `useProfiles`, `useCreateProfile`, `useUpdateProfile`, `useDeleteProfile`, each
  mutation invalidating `['profiles']`)
- Create: `webui/src/lib/profiles.ts`, `webui/src/views/settings/ProfilesView.vue`,
  `webui/src/components/profiles/ProfileDialog.vue`
- Modify: `webui/src/router/index.ts` (child `profiles`, name `settings-profiles`, lazy import),
  `webui/src/components/settings/SettingsSidebar.vue` (entry `Profiles`, icon `pi pi-sliders-h`, between Appearance
  and Jobs), `webui/src/__tests__/helpers.ts` (route `settings-profiles`)
- Test: `webui/src/__tests__/profiles.spec.ts`, `webui/src/__tests__/Settings.spec.ts`
- Modify docs: `docs/agents/web-ui.md` (layout row for the profiles page, query key `['profiles']`)

**Interfaces:**
- Produces in `lib/profiles.ts`:
  - `type ProfileForm = { name: string; videoCodec: 'h265'; encoder: Encoder; container: Container; qualityMode: QualityMode; bitrateSmallKbps: number | null; bitrateMediumKbps: number | null; bitrateHighKbps: number | null; bitrateKbps: number | null; qualityLevel: number | null; maxHeight: number | null; h265Profile: H265Profile; copySubtitles: boolean }`
  - `toProfileForm(p?: Profile): ProfileForm` — bps → kbps (`/1000`); defaults for a new profile: h265, vaapi, mkv,
    bitrate_by_height, empty numbers, maxHeight 1080, h265Profile auto, copySubtitles true.
  - `toProfileInput(f: ProfileForm): ProfileInput` — trims name, kbps → bps (`*1000`), only the chosen mode's numbers,
    `maxHeight` omitted when null, `copySubtitles` false when container is mp4.
  - `profileSummary(p: Profile): string` — e.g. `"H.265 · VAAPI · MKV · 1500 / 1900 / 2200 kbps by height"`,
    `"… · 2000 kbps"`, `"… · quality 22"`.
  - Label maps `ENCODER_LABELS` (`Software (libx265)`, `VAAPI`, `NVENC`), `MODE_LABELS` (`Bitrate by height`,
    `Fixed bitrate`, `Quality level`).
- Page: a settings card listing each profile (name, `profileSummary`, Edit, Delete with PrimeVue confirm), a
  **New profile** button; `ProfileDialog` (`v-model:visible`, prop `profile: Profile | null`) holds the form, shows
  only the chosen mode's inputs, disables the subtitles toggle for MP4, saves with `mutateAsync`, closes on success,
  shows `fieldErrors(err)` under each input (keys are wire names; map `bitrateSmall` → the small-kbps input, etc.)
  and `apiErrorMessage` for anything else.

- [ ] **Step 1: Write failing tests** in `profiles.spec.ts`:
  - `toProfileInput drops other modes' numbers`: form in `quality_level` with stale `bitrateSmallKbps: 1500` →
    input has `qualityLevel` and no `bitrateSmall`/`bitrate*` keys.
  - `toProfileInput converts kbps to bps`: 1500/1900/2200 → 1500000/1900000/2200000.
  - `toProfileInput forces copySubtitles off for mp4`.
  - `toProfileForm round-trips a Profile` (bps → kbps → bps equal).
  - `profileSummary` for each mode.
  - Dialog: mounting `ProfileDialog` with `createProfile` mocked to reject `problem(422, {errors:[{pointer:'/name', detail:'a profile with this name already exists'}]})` shows that text; switching mode to Fixed bitrate hides the three tier inputs.
  - View: `ProfilesView` with `listProfiles` mocked lists both names and summaries.
  - `Settings.spec.ts`: sidebar order becomes `['Appearance', 'Profiles', 'Jobs', 'About']`.
- [ ] **Step 2: Run** `cd webui && npx vitest run` — expect FAIL.
- [ ] **Step 3: Implement** API functions, hooks, `lib/profiles.ts`, dialog, view, route, sidebar entry.
- [ ] **Step 4: Run** `make ui-test` — expect PASS (vue-tsc + vitest).
- [ ] **Step 5: Update** `docs/agents/web-ui.md`.
- [ ] **Step 6: Commit** — `git add webui docs/agents/web-ui.md`, then `git commit -m "feat(webui): settings page to manage conversion profiles"`.

### Task 6: Full verification

- [ ] **Step 1: Run** `make verify` — expect every check to pass (test, license, lint, coverage incl.
  `internal/profiles` ≥ 70%, spec-lint, ui-test).
- [ ] **Step 2: Run** `make test-alldbs` — expect PASS on Postgres (the store changed).
- [ ] **Step 3: Run the app** (`make run-ui`), open Settings → Profiles: the two starters are listed; create, edit
  (switch mode), delete; MP4 disables the subtitles toggle; a duplicate name shows the error under Name.
