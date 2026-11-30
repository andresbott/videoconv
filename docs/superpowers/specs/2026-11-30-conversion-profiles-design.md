# Conversion profiles — design

Date: 2026-11-30. Status: draft for approval (builder check done).

## Intent

videoconv is becoming a web app for converting videos. A conversion is driven by a **profile**: a named preset such as
"H.265, VAAPI, MKV, ~2 Mbps by height". This change adds a **Profiles** page under Settings where the user creates,
views, edits and deletes profiles.

The split the user set: **the ffmpeg recipe is code; a profile is only the numbers and choices that feed it.** The user
never edits ffmpeg flags or Go templates in the UI. The old CLI's templates in `zarf/templates/`
(`vaapi_h265.tmpl.json`, `nvec_h265.tmpl.json`) are the inspiration for which settings a profile carries.

## Goals

- CRUD of profiles through the UI (Settings → Profiles) and the REST API (`/api/v0/profiles`).
- A profile holds: name, video codec, encoder, container, a quality mode with that mode's numbers, an optional max
  height, and a subtitles toggle.
- Three quality modes, picked per profile; the form shows only the chosen mode's fields.
- Two starter profiles on a fresh install, matching today's templates.

## Non-goals

- **Running a conversion.** Turning a profile into an ffmpeg command belongs to the transcode job, which does not
  exist yet. Nothing in this change calls ffmpeg, and `internal/tmpl`, `internal/ffmpegtranscode`, `internal/ffprobe`
  stay untouched and unwired.
- Audio settings: audio is copied for now (both templates leave it as a TODO). No audio field.
- Codecs other than H.265 (H.264 / AV1 are easy to add later as enum values).
- Editing the ffmpeg recipe, raw flags or templates from the UI.
- Hardware device configuration (e.g. `/dev/dri/renderD128`): that is server config, added with the transcode job.
- Import / export, duplication, ordering of profiles.

## Anti-goals

- A profile form that is really a flag editor (free-form args, key/value bags like the old CLI's `Args map`).
- A profile that can be saved half-filled and blow up later at conversion time.

## Constraints (from the repo)

- Layering `app/` → `internal/` → `libs/`; modules never import each other ([architecture.md](../../agents/architecture.md)).
- Contract-first API: `docs/openapi/api-v0.yaml` is the source of truth; contract tests and spectral must pass
  ([api.md](../../agents/api.md)).
- Module persistence rules: private row types with `TableName()`, no GORM tags on domain types, GORM errors stop at the
  store, IDs from `crypto/rand`, injected clock, UTC microsecond times, tests on every DB via `testdbs`
  ([database.md](../../agents/database.md)).
- UI: TanStack Query, no store; errors only through `apiError.ts`; `422` field errors via JSON pointers
  ([web-ui.md](../../agents/web-ui.md)).
- Gates in [testing.md](../../agents/testing.md).

## Approaches considered

1. **New `internal/profiles` module, database table with one column per setting.** — **Chosen by the user.** Follows
   the documented module/store rules; the mode and its fields are explicit columns; the future transcode job reads
   profiles through a small interface `app/` passes in.
2. Same module, mode-specific numbers in one JSON column. Schema-free new modes, but the shape is guarded only by Go
   validation. Rejected: only three modes, the flexibility doesn't pay.
3. Profiles as YAML files on disk (like `zarf/templates/`). Hand-editable, but the UI would write into the config
   area, it doesn't fit layered config, and with Postgres the data is split in two places. Rejected.

## The profile (decided with the user)

| Field | Values | Notes |
|---|---|---|
| Name | text | e.g. "H.265 VAAPI 1080p" |
| Video codec | `h265` | only value for now |
| Encoder | `software` (libx265), `vaapi`, `nvenc` | |
| Container | `mkv`, `mp4` | |
| Quality mode | `bitrate_by_height`, `fixed_bitrate`, `quality_level` | form shows only this mode's fields |
| Small / medium / high bitrate | bits per second | required only in `bitrate_by_height` |
| Bitrate | bits per second | required only in `fixed_bitrate` |
| Quality level | CRF/QP number | required only in `quality_level` |
| Max height | pixels, optional | taller sources are downscaled; empty keeps the source size |
| H.265 profile | `auto` (default), `main`, `main10` | optional; forces 8-bit or 10-bit output, `auto` lets ffmpeg choose (from the VAAPI template's `h265profile`) |
| Copy subtitles | on / off | **must be off for `mp4`**: MP4 can't hold most subtitle formats, so saving `mp4` + copy subtitles is a `422` on `/copySubtitles`, and the form disables the toggle for MP4 (decided with the user) |

Behaviour the recipe will implement later (recorded here so the profile carries what it needs; not built now):

- **Bitrate by height** cut-offs are fixed in code, not settings: source height `< 720` → small, `720–1079` → medium,
  `≥ 1080` → high (as in the templates).
- **Skip-if-already-small** applies to both bitrate modes: a source whose bitrate is already below the target is
  copied, not re-encoded. `quality_level` always encodes.
- maxrate (1.25× target) and buffer size (8M) are derived in code, not profile fields.
- Quality level maps per encoder: `-crf` for software, `-qp` for VAAPI, `-cq` for NVENC.

**Starter profiles**, created on a fresh install, editable and deletable like any other:

- "H.265 VAAPI": h265, vaapi, mkv, bitrate by height 1 500 000 / 1 900 000 / 2 200 000, max height 1080, copy
  subtitles on, H.265 profile `auto`.
- "H.265 NVENC": h265, nvenc, mkv, bitrate by height 1 500 000 / 1 900 000 / 2 200 000, max height 1080, copy
  subtitles off (the NVENC template does not copy subtitles), H.265 profile `main` (the template forces it).

## How it is built (decided)

- **`internal/profiles`**: domain type `Profile`, `Service` with `List`, `Get`, `Create`, `Update`, `Delete`; its own
  private row type and table; validation returns a `*ValidationError` with per-field errors; `ErrNotFound`.
- **API** under `/api/v0/profiles`, added to the spec first, with handlers in `app/router/handlers/profiles.go`, a
  consumer-side `ProfilesService` interface, contract-test cases, and `libs/client` methods.
- **UI**: a **Profiles** entry in `SettingsSidebar` (route `settings-profiles`), a view listing the profiles on a
  settings card, and a create/edit dialog in the style of `JobScheduleDialog`. Delete asks for confirmation.
- **Wiring** in `app/cmd/server.go` (`runServer`): construct the module with the shared db.
- Docs updated in the same change: `features.md`, `api.md`, `database.md` (first module with its own store),
  `web-ui.md`, `architecture.md` layering diagram.

## Builder's calls (marked so the user can check them)

- **Seeding once, without a marker**: the module checks whether its table exists *before* `AutoMigrate`; only when it
  had to create the table does it insert the two starters. Deleting every profile does not bring them back; an
  existing database that predates profiles gets them on its first start with this version.
- **Wire shape is flat** (nullable numbers, not a `oneOf` per mode), so 422 pointers stay `/bitrateSmall` etc.
  **Update is `PUT`, full replace**, so a profile can never be left half-filled across modes. A number belonging to
  a mode other than the chosen one is rejected with a 422 on that field; the UI sends only the chosen mode's numbers
  (it may keep the others in the open form so switching back and forth doesn't lose typing). Columns for mode
  numbers are nullable.
- **Names are unique** (unique index, compared as stored); a clash is a `422` on `/name`, no new `409` in the spec.
  Name 1–64 characters, trimmed.
- **Bitrates are typed in kbps in the UI** and stored / sent as bits per second; the UI converts. Quality level is an
  integer 0–51. Max height, when set, is an integer 144–4320.
- Endpoints: `GET /profiles`, `POST /profiles` (`201` + `Location`), `GET|PUT|DELETE /profiles/{profileId}`
  (`DELETE` → `204`); unknown or malformed id → `404`. List ordered by name.

## Left to the builder

Component and file structure inside the UI, exact styling within the existing settings look, test layout, naming of
Go identifiers.
