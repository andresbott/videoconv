package pipelines

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"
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

// shapeCase is a graph with a broken document shape and the fields that name
// it; save and validate must answer it alike.
type shapeCase struct {
	name string
	doc  Document
	want []string
}

func shapeCases() []shapeCase {
	two := func(mod func(*Document)) Document {
		d := Document{Version: 1, Nodes: []DocNode{{ID: "a"}, {ID: "b"}}}
		mod(&d)
		return d
	}
	return []shapeCase{
		{"version 2", Document{Version: 2}, []string{"graph/version"}},
		{"version 0 with nodes", two(func(d *Document) { d.Version = 0 }), []string{"graph/version"}},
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
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want []string
	}{
		{"empty name", Input{Name: ""}, []string{"name"}},
		{"blank name", Input{Name: "   "}, []string{"name"}},
		{"long name", Input{Name: strings.Repeat("a", 65)}, []string{"name"}},
		{"long description", Input{Name: "P", Description: strings.Repeat("a", 501)}, []string{"description"}},
		{"zero doc", Input{Name: "P"}, nil},
		{"all at once", Input{Name: "", Graph: Document{Version: 3}}, []string{"name", "graph/version"}},
	}
	for _, sc := range shapeCases() {
		tests = append(tests, struct {
			name string
			in   Input
			want []string
		}{sc.name, Input{Name: "P", Graph: sc.doc}, sc.want})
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

func TestValidate(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)

		v, err := s.Validate(userExample())
		if err != nil || !v.Valid || len(v.Problems) != 0 {
			t.Fatalf("user example: %+v, %v", v, err)
		}

		broken := userExample()
		broken.Nodes[2].Settings = map[string]any{"qualityMode": "nope"}
		v, err = s.Validate(broken)
		if err != nil || v.Valid || len(v.Problems) == 0 {
			t.Fatalf("broken quality mode: %+v, %v", v, err)
		}
		if v.Problems[0].Pointer != "/graph/nodes/2/settings/qualityMode" {
			t.Errorf("problems = %v", v.Problems)
		}

		v, err = s.Validate(Document{})
		if err != nil || v.Valid || len(v.Problems) == 0 || v.Problems[0].Pointer != "/graph" {
			t.Fatalf("zero doc: %+v, %v", v, err)
		}

		if list, _ := s.List(ctx); len(list) != 0 {
			t.Fatalf("validate stored a pipeline: %+v", list)
		}
	})
}

// TestValidateSharesTheShapeCheckOfSave holds Validate, Create and Update to
// the same answer for every broken document shape.
func TestValidateSharesTheShapeCheckOfSave(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Kept"})
		if err != nil {
			t.Fatal(err)
		}
		for _, sc := range shapeCases() {
			t.Run(sc.name, func(t *testing.T) {
				_, err := s.Validate(sc.doc)
				if got := fieldsOf(t, err); !slices.Equal(got, sc.want) {
					t.Errorf("validate fields = %v, want %v", got, sc.want)
				}
				_, err = s.Create(ctx, Input{Name: "New", Graph: sc.doc})
				if got := fieldsOf(t, err); !slices.Equal(got, sc.want) {
					t.Errorf("create fields = %v, want %v", got, sc.want)
				}
				_, err = s.Update(ctx, p.ID, Input{Name: "Kept", Graph: sc.doc})
				if got := fieldsOf(t, err); !slices.Equal(got, sc.want) {
					t.Errorf("update fields = %v, want %v", got, sc.want)
				}
			})
		}
	})
}
