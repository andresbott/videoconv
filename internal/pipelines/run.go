package pipelines

import (
	"context"
	"maps"
	"slices"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// ItemError is a node failure for one item of a run. Handled is true when
// the item continued on a wired error output: such a failure does not fail a
// run or a preview.
type ItemError struct {
	Source  string
	Item    int
	NodeID  string
	Msg     string
	Handled bool
}

// RunResult is what a run produced.
type RunResult struct {
	Outputs []string
	Errors  []ItemError
}

func toGraph(doc Document) fg.Graph {
	g := fg.Graph{
		Nodes: make([]fg.Node, len(doc.Nodes)),
		Edges: make([]fg.Edge, len(doc.Edges)),
	}
	for i, n := range doc.Nodes {
		g.Nodes[i] = fg.Node{ID: n.ID, Type: n.Type, Settings: n.Settings, Inputs: n.Inputs}
	}
	for i, e := range doc.Edges {
		g.Edges[i] = fg.Edge{
			ID:   e.ID,
			From: fg.Endpoint{Node: e.From.Node, Port: e.From.Port},
			To:   fg.Endpoint{Node: e.To.Node, Port: e.To.Port},
		}
	}
	return g
}

func newRegistry(env *execEnv) (*fg.Registry[video], error) {
	return fg.NewRegistry(catalogue(env)...)
}

// problems validates doc against the catalogue; pointers get the /graph prefix.
func problems(doc Document) []Problem {
	reg, err := newRegistry(newExecEnv(false, nil))
	if err != nil {
		return []Problem{{Pointer: "/graph", Msg: err.Error()}}
	}
	var out []Problem
	for _, p := range reg.Validate(toGraph(doc)) {
		out = append(out, Problem{Pointer: "/graph" + p.Pointer, Msg: p.Msg})
	}
	return out
}

// RunDocument runs doc with the given property values; load folder probes
// its files with prober. Invalid documents return a
// *flowgraph.InvalidGraphError. Each run records its outputs in its own
// recorder, so parallel runs share no state.
func RunDocument(ctx context.Context, doc Document, props map[string]any, prober Prober) (RunResult, error) {
	env := newExecEnv(false, prober)
	errs, err := runEnv(ctx, env, doc, props)
	return RunResult{Outputs: env.written.outputs(), Errors: errs}, err
}

// PreviewFile is a file a preview found (an input) or would write (an
// output). Source is the input an output comes from; inputs have none.
type PreviewFile struct {
	Path, Source string
	Media        Media
}

// PreviewResult is what a preview found: the input files, the files the run
// would write, with their predicted media, and the failed items.
type PreviewResult struct {
	Inputs, Outputs []PreviewFile
	Errors          []ItemError
}

// PreviewDocument runs doc with the given property values in preview mode:
// no node writes anything, the sources log their inputs and the sinks the
// outputs they would write. Load folder probes its files with prober, as in a
// run (ffprobe only reads). Errors are those of RunDocument.
func PreviewDocument(ctx context.Context, doc Document, props map[string]any, prober Prober) (PreviewResult, error) {
	env := newExecEnv(true, prober)
	errs, err := runEnv(ctx, env, doc, props)
	return PreviewResult{Inputs: env.inputs.list(), Outputs: env.planned.list(), Errors: errs}, err
}

// runEnv runs doc on the catalogue of env and returns the failed items.
func runEnv(ctx context.Context, env *execEnv, doc Document, props map[string]any) ([]ItemError, error) {
	reg, err := newRegistry(env)
	if err != nil {
		return nil, err
	}
	rep, err := reg.Run(ctx, toGraph(doc), props, nil)
	var errs []ItemError
	for _, e := range rep.Errors {
		errs = append(errs, ItemError{
			Source: e.Source, Item: e.Item, NodeID: e.NodeID, Msg: e.Err.Error(), Handled: e.Handled,
		})
	}
	return errs, err
}

// CheckProperties fails with a *ValidationError, one field
// "properties/<name>" per property sorted by name, when a property would have
// no value in a run with props (props has no value for it and one of its
// nodes no default) or the value it would get is not usable for it: a value
// in props, else each node's stored default, checked as for a default (so an
// empty list is "pick at least one"). A null in props is no value and hides
// the default, as in the run itself. Names in props that no property has are
// ignored.
func (p Pipeline) CheckProperties(props map[string]any) error {
	reg, err := newRegistry(newExecEnv(false, nil))
	if err != nil {
		return err
	}
	byName := propertyNodes(reg, p.Graph)
	var errs fieldErrors
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		if val := props[name]; val != nil {
			if msg := checkDefault(reg, p.Graph, byName[name], val); msg != "" {
				errs.add(propertyField(name), msg)
			}
			continue
		}
		if missingValue(p.Graph, byName[name], props, name) {
			errs.add(propertyField(name), "a value is required: the request has none and the property no default")
			continue
		}
		if msg := defaultProblem(reg, p.Graph, byName[name]); msg != "" {
			errs.add(propertyField(name), msg)
		}
	}
	if len(errs) > 0 {
		return &ValidationError{Errors: errs}
	}
	return nil
}

// defaultProblem returns why the stored default of one of the property nodes
// at indexes nodes cannot be a run's value, or "" when all can.
func defaultProblem(reg *fg.Registry[video], doc Document, nodes []int) string {
	for _, i := range nodes {
		if msg := checkDefault(reg, doc, []int{i}, doc.Nodes[i].Settings[defaultSetting]); msg != "" {
			return msg
		}
	}
	return ""
}

// missingValue reports whether the property name, on the nodes at indexes
// nodes, has no value in a run with props.
func missingValue(doc Document, nodes []int, props map[string]any, name string) bool {
	if val, ok := props[name]; ok {
		return val == nil
	}
	for _, i := range nodes {
		if doc.Nodes[i].Settings[defaultSetting] == nil {
			return true
		}
	}
	return false
}
