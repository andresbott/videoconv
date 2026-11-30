package pipelines

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func fieldsOf(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("want *ValidationError, got %T: %v", err, err)
	}
	out := make([]string, 0, len(verr.Errors))
	for _, f := range verr.Errors {
		out = append(out, f.Field)
	}
	return out
}

func TestNormalize(t *testing.T) {
	two := func(mod func(*Document)) Input {
		d := Document{Version: 1, Nodes: []DocNode{{ID: "a"}, {ID: "b"}}}
		mod(&d)
		return Input{Name: "P", Graph: d}
	}
	tests := []struct {
		name string
		in   Input
		want []string
	}{
		{"empty name", Input{Name: ""}, []string{"name"}},
		{"blank name", Input{Name: "   "}, []string{"name"}},
		{"long name", Input{Name: strings.Repeat("a", 65)}, []string{"name"}},
		{"long description", Input{Name: "P", Description: strings.Repeat("a", 501)}, []string{"description"}},
		{"version 2", Input{Name: "P", Graph: Document{Version: 2}}, []string{"graph/version"}},
		{"zero doc", Input{Name: "P"}, nil},
		{"duplicate node id", two(func(d *Document) { d.Nodes[1].ID = "a" }), []string{"graph/nodes/1/id"}},
		{"empty node id", two(func(d *Document) { d.Nodes[0].ID = "" }), []string{"graph/nodes/0/id"}},
		{"ghost target", two(func(d *Document) {
			d.Edges = []DocEdge{{ID: "e", From: PortRef{"a", "out"}, To: PortRef{"ghost", "in"}}}
		}), []string{"graph/edges/0/to/node"}},
		{"ghost source", two(func(d *Document) {
			d.Edges = []DocEdge{{ID: "e", From: PortRef{"ghost", "out"}, To: PortRef{"b", "in"}}}
		}), []string{"graph/edges/0/from/node"}},
		{"edge ids", two(func(d *Document) {
			e := DocEdge{ID: "e", From: PortRef{"a", "out"}, To: PortRef{"b", "in"}}
			d.Edges = []DocEdge{e, e, {From: e.From, To: e.To}}
		}), []string{"graph/edges/1/id", "graph/edges/2/id"}},
		{"all at once", Input{Name: "", Graph: Document{Version: 3}}, []string{"name", "graph/version"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := normalize(tc.in)
			if got := fieldsOf(t, err); !slices.Equal(got, tc.want) {
				t.Fatalf("fields = %v, want %v", got, tc.want)
			}
			if tc.name == "zero doc" && (out.Graph.Version != 1 || len(out.Graph.Nodes) != 0) {
				t.Errorf("zero doc not an empty v1: %+v", out.Graph)
			}
		})
	}
}
