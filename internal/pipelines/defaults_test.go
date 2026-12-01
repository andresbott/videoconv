package pipelines

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
)

// propsDoc has a text property "title" (default "a"), a number property
// "count" (no default) and a bool property "flag" (default true).
func propsDoc() Document {
	return Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("p1", PropertyType, map[string]any{"name": "title", "type": "text", "default": "a"}, nil),
			node("p2", PropertyType, map[string]any{"name": "count", "type": "number"}, nil),
			node("p3", PropertyType, map[string]any{"name": "flag", "type": "bool", "default": true}, nil),
			node("p4", PropertyType, map[string]any{"name": "a/b~c", "type": "path"}, nil),
			node("load", "mock.load_folder", nil, nil),
		},
	}
}

func createProps(t *testing.T, s *Service) Pipeline {
	t.Helper()
	p, err := s.Create(context.Background(), Input{Name: "props", Graph: propsDoc()})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func settingsOf(t *testing.T, s *Service, id, nodeID string) map[string]any {
	t.Helper()
	p, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range p.Graph.Nodes {
		if n.ID == nodeID {
			return n.Settings
		}
	}
	t.Fatalf("node %s not found", nodeID)
	return nil
}

func TestSetDefaults(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, c := newSvc(t, db)
		p := createProps(t, s)
		if p.Valid {
			t.Fatal("the fixture must be invalid: defaults are saved on invalid pipelines")
		}
		c.t = t0.Add(time.Hour)

		err := s.SetDefaults(ctx, p.ID, map[string]any{"title": "b", "count": float64(3), "flag": nil})
		if err != nil {
			t.Fatal(err)
		}
		if got := settingsOf(t, s, p.ID, "p1")["default"]; got != "b" {
			t.Errorf("title default = %#v", got)
		}
		if got := settingsOf(t, s, p.ID, "p2")["default"]; got != float64(3) {
			t.Errorf("count default = %#v", got)
		}
		if _, ok := settingsOf(t, s, p.ID, "p3")["default"]; ok {
			t.Error("flag default not removed")
		}
		if got := settingsOf(t, s, p.ID, "p3")["type"]; got != "bool" {
			t.Errorf("other settings touched: type = %#v", got)
		}
		got, err := s.Get(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !got.UpdatedAt.Equal(p.UpdatedAt) {
			t.Errorf("updatedAt changed: %v -> %v", p.UpdatedAt, got.UpdatedAt)
		}
		if got.Name != p.Name || len(got.Graph.Nodes) != len(p.Graph.Nodes) {
			t.Errorf("pipeline changed: %+v", got)
		}
	})
}

func TestSetDefaultsSameNameSetsAll(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		doc := propsDoc()
		doc.Nodes = append(doc.Nodes, node("p5", PropertyType, map[string]any{"name": "title"}, nil))
		p, err := s.Create(ctx, Input{Name: "dup", Graph: doc})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetDefaults(ctx, p.ID, map[string]any{"title": "z"}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"p1", "p5"} {
			if got := settingsOf(t, s, p.ID, id)["default"]; got != "z" {
				t.Errorf("%s default = %#v", id, got)
			}
		}
	})
}

func TestSetDefaultsRejects(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p := createProps(t, s)
		cases := map[string]struct {
			in   map[string]any
			want []string
		}{
			"unknown name":       {map[string]any{"nope": "x"}, []string{"properties/nope"}},
			"not a property":     {map[string]any{"load": "x"}, []string{"properties/load"}},
			"text gets a number": {map[string]any{"title": float64(1)}, []string{"properties/title"}},
			"number gets text":   {map[string]any{"count": "3"}, []string{"properties/count"}},
			"bool gets text":     {map[string]any{"flag": "yes"}, []string{"properties/flag"}},
			"escaped pointer":    {map[string]any{"a/b~c": true}, []string{"properties/a~1b~0c"}},
			"sorted, all listed": {map[string]any{"title": "ok", "zz": 1, "count": "x"},
				[]string{"properties/count", "properties/zz"}},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				err := s.SetDefaults(ctx, p.ID, tc.in)
				if got := fieldsOf(t, err); !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("fields = %v, want %v (err %v)", got, tc.want, err)
				}
				if got := settingsOf(t, s, p.ID, "p1")["default"]; got != "a" {
					t.Fatalf("a rejected request stored something: title = %#v", got)
				}
			})
		}
	})
}

func TestSetDefaultsNotFound(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		s, _ := newSvc(t, db)
		err := s.SetDefaults(context.Background(), "missing", map[string]any{"x": "y"})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
}
