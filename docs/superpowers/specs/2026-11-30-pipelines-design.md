# Pipelines — design

Date: 2026-11-30. Status: draft for approval.

## Intent

videoconv gets **pipelines** as first-class objects: named, stored, edited in a visual node editor, "ComfyUI meets
Node-RED". A pipeline is a graph of nodes dragged onto a canvas and wired output → input. It describes how a set of
video files becomes a set of output files, and it exposes **properties** (e.g. the input folder) that are filled in
when it is run.

Later, **jobs in the UI will invoke pipelines** with property values. That is not part of this change. This change
builds the editor, the storage, and a real execution engine, with **mock nodes** that do no media work.

The user's example, which the engine must run exactly:

    [Load videos from folder] ─file─┬─► [Re-encode: high] ─┬─► [Container: mp4] ─┐
                                    │                      └─► [Container: mkv] ─┤
                                    └─► [Re-encode: low]  ─┬─► [Container: mp4] ─┼─► [Save to folder]
                                                           └─► [Container: mkv] ─┘

For every video in the input folder this produces 4 outputs with distinct names. **Files are loaded one at a time and
converted one at a time**: video A goes through all four paths, then video B starts.

## Goals

- CRUD of pipelines through the REST API (`/api/v0/pipelines`) and the UI.
- A visual editor: palette of node types, drag onto a canvas, wire typed sockets, edit node settings, save.
- **Properties are nodes on the canvas** (decided by the user): a property node has a name, a type, an optional
  default, and one output socket that is wired into a node's input. A property without a default is required when
  the pipeline is run.
- A generic engine that validates a graph and runs it: items (files) flow one at a time through the graph, fan out at
  branches, merge at joins.
- Mock nodes for the example above, so the engine's behaviour is testable end to end without ffmpeg.
- The server publishes the catalogue of node types; the editor builds its palette and forms from it.

## Non-goals

- **Running a pipeline from the UI or the API.** No "Run" button, no run endpoint. Jobs will call the engine later;
  today only Go tests run it.
- Real media work: no ffmpeg, no ffprobe, no reading or writing video files. `internal/ffmpegtranscode`, `ffprobe`,
  `tmpl` stay untouched.
- Linking pipelines to conversion profiles. Profiles stay as they are; how a real re-encode node relates to them is
  decided with the real node.
- Parallel execution, conditional/branching-by-value nodes, loops, sub-pipelines, user-defined node types, import /
  export of pipelines.

## Anti-goals

- A broken pipeline that can be run. (Saving a broken one as a draft is fine and decided; it must show as invalid
  and the engine must refuse it.)
- A UI that hardcodes the node types: adding a real node later must not require UI changes beyond, at most, a new
  setting kind.
- An engine entangled with video concepts.

## Constraints (from the repo)

- Layering `app/` → `internal/` → `libs/`; modules never import each other; libs never import `internal/` or `app/`
  ([architecture.md](../../agents/architecture.md)).
- Contract-first API: `docs/openapi/api-v0.yaml` first; contract tests and spectral must pass
  ([api.md](../../agents/api.md)).
- Module persistence rules: private row type with `TableName()`, no GORM tags on domain types, GORM errors stop at the
  store, IDs from `crypto/rand`, injected clock, UTC microsecond times, tests on every DB
  ([database.md](../../agents/database.md)).
- UI: TanStack Query, no store; errors only through `apiError.ts`; `422` via JSON pointers
  ([web-ui.md](../../agents/web-ui.md)).
- Gates in [testing.md](../../agents/testing.md).

## Approaches considered

All three share: graph stored as one JSON document per pipeline, a server-side node catalogue, server-side
validation, Vue Flow in the editor. They differ in where the engine lives.

1. **Generic engine in `libs/flowgraph`, video node types and storage in `internal/pipelines`.** — **Chosen by the
   user.** The engine knows graphs, typed sockets, validation and sequential item execution, and nothing about video;
   node types are registered by the consumer. Fits the repo's rule that a whole capability goes to `libs/` from the
   start, and the engine is testable on its own.
2. Everything in `internal/pipelines`. Less boundary to design now, but the engine tangles with video concepts and a
   later extraction is costly. Rejected.
3. Compile the graph on save into a flat list of steps and run the list. Simpler executor, but gives up the graph at
   runtime and blocks conditional nodes later. Rejected.

Also rejected: nodes and wires in normalized tables (the editor always saves the whole graph; tables only add join
work); Rete.js (heavier, own plugin system) and LiteGraph (canvas-drawn, doesn't fit PrimeVue) for the editor.

## How it works (decided with the user)

### Two kinds of sockets

- **Stream sockets** carry items one at a time. Today there is one stream type, `file`. A source node (Load videos
  from folder) emits a sequence of items; a sink node (Save to folder) consumes them.
- **Value sockets** carry a single value for the whole run: `text`, `number`, `bool`, `path`. Property nodes output
  values; node inputs such as "folder" accept them. Value inputs are resolved once, before the first item.

### Running

- The engine takes a graph, the property values, a context (cancellation) and an observer for events.
- Sources produce items; **each item is pushed through the graph to completion before the next item starts**.
- A stream output wired to several inputs **copies** the item down each wire (fan-out). A stream input with several
  incoming wires **receives each arriving item** (join); there is no waiting or zipping.
- Everything is sequential: one node executes at a time.

### Properties

- Property node types: **Text**, **Number**, **Toggle** (bool), **Folder** (path). Each has the settings name
  (the property key), optional default, and one value output of its type.
- Property names are unique within a pipeline.
- A run gets a map of name → value; a missing value falls back to the default; a property with neither is an error
  before anything runs.

### Value inputs show an inline field

A node's value input (e.g. Load's "folder") shows an inline field on the node when nothing is wired to it, and hides
it once a property is wired in (ComfyUI's widget-or-socket, without a separate convert toggle).

### Mock node catalogue

| Node | Inputs | Outputs | Settings | Mock behaviour |
|---|---|---|---|---|
| Text / Number / Toggle / Folder property | — | value of its type | name, default | supplies the run's value |
| Load videos from folder | folder (`path` value) | `file` stream | fake file names (list of text) | emits one item per fake name, in list order; does not touch the disk |
| Re-encode | `file` | `file` | quality (high / low), name tag | adds its tag to the item's name tags and records "re-encoded (quality)" in the item's history |
| Container | `file` | `file` | container (mp4 / mkv) | sets the item's extension and records it |
| Save to folder | `file`, folder (`path` value) | — | name pattern | resolves the output path and records it in the run report; writes nothing |

The editor labels a node by its type plus its key setting ("Re-encode · high", "Container · mp4").

### Output names

An item carries the source file's base name, a list of name tags added along its path, and an extension. Save to
folder's name pattern defaults to `{name}{tags}.{ext}`, tags joined with `.` and prefixed with `.` when present:
`movie.mkv` through *Re-encode (tag `high`) → Container mp4* becomes `movie.high.mp4`. Two items resolving to the
same output path in one run is an error for the second one.

### Saving drafts vs. validity (decided by the user: drafts)

**Saving always works**, so a half-built pipeline survives closing the tab. Only a malformed request is a `422`: bad
name (empty, too long, duplicate), or a graph document that isn't the expected shape (wrong JSON types, duplicate node
or edge ids, an edge naming a node id that isn't in the document, unknown format `version`).

**Validity is computed, not stored**: every read of a pipeline runs the graph rules below and returns `valid` plus the
list of `problems`. Computing on read keeps it true when the catalogue changes (a removed mock node type simply makes
old pipelines invalid). The list shows invalid pipelines with a badge; **the engine refuses to run an invalid graph**,
so a broken pipeline can be saved but never run. The `PUT`/`POST` response carries the same `valid`/`problems`, so the
editor shows them right after saving.

### Graph rules (what makes a pipeline valid)

- every node's type exists in the catalogue; settings match the type's setting schema;
- every wire connects an output to an input of the same socket type;
- no cycles;
- a value input has at most one wire; if unwired, its inline value must be set;
- a stream input has at least one wire (a node with an unwired stream input could never run);
- at least one source and one sink;
- **no dead ends**: every stream output of a non-sink node is wired, every source reaches a sink, and every property
  node is wired to something (so an item's path always ends at a sink, and an unused required property can't block a
  run);
- property names unique.

Problems point at the offending element via JSON pointers into the graph (`/graph/nodes/3/settings/name`,
`/graph/edges/5`), so the editor can highlight the node or wire.

### Storage and API

- `internal/pipelines` owns table `pipelines`: id, name (unique, 1–64, trimmed, like profiles), description, the
  graph as one JSON document carrying a format `version` (starts at 1), created/updated times.
- The graph document holds nodes (id, type, position x/y for the editor, settings, inline input values) and edges
  (id, from node + socket, to node + socket). Positions are stored but ignored by the engine.
- Endpoints: `GET /pipelines`, `POST /pipelines` (`201` + `Location`), `GET|PUT|DELETE /pipelines/{pipelineId}`
  (`PUT` full replace, `DELETE` → `204`), and `GET /pipeline-node-types` (the catalogue: per type its id, label,
  category, inputs, outputs with socket types, and setting schema). Handlers in
  `app/router/handlers/pipelines.go` with a consumer-side interface; `libs/client` methods.
- No run endpoint.

### UI

- **Settings → Pipelines**: a card listing pipelines (name, description, node count, an "invalid" badge),
  **New pipeline** asks for a name, creates the (empty, invalid) pipeline and opens the editor; delete with
  confirmation; a row opens the editor.
- **Editor** on its own full-width route (`/pipelines/:id`), outside the settings
  column, because a canvas needs the room: palette on the left grouped by category, Vue Flow canvas in the middle,
  settings panel on the right for the selected node, name/description and **Save** in a header. Wires can only be
  drawn between compatible socket types; sockets are coloured by type. After a save (and on load) the problems
  highlight the nodes and wires they point at and are listed in a panel; a `422` (bad name, malformed document) shows
  under the field or as an error toast. Leaving with unsaved changes asks first.
- New dependency: `@vue-flow/core` (plus its minimap/controls add-ons if wanted).

### Engine library (`libs/flowgraph`)

Agnostic: no video words. It provides the graph model, a registry of node types supplied by the consumer (sockets,
setting schema, an execute function), validation returning structured errors, and the sequential runner with
cancellation and an observer (item started/finished, node executed, errors) that jobs will turn into progress and
logs later. `internal/pipelines` registers the mock nodes and maps between its stored document and the library's
graph.

### Wiring and docs

- `runServer` constructs `internal/pipelines` with the shared db and passes it to the router.
- Docs updated in the same change: `architecture.md` (layering diagram, new lib), `features.md`, `api.md`,
  `database.md`, `web-ui.md`.

## Builder's calls (marked so the user can check them)

- **Error in a node for one item**: that item's path stops there, the run continues with the item's other branches
  and with the next items, and the run ends as failed with per-item errors in the report. *(my call)*
- **Order inside one item**: depth-first, branches in the order their wires were saved, so runs are deterministic.
  Several source nodes run one after another, in node order. *(my call)*
- **Container is one node type with an mp4/mkv setting**, not two node types. *(my call)*
- **Fake file names live on the Load node as a setting** so a test or a hand-built pipeline controls the items.
  When the real node arrives that setting goes away. *(my call)*
- Graph format `version` is stored so the document can be migrated in code later. *(my call)*
- No starter pipelines are seeded. *(my call)*
- **No dead ends** in a valid graph (see Validation) rather than silently dropping items that never reach a sink.
  *(my call)*
- **Mock nodes ship in the build**, and `features.md` marks pipelines as experimental. There is no compatibility
  promise for pipelines built from mock nodes: when real nodes replace them, those pipelines turn invalid (unknown
  node type) and can be fixed or deleted. Mock node type ids carry a `mock.` prefix so they're easy to find and remove. *(my call)*

## Left to the builder

Go identifiers and package layout inside `libs/flowgraph` and `internal/pipelines`, the exact JSON field names of the
graph document and catalogue, the UI component split, styling within the app's look, socket colours, test layout.
