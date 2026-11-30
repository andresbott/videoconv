package pipelines

import (
	"context"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// ItemError is a node failure for one item of a run.
type ItemError struct {
	Source string
	Item   int
	NodeID string
	Msg    string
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

func newRegistry(rec *recorder) (*fg.Registry[video], error) {
	return fg.NewRegistry(catalogue(rec)...)
}

// problems validates doc against the catalogue; pointers get the /graph prefix.
func problems(doc Document) []Problem {
	reg, err := newRegistry(newRecorder())
	if err != nil {
		return []Problem{{Pointer: "/graph", Msg: err.Error()}}
	}
	var out []Problem
	for _, p := range reg.Validate(toGraph(doc)) {
		out = append(out, Problem{Pointer: "/graph" + p.Pointer, Msg: p.Msg})
	}
	return out
}

// RunDocument runs doc with the given property values. Invalid documents
// return a *flowgraph.InvalidGraphError. Each run records its outputs in its
// own recorder, so parallel runs share no state.
func RunDocument(ctx context.Context, doc Document, props map[string]any) (RunResult, error) {
	rec := newRecorder()
	reg, err := newRegistry(rec)
	if err != nil {
		return RunResult{}, err
	}
	rep, err := reg.Run(ctx, toGraph(doc), props, nil)
	res := RunResult{Outputs: rec.outputs()}
	for _, e := range rep.Errors {
		res.Errors = append(res.Errors, ItemError{Source: e.Source, Item: e.Item, NodeID: e.NodeID, Msg: e.Err.Error()})
	}
	return res, err
}
