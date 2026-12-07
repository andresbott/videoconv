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

func TestApplyDefaultsListLeavesBlankOptionsOut(t *testing.T) {
	reg, err := newRegistry(newExecEnv(false, nil))
	if err != nil {
		t.Fatal(err)
	}
	doc := listDoc(nil)
	doc.Nodes[0].Settings["options"] = []any{"mkv", " ", "mp4", ""}
	err = applyDefaults(reg, doc, map[string]any{"exts": []any{"avi"}})
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	want := []FieldError{{Field: "properties/exts", Msg: "must be one of the options: mkv, mp4"}}
	if !reflect.DeepEqual(verr.Errors, want) {
		t.Fatalf("errors = %v, want %v", verr.Errors, want)
	}
}

// listDoc has a list property "exts" with the options mkv and mp4 and the
// default stored as def (none when nil).
func listDoc(def any) Document {
	settings := map[string]any{"name": "exts", "type": "list", "options": []any{"mkv", "mp4"}}
	if def != nil {
		settings["default"] = def
	}
	return Document{
		Version: DocVersion,
		Nodes:   []DocNode{node("p", PropertyType, settings, nil), node("load", "mock.load_folder", nil, nil)},
	}
}

func TestApplyDefaultsList(t *testing.T) {
	reg, err := newRegistry(newExecEnv(false, nil))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		val     any
		want    any // the default stored; nil: none
		wantErr string
	}{
		{name: "a pick is stored", val: []any{"mp4"}, want: []any{"mp4"}},
		{name: "every option", val: []any{"mkv", "mp4"}, want: []any{"mkv", "mp4"}},
		{name: "null removes the default", val: nil},
		{name: "not an option", val: []any{"avi"}, want: []any{"mkv"}, wantErr: "must be one of the options: mkv, mp4"},
		{name: "empty pick", val: []any{}, want: []any{"mkv"}, wantErr: "pick at least one"},
		{name: "a string for a list", val: "mkv", want: []any{"mkv"}, wantErr: "must be a list value"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := listDoc([]any{"mkv"})
			err := applyDefaults(reg, doc, map[string]any{"exts": tc.val})
			var verr *ValidationError
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("err = %v", err)
			case tc.wantErr != "" && !errors.As(err, &verr):
				t.Fatalf("err = %v, want *ValidationError", err)
			case tc.wantErr != "":
				if want := []FieldError{{Field: "properties/exts", Msg: tc.wantErr}}; !reflect.DeepEqual(verr.Errors, want) {
					t.Fatalf("errors = %v, want %v", verr.Errors, want)
				}
			}
			if got := doc.Nodes[0].Settings["default"]; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("default = %#v, want %#v", got, tc.want)
			}
		})
	}
}
