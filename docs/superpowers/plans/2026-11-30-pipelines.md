# Pipelines Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pipelines as stored, visually edited node graphs, run by a generic sequential engine, with mock video nodes
and properties as nodes. There is no run endpoint and no job integration.

**Architecture:** `libs/flowgraph` is an agnostic, generic graph engine. It holds the node-type registry, the graph
rules (problems as JSON pointers) and the sequential runner (items one at a time, depth-first, fan-out copies, joins).
`internal/pipelines` stores each pipeline as one JSON document, registers the mock nodes and property nodes, computes
validity on every read, and runs a stored pipeline. `app/` exposes CRUD plus the node catalogue. The Vue UI gets a
Settings → Pipelines list and a full-width Vue Flow editor.

**Tech Stack:** Go 1.26 (generics), GORM via `go-bumbu/db/gormdb`, `go-bumbu/testdbs`, gorilla/mux,
`go-bumbu/http/problemjson`, kin-openapi contract tests, Vue 3 + PrimeVue + TanStack Query + `@vue-flow/core` + Vitest.

**Spec:** `docs/superpowers/specs/2026-11-30-pipelines-design.md`

## Global Constraints

- Layering: `libs/flowgraph` imports only the stdlib, and nothing from `internal/` or `app/`. It uses no video words
  (no "file", "video", "encode"). `internal/pipelines` imports `libs/flowgraph` and nothing from other modules.
- Persistence rules of `docs/agents/database.md`:
  - private row type `pipelineRow`, with `TableName()` = `"pipelines"`;
  - no GORM tags on domain types;
  - GORM errors stop at the store;
  - IDs from `uuid.NewString()`;
  - `Cfg.Now` injected;
  - times in UTC, truncated to microseconds.
- Name trimmed, 1–64 characters, unique (`422` on `/name`). Description up to 500 characters (*my call*). Graph
  document `version` must be `1`.
- **Saving always works when the request is well-formed.** Only these are a `422`:
  - name rules;
  - description length;
  - document shape: version ≠ 1, an empty or duplicate node id, an empty or duplicate edge id, or an edge naming a
    node id that isn't in the document.

  Everything else is a *problem*: a pipeline is still saved with problems, and `valid` is then false. Validity is
  computed on every read, never stored.
- Problem pointers, as the engine produces them (relative to the graph):
  - `""` for the whole graph;
  - `/nodes/{i}`, `/nodes/{i}/type`, `/nodes/{i}/settings/{name}`, `/nodes/{i}/inputs/{port}`;
  - `/edges/{j}`.

  `internal/pipelines` and the API prefix them with `/graph`, so the whole graph is `/graph`. `{i}` and `{j}` are
  array indexes in the saved document.
- Socket model: stream type `file` (the only one). Value types are fixed in the lib: `text`, `number`, `bool`, `path`.
  A node type has at most one stream input and at most one stream output. Value outputs exist only on property nodes.
- Node type IDs and settings:

  | Type id | Category | Inputs | Outputs | Settings (name: kind, default) |
  |---|---|---|---|---|
  | `property.text` / `property.number` / `property.bool` / `property.path` | Properties | — | value `value` of its type | `name`: text, required; `default`: of the type, optional |
  | `mock.load_folder` | Sources | `folder`: path value | `files`: file stream | `files`: textList, default `["movie.mkv"]` |
  | `mock.reencode` | Video | `in`: file | `out`: file | `quality`: select `high`/`low`, default `high`; `tag`: text, default `""` (empty → the quality is used as the tag) |
  | `mock.container` | Video | `in`: file | `out`: file | `container`: select `mp4`/`mkv`, default `mp4` |
  | `mock.save_folder` | Outputs | `in`: file; `folder`: path value | — | `pattern`: text, default `{name}{tags}.{ext}` |

  Labels: "Text property", "Number property", "Toggle property", "Folder property", "Load videos from folder",
  "Re-encode", "Container", "Save to folder".
- Output name: `{name}` = source base name without extension; `{tags}` = `"." + strings.Join(tags, ".")`, or `""` when
  there are no tags; `{ext}` = the current extension. The output path is `path.Join(folder, resolvedPattern)`. A second
  item resolving to an already-used path in the same run is an item error.
- Graph rules (each broken rule is one problem):
  - unknown node type (`/nodes/{i}/type`);
  - a setting failing its kind or options, or a required setting missing;
  - an edge naming an unknown port, or connecting an input to an input or an output to an output;
  - socket type mismatch (`/edges/{j}`);
  - a cycle (on the edge that closes it);
  - a value input with more than one wire (on the 2nd edge);
  - a value input with no wire and no inline value (`/nodes/{i}/inputs/{port}`);
  - a stream input with no wire;
  - a non-sink stream output with no wire;
  - a property node wired to nothing;
  - a source that reaches no sink;
  - no source or no sink in the graph (`""`);
  - a duplicate property name (on the 2nd node's `/settings/name`).
- Run order: sources in node order. Each item is pushed depth-first to completion before the next item starts.
  Branches go in edge order. A node error stops that item's path only, and the run continues.
- Wire JSON (camelCase, the same in spec, handlers, `libs/client` and `types.ts`):
  - pipeline: `id`, `name`, `description`, `graph`, `valid`, `problems` (`[{pointer, detail}]`), `createdAt`,
    `updatedAt`;
  - graph: `{version, nodes:[{id, type, position:{x,y}, settings:{}, inputs:{}}], edges:[{id, from:{node, port}, to:{node, port}}]}`;
  - list items: `id`, `name`, `description`, `nodeCount`, `valid`, `updatedAt`;
  - catalogue item: `id`, `label`, `category`, `role` (`source|transform|sink|property`), `inputs`/`outputs`
    `[{name, label, type, stream}]`, `settings` `[{name, label, kind, options?, default?, required}]`. Setting kinds:
    `text|number|bool|path|select|textList`.
- Endpoints:
  - `GET /pipelines`, ordered by name then id;
  - `POST /pipelines`: `201` + `Location`. The body is `{name, description?, graph?}`; a missing `graph` means an
    empty `{version:1, nodes:[], edges:[]}` (*my call*);
  - `GET|PUT|DELETE /pipelines/{pipelineId}`: `PUT` takes `{name, description?, graph}` and does a full replace;
    `DELETE` answers `204`;
  - `GET /pipeline-node-types`;
  - an unknown or malformed id is a `404`. No run endpoint.
- Commits: one-line messages, `git add` as its own step, only on `web-ui` or a branch stacked on it. No AI
  attribution.

## Review Focus

1. **Fan-out must not leak between sibling branches.** The low branch must give `movie.low.mp4`, never
   `movie.high.low.mp4`. Test: Task 2 `TestFanOutCopiesAreIndependent`.
2. **A pipeline referencing a node type that no longer exists** (once the mock nodes are removed) must read as
   invalid, not answer 500. Test: Task 4 `TestUnknownNodeTypeIsAProblemNotAnError`.
3. **Property values arrive as `float64` from JSON and as `int` from Go callers.** Both must satisfy a number property.
   Test: Task 2 `TestNumberPropertyAcceptsIntAndFloat`.
4. **Deleting a node in the editor must also drop its wires.** Otherwise the save is a `422` for a dangling edge. Test:
   Task 8 `fromFlow drops edges whose node is gone`.
5. **Editing a pipeline without renaming it** must not trip the uniqueness rule. Test: Task 4
   `TestUpdateKeepsOwnName`.

---

### Task 1: `libs/flowgraph` — model, registry, graph rules

**Files:**
- Create: `libs/flowgraph/doc.go` (package doc), `libs/flowgraph/model.go`, `libs/flowgraph/registry.go`,
  `libs/flowgraph/validate.go`
- Test: `libs/flowgraph/validate_test.go`, `libs/flowgraph/registry_test.go`

**Interfaces:**
- Produces:
  - `type ValueType string` with constants `Text = "text"`, `Number = "number"`, `Bool = "bool"`, `Path = "path"`.
  - `type Port struct { Name, Label, Type string; Stream bool }`. For a value port, `Type` is one of the
    `ValueType`s; for a stream port it is consumer-defined (e.g. `"file"`).
  - `type SettingKind string`: `KindText`, `KindNumber`, `KindBool`, `KindPath`, `KindSelect`, `KindTextList`.
  - `type Setting struct { Name, Label string; Kind SettingKind; Options []string; Default any; Required bool }`
  - `type Role string`: `RoleSource`, `RoleTransform`, `RoleSink`, `RoleProperty`.
  - `type NodeContext struct { NodeID string; Settings map[string]any; Values map[string]any }`. Settings have
    defaults applied; `Values` holds the resolved value inputs by port name.
  - `type NodeType[T any] struct { ID, Label, Category string; Role Role; Inputs, Outputs []Port; Settings []Setting; Emit func(ctx context.Context, nc NodeContext) ([]T, error); Process func(ctx context.Context, nc NodeContext, item T) (T, error); Consume func(ctx context.Context, nc NodeContext, item T) error }`.
    A source sets `Emit`, a transform sets `Process`, a sink sets `Consume`, and a property sets none of them.
  - `func PropertyNodeType[T any](id, label string, vt ValueType) NodeType[T]`. It returns a property type with the
    settings `name` (text, required) and `default` (of vt's kind), one value output `value` of type vt, and no inputs.
  - `type Registry[T any] struct` (unexported fields); `func NewRegistry[T any](types ...NodeType[T]) (*Registry[T], error)`
    rejects:
    - a duplicate id;
    - a role/func mismatch;
    - more than one stream input or stream output;
    - a value output on a non-property node;
    - a value port whose type isn't a `ValueType`.

    It also provides `func (r *Registry[T]) Types() []NodeType[T]` (registration order) and
    `func (r *Registry[T]) Type(id string) (NodeType[T], bool)`.
  - `type Node struct { ID, Type string; Settings, Inputs map[string]any }`,
    `type Endpoint struct { Node, Port string }`, `type Edge struct { ID string; From, To Endpoint }`,
    `type Graph struct { Nodes []Node; Edges []Edge }`.
  - `type Problem struct { Pointer, Msg string }`; `func (r *Registry[T]) Validate(g Graph) []Problem` (nil when
    valid). It assumes the IDs are unique and that edges reference existing nodes; the consumer checks that.

- [ ] **Step 1: Write failing tests.** Build a registry of test types over `T = []string`: `src` (source, stream out
  `x`), `step` (transform x → x), `sink` (sink, stream in `x`, value input `dir`: `path`), `prop.path`
  (`PropertyNodeType`), and `other` (transform y → y). Then:
  - `TestRegistryRejects`: one case per rejection rule above.
  - `TestValidateValidChain`: `src → step → sink` with the inline input `dir: "/out"` gives no problems.
  - `TestValidateProblems`: table-driven; each case asserts the exact `[]Problem` pointers. One case per graph rule in
    Global Constraints, using the pointers listed there. Includes: an `x` output wired to the `y` input of `other` →
    `/edges/0`; a cycle `step↔step2` → the closing edge; two `prop.path` named `dir` → `/nodes/{2nd}/settings/name`;
    an empty graph → two problems with pointer `""` (no source, no sink).
  - `TestValidateSettings`: `KindNumber` given `"x"` → problem; `KindSelect` outside its options → problem; a
    `KindTextList` given `[]any{"a", 1}` → problem; a missing required setting → problem; a missing optional setting
    → fine.
  - `TestValueInputWiredFromProperty`: `prop.path → sink.dir` with no inline value → no problem.
- [ ] **Step 2: Run** `go test ./libs/flowgraph/`. Expect FAIL (undefined).
- [ ] **Step 3: Implement.** Settings decode from JSON, so a number is valid as `float64` or any Go int type, and a
  text list is `[]any` of strings or `[]string`. Find cycles with DFS over the edges in edge order; the back edge is
  the one reported. "Reaches a sink" is a forward walk over stream edges. Keep each rule in its own helper so
  gocyclo/gocognit (15) stay green.
- [ ] **Step 4: Run** `go test ./libs/flowgraph/ -cover`. Expect PASS, ≥ 70%.
- [ ] **Step 5: Commit** with `git add libs/flowgraph`, then `git commit -m "feat(flowgraph): graph model, node registry and validation"`.

### Task 2: `libs/flowgraph` — sequential runner

**Files:**
- Create: `libs/flowgraph/run.go`
- Test: `libs/flowgraph/run_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces:
  - `type InvalidGraphError struct { Problems []Problem }` (an `Error()` method).
  - `var ErrMissingProperty = errors.New("missing property value")`, wrapped with the property name.
  - `type EventKind string`: `ItemStarted`, `NodeDone`, `ItemFailed`, `ItemFinished`.
  - `type Event struct { Kind EventKind; Source string; Item int; NodeID string; Err error }`.
    `Source` is the source node id, and `Item` is the item's index within that source.
  - `type Observer func(Event)` (nil allowed).
  - `type ItemError struct { Source string; Item int; NodeID string; Err error }`
  - `type Report struct { Items int; Errors []ItemError }`; `func (r Report) Failed() bool`.
  - `func (r *Registry[T]) Run(ctx context.Context, g Graph, props map[string]any, obs Observer) (Report, error)`.
    The steps, in order:
    1. Return `*InvalidGraphError` when `Validate` finds problems.
    2. Resolve property nodes: a value from `props[name]`, else the `default` setting, else `ErrMissingProperty`. A
       value of the wrong type is an error naming the property. For `number`, accept any Go int type or `float64`.
    3. Resolve every node's value inputs, from the wired property or the inline value.
    4. Run sources in node order. Each emitted item goes depth-first through outgoing stream edges, in edge order.
       With several outgoing edges, each branch receives the item value the node produced, and each branch's `Process`
       result is its own.
    5. A node error records an `ItemError` and emits `ItemFailed`, stops that branch, and lets the rest continue.
    6. Check `ctx` before every node call; cancellation returns `ctx.Err()` with the report so far.

    An `Emit` error is an `ItemError` with `Item: -1`, and the run moves on to the next source.

- [ ] **Step 1: Write failing tests**, with `T` a small struct `{Name string; Tags []string}` whose `Process` appends
  a tag. Write it with `slices.Clone` so the test would catch an implementation that shares the slice; the runner
  itself must not deep-copy, it only must not reuse one branch's result for another.
  - `TestRunUserExampleOrder`: `src` emits `a`, `b`. Wire `src → hi`, `src → lo`; `hi → mp4`, `hi → mkv`;
    `lo → mp4b`, `lo → mkvb`; all four go into one `sink`. The recorded sink sequence is exactly a.hi.mp4, a.hi.mkv,
    a.lo.mp4, a.lo.mkv, then the same four for b.
  - `TestFanOutCopiesAreIndependent`: the sink receives `[hi]` and `[lo]` for one item, never `[hi lo]`.
  - `TestNodeErrorStopsOnlyThatPath`: `hi` fails for item `a`. The report has one `ItemError{NodeID: "hi", Item: 0}`;
    `a.lo.*` and every `b` path still reach the sink, and `Failed()` is true.
  - `TestInvalidGraphIsRefused`: `errors.As(err, &*InvalidGraphError)`; no node runs.
  - `TestPropertyResolution`: a value from props wins over the default; the default is used when absent; neither →
    `errors.Is(err, ErrMissingProperty)`; `"x"` for a path property is accepted, `5` is an error.
  - `TestNumberPropertyAcceptsIntAndFloat`: `int(3)` and `float64(3)` both reach `NodeContext.Values` of the consuming
    node.
  - `TestCancelStopsBetweenNodes`: `Process` cancels the ctx. The next node isn't called, and
    `errors.Is(err, context.Canceled)`.
  - `TestObserverEvents`: for one item through one transform, the sequence is ItemStarted, NodeDone(src),
    NodeDone(step), NodeDone(sink), ItemFinished.
- [ ] **Step 2: Run** `go test ./libs/flowgraph/ -run TestRun\|TestFanOut\|TestNode\|TestInvalid\|TestProperty\|TestNumber\|TestCancel\|TestObserver`.
  Expect FAIL.
- [ ] **Step 3: Implement** `run.go`.
- [ ] **Step 4: Run** `go test ./libs/flowgraph/ -cover`. Expect PASS, ≥ 70%.
- [ ] **Step 5: Commit** with `git add libs/flowgraph`, then `git commit -m "feat(flowgraph): sequential runner with fan-out and per-item errors"`.

### Task 3: `internal/pipelines` — document, mock nodes, running a document

**Files:**
- Create: `internal/pipelines/pipeline.go` (domain types, errors), `internal/pipelines/nodes.go` (mock and property
  node types, the item type, the output recorder), `internal/pipelines/run.go` (document → `flowgraph.Graph`, run)
- Test: `internal/pipelines/run_test.go`

**Interfaces:**
- Consumes: Tasks 1–2.
- Produces:
  - `type Position struct { X, Y float64 }`; `type DocNode struct { ID, Type string; Position Position; Settings, Inputs map[string]any }`;
    `type PortRef struct { Node, Port string }`; `type DocEdge struct { ID string; From, To PortRef }`;
    `type Document struct { Version int; Nodes []DocNode; Edges []DocEdge }`; `const DocVersion = 1`.
  - `type Problem struct { Pointer, Msg string }` (pointers already carry the `/graph` prefix).
  - `type Input struct { Name, Description string; Graph Document }`
  - `type Pipeline struct { ID string; Input; Valid bool; Problems []Problem; CreatedAt, UpdatedAt time.Time }`
  - `type Summary struct { ID, Name, Description string; NodeCount int; Valid bool; UpdatedAt time.Time }`
  - `type FieldError struct { Field, Msg string }`. `Field` is a JSON pointer without the leading `/`, e.g. `"name"`
    or `"graph/edges/2"`.
  - `type ValidationError struct { Errors []FieldError }`; `var ErrNotFound = errors.New("pipeline not found")`.
  - `type NodeType = flowgraph.NodeType[video]`; `func Catalogue() []NodeType` returns the 4 property types, then the
    4 mock types, in the order of the table in Global Constraints.
  - `type RunResult struct { Outputs []string; Errors []ItemError }` and
    `type ItemError struct { Source string; Item int; NodeID, Msg string }`
  - `func RunDocument(ctx context.Context, doc Document, props map[string]any) (RunResult, error)`. It builds a fresh
    registry whose `mock.save_folder` records into a recorder for this run only, so parallel runs don't share state.
    `*flowgraph.InvalidGraphError` is returned as is.
  - `func problems(doc Document) []Problem` validates against the catalogue and prefixes `/graph`.
  - Private item `type video struct { Name string; Tags []string; Ext string }`. `mock.load_folder` splits each fake
    name into `Name` and `Ext` with `path.Ext`. `mock.reencode` appends the tag on a cloned slice. `mock.container`
    sets `Ext`.

- [ ] **Step 1: Write failing tests**:
  - `TestRunUserExample`: build the spec's graph:
    - a `property.path` named `in` wired to the load node's `folder`;
    - load with files `["movie.mkv", "show.mp4"]`;
    - re-encode `high` and `low` (no tags);
    - container `mp4` and `mkv` under each;
    - one save node, inline folder `/out`.

    Run with props `{"in": "/videos"}`. The outputs are exactly `/out/movie.high.mp4`, `/out/movie.high.mkv`,
    `/out/movie.low.mp4`, `/out/movie.low.mkv`, `/out/show.high.mp4`, `/out/show.high.mkv`, `/out/show.low.mp4`,
    `/out/show.low.mkv`, with no errors.
  - `TestCustomTagAndPattern`: tag `hq`, pattern `{name}-{tags}.{ext}` gives `/out/movie-.hq.mp4`. The pattern is
    literal: `{tags}` carries its own leading dot.
  - `TestNoTagsNoDot`: load → container mkv → save gives `/out/movie.mkv`.
  - `TestDuplicateOutputIsItemError`: two container `mp4` nodes straight after load, both into one save. The first
    output is recorded, and the second is an `ItemError` on the save node with a message containing the path.
  - `TestRunInvalidDocument`: a document with no sink returns `*flowgraph.InvalidGraphError`.
  - `TestProblemsArePrefixed`: an edge with a port mismatch gives a problem pointer `/graph/edges/0`; an empty
    document gives `/graph`.
  - `TestCatalogueOrderAndIDs`: the ids equal the table in Global Constraints, in order.
- [ ] **Step 2: Run** `go test ./internal/pipelines/`. Expect FAIL.
- [ ] **Step 3: Implement** `pipeline.go`, `nodes.go`, `run.go`.
- [ ] **Step 4: Run** `go test ./internal/pipelines/`. Expect PASS.
- [ ] **Step 5: Commit** with `git add internal/pipelines`, then `git commit -m "feat(pipelines): mock node catalogue and running a pipeline document"`.

### Task 4: `internal/pipelines` — store and service

**Files:**
- Create: `internal/pipelines/pipelines.go` (Cfg, Service, New, CRUD, Run), `internal/pipelines/store.go` (row,
  private JSON shape of the document), `internal/pipelines/validate.go` (name, description, shape)
- Test: `internal/pipelines/pipelines_test.go`, `internal/pipelines/validate_test.go`
- Modify: `docs/agents/database.md` (a short section on the `pipelines` table: the graph as a JSON text column, a
  unique name, validity computed on read)

**Interfaces:**
- Consumes: Task 3.
- Produces:
  - `type Cfg struct { Now func() time.Time }`. `func New(db *gorm.DB, cfg Cfg) (*Service, error)` returns an error on
    a nil db and runs `AutoMigrate`. No seeding.
  - `List(ctx) ([]Summary, error)` (name ASC, id ASC; never nil), `Get(ctx, id) (Pipeline, error)`,
    `Create(ctx, in Input) (Pipeline, error)`, `Update(ctx, id string, in Input) (Pipeline, error)`,
    `Delete(ctx, id) error`, `Catalogue() []NodeType` (returns the package-level `Catalogue()`),
    `Run(ctx, id string, props map[string]any) (RunResult, error)`.
  - `Get`, `Create` and `Update` fill `Valid` and `Problems` from `problems(doc)`.
  - `func normalize(in Input) (Input, error)` trims the name, turns a zero `Graph.Version` with no nodes and no edges
    into an empty v1 document, and returns a `*ValidationError` listing every broken rule. Shape fields:
    `graph/version`, `graph/nodes/{i}/id`, `graph/edges/{j}/id`, `graph/edges/{j}/from/node`,
    `graph/edges/{j}/to/node`.
  - Row: `pipelineRow { ID size:36 pk; Name size:64 uniqueIndex:idx_pipelines_name; Description size:500; Graph text not null; CreatedAt, UpdatedAt }`.
    The document is marshalled through private structs with the wire-shaped json tags (`docJSON`, `nodeJSON`,
    `edgeJSON`). A nil `Settings`/`Inputs` round-trips as an empty map.
  - The duplicate-name handling copies profiles' `checkNameFree` + `insertErr` (field `name`, "a pipeline with this
    name already exists").

- [ ] **Step 1: Write failing tests** (`TestMain` + `forEachDB` + `clock`, copied from `internal/profiles/profiles_test.go`):
  - `validate_test.go` `TestNormalize`, table-driven: name `""`/65 chars → `name`; description 501 chars →
    `description`; version 2 → `graph/version`; a duplicate node id → `graph/nodes/1/id`; an edge to `"ghost"` →
    `graph/edges/0/to/node`; a zero document → valid empty v1.
  - `TestCreateEmptyIsSavedInvalid`: create `{Name: "Draft"}`. It is saved, `Valid == false`, `Problems` contains
    pointer `/graph`, and `List` shows it with `NodeCount 0`, `Valid false`.
  - `TestCreateGetRoundTrip`: save the user-example document from Task 3. `Get` returns an equal document (positions,
    settings with `[]any` text lists, inline inputs), `Valid == true`, and `CreatedAt == t0` in UTC.
  - `TestUnknownNodeTypeIsAProblemNotAnError`: write a row whose graph has a node of type `mock.gone` straight into the
    table. `Get` returns no error, `Valid == false`, and a problem `/graph/nodes/0/type`.
  - `TestUpdateKeepsOwnName`, `TestUpdateRenameClash`, `TestNameTrimmedAndUnique`, `TestNotFound` (Get, Update,
    Delete, Run on `"nope"`), `TestDelete`, `TestNameAndDescriptionMaxFit` (64- and 500-character values round-trip
    on every db): same as in profiles.
  - `TestRunByID`: run the stored user example with `{"in": "/videos"}`. 8 outputs. Run on the stored draft →
    `*flowgraph.InvalidGraphError`.
- [ ] **Step 2: Run** `go test ./internal/pipelines/`. Expect FAIL.
- [ ] **Step 3: Implement** `pipelines.go`, `store.go`, `validate.go`.
- [ ] **Step 4: Run** `go test ./internal/pipelines/ -cover` (≥ 70%) and `make test-alldbs`. Expect PASS on SQLite
  and Postgres.
- [ ] **Step 5: Update** `docs/agents/database.md`.
- [ ] **Step 6: Commit** with `git add internal/pipelines docs/agents/database.md`, then `git commit -m "feat(pipelines): store and CRUD service with computed validity"`.

### Task 5: API — spec, handlers, routing, wiring

**Files:**
- Modify: `docs/openapi/api-v0.yaml`:
  - tag `pipelines`;
  - paths `/pipelines`, `/pipelines/{pipelineId}`, `/pipeline-node-types`;
  - parameter `PipelineId`;
  - schemas `PipelineCreate`, `PipelineUpdate`, `Pipeline`, `PipelineSummary`, `PipelineList`, `Graph`, `GraphNode`,
    `GraphEdge`, `PortRef`, `GraphProblem`, `NodeType`, `NodePort`, `NodeSetting`, `NodeTypeList`.
- Create: `app/router/handlers/pipelines.go`
- Modify: `app/router/router.go` (`Cfg.Pipelines handlers.PipelinesService`, required, error
  `"router: Pipelines is required"`), `app/router/api_v0.go` (mount 6 routes), `app/cmd/server.go`
  (`modules.pipelines` and `pipelines.New(db, pipelines.Cfg{})` in `newModules`, passed into `router.Cfg`)
- Test: `app/router/openapi_test.go` (`testDeps.pipelines`, contract cases); every `router.New(Cfg{...})` in
  `app/router/*_test.go` and `app/cmd/*_test.go` gets `Pipelines`.
- Modify docs: `docs/agents/api.md` (endpoint rows; an error-mapping row for `pipelines.ErrNotFound` /
  `*pipelines.ValidationError`), `docs/agents/features.md` (rows for pipelines (experimental), the engine, the mock
  nodes, "running a pipeline: not exposed yet, jobs will"), `docs/agents/architecture.md` (layering diagram:
  `internal/pipelines` and `libs/flowgraph`; a design-decision line for "pipelines: graph as JSON document, validity
  computed on read, generic engine in libs").

**Interfaces:**
- Consumes: Task 4.
- Produces:
  - `type PipelinesService interface { List(ctx) ([]pipelines.Summary, error); Get(ctx, id) (pipelines.Pipeline, error); Create(ctx, pipelines.Input) (pipelines.Pipeline, error); Update(ctx, id, pipelines.Input) (pipelines.Pipeline, error); Delete(ctx, id) error; Catalogue() []pipelines.NodeType }`
  - `PipelinesHandler { Pipelines PipelinesService; Problems *problemjson.Writer; Logger *slog.Logger }` with `List`,
    `Create`, `Get`, `Update`, `Delete`, `NodeTypes`. `writeError` maps `ErrNotFound` → 404
    `"pipeline <id> not found"`, `*ValidationError` → `WriteValidation` with pointer `"/"+Field`, and anything else →
    500.
  - The spec schemas describe `settings`, `inputs` and setting `default` as free-form (`{}` /
    `additionalProperties: true`). `PipelineCreate` and `PipelineUpdate` have `additionalProperties: false`, and
    `PipelineUpdate` requires `name` and `graph`. `Pipeline` requires every field in Global Constraints.

- [ ] **Step 1: Edit the spec**, then run `make spec-lint`. Expect PASS.
- [ ] **Step 2: Run** `go test ./app/router/ -run TestOpenAPICoversAllRoutes`. Expect FAIL.
- [ ] **Step 3: Write contract cases**:
  - `GET /pipelines` 200;
  - `POST` `{name:"Draft"}` 201 with `Location: /api/v0/pipelines/<id>` and `valid:false`;
  - `POST` `{name:""}` 422;
  - `POST` with an unknown field 400;
  - `GET /pipelines/{id}` 200 and 404;
  - `PUT` with the user-example graph 200 with `valid:true`;
  - `PUT` with an edge to a ghost node 422 (pointer `/graph/edges/0/to/node`);
  - `PUT` 404;
  - `DELETE` 204 and 404;
  - `GET /pipeline-node-types` 200 with 8 items;
  - a `failingPipelines` fake answering 500.
- [ ] **Step 4: Implement** the handler, the routes, `router.Cfg.Pipelines`, and the `server.go` wiring.
- [ ] **Step 5: Run** `go test ./app/...`. Expect PASS.
- [ ] **Step 6: Update** `api.md`, `features.md`, `architecture.md`.
- [ ] **Step 7: Commit** with `git add docs app`, then `git commit -m "feat(api): pipelines CRUD and node catalogue endpoints"`.

### Task 6: `libs/client` pipelines

**Files:**
- Create: `libs/client/pipelines.go`, `libs/client/pipelines_test.go`
- Modify: `app/router/client_test.go` (`testPipelinesClient`), `docs/agents/api.md` (the client section)

**Interfaces:**
- Produces wire structs:
  - `Pipeline`, `PipelineSummary`, `PipelineInput{Name, Description string; Graph *Graph}`;
  - `Graph{Version int; Nodes []GraphNode; Edges []GraphEdge}`, `GraphNode`, `GraphEdge`, `PortRef`, `Position`,
    `GraphProblem`;
  - `NodeType`, `NodePort`, `NodeSetting`.

  Methods: `Pipelines(ctx)`, `Pipeline(ctx, id)`, `CreatePipeline(ctx, PipelineInput)`,
  `UpdatePipeline(ctx, id, PipelineInput)`, `DeletePipeline(ctx, id)`, `PipelineNodeTypes(ctx) ([]NodeType, error)`.
  Ids are path-escaped.

- [ ] **Step 1: Write failing tests** following `profiles_test.go`: every method hits the right method and path,
  422 → `ErrValidation`, 404 → `ErrNotFound`, and an id containing `/` is escaped. In `testPipelinesClient`, against
  the real router: create a draft, check it's invalid, put a valid graph, check it's valid, delete it, then get it →
  `ErrNotFound`; node types: 8.
- [ ] **Step 2: Run** `go test ./libs/client/ ./app/router/ -run 'Pipeline|TestClientAgainstRouter'`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the same tests. Expect PASS, and `libs/client` stays ≥ 70%.
- [ ] **Step 5: Commit** with `git add libs/client app/router/client_test.go docs/agents/api.md`, then `git commit -m "feat(client): pipelines methods"`.

### Task 7: Web UI — API layer and Settings → Pipelines list

**Files:**
- Modify: `webui/src/lib/api/types.ts` (the wire types of Task 6, TS-named alike), `webui/src/lib/api/api.ts`
  (`listPipelines`, `getPipeline`, `createPipeline`, `updatePipeline`, `deletePipeline`, `listNodeTypes`),
  `webui/src/composables/useApi.ts` (keys `['pipelines']`, `['pipelines', id]`, `['pipeline-node-types']`;
  `usePipelines`, `usePipeline(id)`, `useNodeTypes` (`staleTime: Infinity`), `useCreatePipeline`,
  `useUpdatePipeline`, `useDeletePipeline`; a mutation invalidates `['pipelines']`, which covers the single-pipeline
  key)
- Create: `webui/src/views/settings/PipelinesView.vue`
- Modify: `webui/src/router/index.ts` (child `pipelines`, name `settings-pipelines`),
  `webui/src/components/settings/SettingsSidebar.vue` (entry `Pipelines`, icon `pi pi-sitemap`, after Profiles),
  `webui/src/__tests__/helpers.ts` (route `settings-pipelines`, plus a stub route `pipeline-editor` at `/pipelines/:id`)
- Test: `webui/src/__tests__/pipelines.spec.ts`, `webui/src/__tests__/Settings.spec.ts`

**Interfaces:**
- Page:
  - a settings card listing each pipeline: name, description, `n nodes`, and an `Invalid` PrimeVue `Tag`
    (severity `warn`) when `!valid`;
  - clicking a row routes to `{ name: 'pipeline-editor', params: { id } }`;
  - Delete asks through `ConfirmDialog`;
  - **New pipeline** opens a small dialog with a name field. It calls `createPipeline({ name })` via `mutateAsync`,
    then routes to the editor. A `422` shows `fieldErrors(err).name` under the field.

- [ ] **Step 1: Write failing tests**:
  - the list shows both names, `3 nodes`, and an `Invalid` tag only on the invalid one;
  - New pipeline with a rejected `422` `/name` shows the message;
  - a successful create routes to `pipeline-editor`;
  - Settings sidebar order is `['Appearance', 'Profiles', 'Pipelines', 'Jobs', 'About']`.
- [ ] **Step 2: Run** `cd webui && npx vitest run`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `make ui-test`. Expect PASS.
- [ ] **Step 5: Commit** with `git add webui`, then `git commit -m "feat(webui): settings page listing pipelines"`.

### Task 8: Web UI — the pipeline editor

**Files:**
- Modify: `webui/package.json` (add `@vue-flow/core`; `@vue-flow/controls` and `@vue-flow/minimap` are optional),
  `webui/src/router/index.ts` (top-level route `/pipelines/:id`, name `pipeline-editor`, `meta: { fullWidth: true }`),
  `webui/src/App.vue` (when `route.meta.fullWidth`, drop the centred `content-inner` max width and the main padding,
  so the editor fills the viewport under the top bar)
- Create: `webui/src/lib/pipelines.ts` (pure graph ⇄ flow mapping), `webui/src/views/PipelineEditorView.vue`,
  `webui/src/components/pipelines/NodePalette.vue`, `webui/src/components/pipelines/PipelineNode.vue` (custom Vue
  Flow node: one handle per port, coloured by type; an inline field per unwired value input),
  `webui/src/components/pipelines/NodeSettingsPanel.vue` (a form generated from the node type's `settings` by
  `kind`: text → InputText, number → InputNumber, bool → ToggleSwitch, path → InputText, select → Select,
  textList → one value per line in a Textarea), `webui/src/components/pipelines/ProblemsPanel.vue`
- Test: `webui/src/__tests__/pipelineGraph.spec.ts`, `webui/src/__tests__/pipelineEditor.spec.ts`
- Modify docs: `docs/agents/web-ui.md` (layout rows for the editor and the list; the query keys; the
  `meta.fullWidth` rule), `docs/agents/features.md` (the editor row)

**Interfaces:**
- `lib/pipelines.ts`:
  - `type FlowNode = { id: string; type: 'pipeline'; position: {x: number; y: number}; data: { nodeType: string; settings: Record<string, unknown>; inputs: Record<string, unknown> } }`
  - `type FlowEdge = { id: string; source: string; sourceHandle: string; target: string; targetHandle: string }`
  - `toFlow(g: Graph): { nodes: FlowNode[]; edges: FlowEdge[] }`. Handles are the port names.
  - `fromFlow(nodes: FlowNode[], edges: FlowEdge[]): Graph` (`version: 1`). It drops edges whose endpoint node isn't
    in `nodes`, and drops `inputs` entries for ports that have a wire.
  - `newNode(t: NodeType, position): FlowNode` uses `crypto.randomUUID()` and the setting defaults. A
    `property.*` node gets the name `<label words>` + a counter that keeps it unique (`folder`, `folder2`, …).
  - `canConnect(types: NodeType[], nodes: FlowNode[], edges: FlowEdge[], c: {source, sourceHandle, target, targetHandle}): boolean`.
    It requires an output to an input of the same `type` and `stream`, rejects a second wire into a value input, and
    rejects a self-loop.
  - `problemsByElement(problems: GraphProblem[], g: Graph): { nodes: Record<string, string[]>; edges: Record<string, string[]>; graph: string[] }`.
    It maps `/graph/nodes/{i}…` → `g.nodes[i].id` and `/graph/edges/{j}` → `g.edges[j].id`. Anything else goes under
    `graph`.
- Editor view:
  - **Header:** name and description inputs, **Save** (`updatePipeline` with `fromFlow(...)`), and an "unsaved
    changes" marker.
  - **Left:** `NodePalette` with the catalogue grouped by `category`. Drag a type onto the canvas, or click to add it
    at the viewport centre.
  - **Centre:** VueFlow with `:is-valid-connection` bound to `canConnect`, and Delete-key removal of a node together
    with its edges.
  - **Right:** `NodeSettingsPanel` for the selected node.
  - **Bottom:** `ProblemsPanel` lists the problems; nodes and edges with problems get a red outline.
  - The problems are those of the last saved `Pipeline` (the server is the authority). Edits after the save don't
    re-validate on the client.
  - A `422` from Save shows `fieldErrors`/`apiErrorMessage` in a toast, with name errors under the name field.
  - `onBeforeRouteLeave` and `beforeunload` ask before leaving with unsaved changes.

- [ ] **Step 1: Write failing tests** in `pipelineGraph.spec.ts`:
  - `toFlow then fromFlow round-trips the user example`: deep-equal, apart from inline inputs on wired ports.
  - `fromFlow drops edges whose node is gone`.
  - `fromFlow drops inline values on wired ports`.
  - `canConnect`:
    - file → file is accepted;
    - path → file is rejected;
    - input → input is rejected;
    - a second wire into `folder` is rejected;
    - a second wire into a stream input is accepted (join);
    - a self-loop is rejected.
  - `newNode fills defaults and unique property names`.
  - `problemsByElement maps pointers to ids`.

  In `pipelineEditor.spec.ts`, with `@vue-flow/core` stubbed (`VueFlow` renders its slot):
  - the palette shows the 8 labels grouped under their categories;
  - Save calls `updatePipeline` with the graph from `fromFlow`;
  - a pipeline with problems lists them in the problems panel.
- [ ] **Step 2: Run** `cd webui && npx vitest run`. Expect FAIL.
- [ ] **Step 3: Install** `npm install @vue-flow/core` (MIT), then implement.
- [ ] **Step 4: Run** `make ui-test`. Expect PASS.
- [ ] **Step 5: Update** `web-ui.md` and `features.md`.
- [ ] **Step 6: Commit** with `git add webui docs/agents`, then `git commit -m "feat(webui): visual pipeline editor"`.

### Task 9: Full verification

- [ ] **Step 1: Run** `make verify`. Every check must pass, including coverage ≥ 70% for `libs/flowgraph` and
  `internal/pipelines`, plus lint, spec-lint and ui-test.
- [ ] **Step 2: Run** `make test-alldbs`. Expect PASS on Postgres (a new store).
- [ ] **Step 3: Run the app** with `make run-ui` and check, in Settings → Pipelines:
  - New pipeline "Example" opens the editor, empty and marked invalid;
  - build the user's example: a Folder property `in` → Load, two Re-encodes (high, low), four Containers, one Save
    with folder `/out`;
  - a file → folder wire is refused;
  - Save, and the problems clear;
  - delete a Container, then Save: the problems name the Re-encode's unwired output;
  - reload the page, and the graph and positions are kept.
- [ ] **Step 4: Check** that `TODO.md` doesn't need a new entry. Running a pipeline from a job is a known next step:
  add `- [ ] Run pipelines from jobs` under a new `# Pipelines` heading with `todo add` if the CLI is available.
