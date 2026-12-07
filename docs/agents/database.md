# Database — driver-agnostic GORM, module-owned tables

[`github.com/go-bumbu/db/gormdb`](https://github.com/go-bumbu/db) opens a `*gorm.DB` for the driver named in
`DB.Type`; nothing above it knows which one it is. Each business module receives that handle, migrates its own tables
and is the only code that touches them. Today the tables are tempo's, owned by `internal/jobs`, `profiles`, owned by `internal/profiles`, and `pipelines` and `pipeline_previews`, owned by `internal/pipelines`.
See [architecture.md](architecture.md) for module boundaries, [testing.md](testing.md) for the database matrix.

| `DB.Type` | Settings | Notes |
|---|---|---|
| `sqlite` (default) | `DB.Sqlite.Path` | pure Go (`gormdb/sqlite`, glebarez), no CGO; directory created; one writer + read pool |
| `postgres` | `DB.Postgres.{Host,Port,User,Password,DbName,SslMode}` | `SslMode` defaults to `require`; pass the password as `VIDEOCONV_DB_POSTGRES_PASSWORD` |

## Config and connection

- The config loader (`normalizeDBCfg`) makes the SQLite path absolute, so a later chdir cannot move the database,
  and calls `gormdb.Cfg.Validate`, so a bad section fails at load, before anything starts.
- `app/cmd` maps its config section onto `gormdb.Cfg` (`dbCfg.gormCfg`): the file format stays the app's even if the
  library changes.
- `openDB` passes the drivers the app compiles in (`gormdb.Drivers{Sqlite: sqlite.Driver{}, Postgres:
  postgres.Driver{}}`); dropping one from the binary means dropping it here.
- SQLite runs in WAL mode with **one write connection and a pool of 10 read-only ones**, routed by GORM's
  `dbresolver`: writers queue in Go instead of failing with `SQLITE_BUSY`. Busy timeout 5 s, foreign keys on, on
  every connection. This brings rules of its own:
  - inside `db.Transaction` / `db.Connection` use only `tx`; a statement on `db` waits for the writer forever;
  - connection-dependent SQL (`last_insert_rowid()`, temp tables) needs a transaction; prefer `Create` or
    `RETURNING` for a new row's ID;
  - `WITH ...` queries go to the writer; force a statement with `db.Clauses(gormdb.Read)` / `gormdb.Write`;
  - never tune `db.DB()` (it is the writer) and always release through `gormdb.Close`.
- `gormdb.Open` turns on GORM's `TranslateError`: check `errors.Is(err, gorm.ErrDuplicatedKey)` /
  `gorm.ErrForeignKeyViolated`, the same on both databases.
- Keep the SQLite file in a directory of its own: WAL adds `-wal` and `-shm` files next to it.
- GORM logs through the app logger at `Warn`, slow threshold 200 ms, record-not-found ignored (a miss is normal).
- Log the DB location, never the Postgres DSN: it holds the password (`openDB`).
- The db is closed last, by a `defer` in `runServer`, after every server and worker stopped.

## Module persistence rules

Every module with a store of its own (today `internal/profiles` and `internal/pipelines`) follows these rules:

- **Only a module's own store reads or writes its tables.** No joins or queries across modules, no shared
  persistence models. Need another module's data? Ask its API through an interface `app/` passes in.
- **Row types are private** and pinned with `TableName()`, so renaming the Go type does not move data. Domain types
  carry no GORM tags; the store maps explicitly between them, so the schema can change without touching the public
  API.
- **GORM errors stop at the store**: `gorm.ErrRecordNotFound` becomes the module's `ErrNotFound`; everything else is
  wrapped with the operation (`"select row: %w"`). Handlers never see a GORM type.
- **Column sizes mirror the validation constants**; change both together, and test that a maximal value fits on
  every database.
- **Index the columns the store filters and orders by, in that order.**
- Use `Take`, not `First`, for lookups by key: `First` adds an `ORDER BY` primary key.
- **Times are UTC, truncated to microseconds** before storing (the finest precision every supported db keeps) and
  converted back to UTC on read (Postgres returns the session's zone). Lists order with a tie-breaker
  (`created_at DESC, id ASC`) for a stable order. `internal/jobs` truncates tempo's schedule times the same way
  (`toSchedule`).
- IDs are generated in the module (`crypto/rand`), not by the database.
- Inject the clock through `Cfg.Now`; never call `time.Now` directly in module logic.

## The profiles of `internal/profiles`

One table, `profiles` (row type `profileRow`, `store.go`): one column per setting, the numbers of the quality modes
nullable (only the chosen mode's are set; an update writes every column with `Select("*")`, so a mode switch clears
the others). `name` has a unique index; the service also checks it inside the write transaction, and a clash, either
way, is a `*ValidationError` on `name`. **Starter profiles are seeded only when `New` creates the table**
(`HasTable` before `AutoMigrate`): deleting them is permanent, and a database that predates profiles gets them on
its first start with them.

## The pipelines of `internal/pipelines`

One table, `pipelines` (row type `pipelineRow`, `store.go`): the graph is one JSON text column, written and read
through private structs (`docJSON`) with the wire-shaped tags, so the stored document is the API's. `name` has a
unique index, checked like the profiles' (`checkNameFree` + `insertErr`). Nothing is seeded. Validity is **computed on
every read** from the catalogue (`problems`), never stored: a graph with problems still saves, and a node type
removed from the catalogue shows up as a problem on its node, not as an error. Only the name, the description and the
document shape (version, node and edge ids, edge endpoints) are rejected on write. `SetDefaults` (`defaults.go`) is the one partial write: in one transaction (the row read
`FOR UPDATE` where the database supports it) it rewrites the property nodes' `default` setting in the graph column
and nothing else, so `updated_at` stays.

A second table, `pipeline_previews` (row type `previewRow`, `preview_store.go`), keeps the result of a preview (a dry
run, `Service.Preview`), keyed by the id of the job run that made it (`run_id`): `pipeline_id`, `status`
(`complete`, `failed` or `canceled`), `error` (at most `MaxPreviewErrorLen`, 1000, characters) and `result`, one JSON
text column written through private wire-shaped structs (`previewJSON`) holding the inputs found, the outputs
planned (each with its media and tracks), the failed items (each with `handled`, added 2026-12-07; a row written
before reads as `false`, correctly, as it had no handled failures), `inputsTotal`, `outputsTotal` and `truncated`: each
list keeps at most `MaxPreviewItems` (1000). A preview is stored whether it completes, fails or is canceled (on a
context without the run's cancel), in one transaction that locks the pipeline row, skips the write when the pipeline
is gone, replaces a row of the same run and keeps the last `MaxPreviewsPerPipeline` (5) of the pipeline
(`created_at DESC, run_id ASC`, indexed on `(pipeline_id, created_at)`). `Delete` removes the pipeline row, then its
previews, in one transaction, so a preview stored concurrently is removed too. A preview's `run_id` is never
checked against tempo's runs: the pipelines module does not know the jobs module. So a stored preview can outlive
its job run: the run (and its log) leaves tempo's history with the oldest runs while the preview row stays until five
newer previews of the pipeline or the pipeline's delete remove it.

## Library-owned tables: the jobs of `internal/jobs`

`internal/jobs` owns two tables it never writes itself: tempo's `dbqueue` keeps the runs in `tempo_tasks` and
`dbschedule` the schedules in `tempo_schedules`, each migrated by its own `New` (fixed names). The module reaches
them only through tempo's runner and scheduler. Only the hidden jobs use params: a `pipeline` run's hold
`{pipeline, properties}`, a schedule's (`tempo_schedules.params`) `{pipeline}`, which a fire hands to its run, and a
`pipeline-preview` run's `{pipeline, properties, nonce}` (the nonce lets the run find its own id,
[architecture.md](architecture.md)). Previews are runs like any other: they take slots of tempo's run history
(`Jobs.HistorySize`, 100 by default, every job together), so many previews push older real runs, and their logs,
out of it; accepted for now, a known limitation tracked in the project's task list (per-job history limits). Runs are mirrored, not queried: the queue lives
in memory and is recovered from `tempo_tasks` at startup, where a run that was running when the process died is
marked `failed`. Run logs are not in the database but in `Jobs.LogDir`, one JSON Lines file per run, deleted with the
run when the history is trimmed.

## Migrations — known debt

tempo's `New` runs `AutoMigrate` for its rows on every start, and a future module's `New` will do the same. It adds
tables, columns and indexes but never drops or renames; a rename or a type change needs a hand-written step in the
module's `migrate` until a versioned migration tool is chosen. Nothing in `TODO.md` picks one yet — ask before
introducing one.

## Tests

Module tests run on every database via [go-bumbu/testdbs](https://github.com/go-bumbu/testdbs): `TestMain` registers
`SqliteNoCgo` always and Postgres (in docker) only under `TESTDBS_ALL=1` (`make test-alldbs`); `forEachDB` gives
each subtest a fresh database (`internal/jobs/jobs_test.go`). `app/` tests use one SQLite file in `t.TempDir()`.
