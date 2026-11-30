package flowgraph

import (
	"context"
	"testing"
)

type items = []string

func emit(context.Context, NodeContext) ([]items, error)               { return nil, nil }
func process(_ context.Context, _ NodeContext, i items) (items, error) { return i, nil }
func consume(context.Context, NodeContext, items) error                { return nil }
func stream(name, typ string) Port                                     { return Port{Name: name, Type: typ, Stream: true} }
func srcType() NodeType[items] {
	return NodeType[items]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")}, Emit: emit}
}

func testTypes() []NodeType[items] {
	return []NodeType[items]{
		{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")}, Emit: emit,
			Settings: []Setting{
				{Name: "n", Kind: KindNumber},
				{Name: "mode", Kind: KindSelect, Options: []string{"a", "b"}},
				{Name: "list", Kind: KindTextList},
				{Name: "req", Kind: KindText, Required: true},
				{Name: "flag", Kind: KindBool},
				{Name: "p", Kind: KindPath},
			}},
		{ID: "step", Role: RoleTransform, Inputs: []Port{stream("x", "x")}, Outputs: []Port{stream("x", "x")}, Process: process},
		{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x"), {Name: "dir", Type: "path"}}, Consume: consume},
		PropertyNodeType[items]("prop.path", "Folder", Path),
		{ID: "other", Role: RoleTransform, Inputs: []Port{stream("y", "y")}, Outputs: []Port{stream("y", "y")}, Process: process},
	}
}

func testRegistry(t *testing.T) *Registry[items] {
	t.Helper()
	r, err := NewRegistry(testTypes()...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRegistryRejects(t *testing.T) {
	cases := map[string][]NodeType[items]{
		"duplicate id":          {srcType(), srcType()},
		"empty id":              {{Role: RoleProperty}},
		"source without emit":   {{ID: "a", Role: RoleSource}},
		"transform with emit":   {{ID: "a", Role: RoleTransform, Process: process, Emit: emit}},
		"sink with process":     {{ID: "a", Role: RoleSink, Process: process}},
		"property with consume": {{ID: "a", Role: RoleProperty, Consume: consume}},
		"unknown role":          {{ID: "a", Role: "weird"}},
		"two stream inputs": {{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{stream("a", "x"), stream("b", "x")}}},
		"two stream outputs": {{ID: "a", Role: RoleSource, Emit: emit,
			Outputs: []Port{stream("a", "x"), stream("b", "x")}}},
		"value output on source": {{ID: "a", Role: RoleSource, Emit: emit,
			Outputs: []Port{{Name: "v", Type: "text"}}}},
		"bad value input type": {{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{{Name: "v", Type: "file"}}}},
		"bad value output type": {{ID: "a", Role: RoleProperty,
			Outputs: []Port{{Name: "v", Type: "file"}}}},
	}
	for name, types := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewRegistry(types...); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestRegistryLookup(t *testing.T) {
	r := testRegistry(t)
	got := r.Types()
	if len(got) != 5 || got[0].ID != "src" || got[4].ID != "other" {
		t.Fatalf("unexpected order: %v", got)
	}
	if tp, ok := r.Type("prop.path"); !ok || tp.Role != RoleProperty {
		t.Fatalf("prop.path not found: %v %v", tp, ok)
	}
	if _, ok := r.Type("nope"); ok {
		t.Fatal("unexpected type")
	}
}

func TestPropertyNodeType(t *testing.T) {
	nt := PropertyNodeType[items]("property.number", "Number", Number)
	if nt.Role != RoleProperty || len(nt.Inputs) != 0 || len(nt.Outputs) != 1 {
		t.Fatalf("bad shape: %+v", nt)
	}
	if o := nt.Outputs[0]; o.Name != "value" || o.Type != "number" || o.Stream {
		t.Fatalf("bad output: %+v", o)
	}
	if len(nt.Settings) != 2 || nt.Settings[0].Name != "name" || !nt.Settings[0].Required ||
		nt.Settings[1].Name != "default" || nt.Settings[1].Kind != KindNumber || nt.Settings[1].Required {
		t.Fatalf("bad settings: %+v", nt.Settings)
	}
	kinds := map[ValueType]SettingKind{Text: KindText, Bool: KindBool, Path: KindPath}
	for vt, k := range kinds {
		if got := PropertyNodeType[items]("p", "P", vt).Settings[1].Kind; got != k {
			t.Errorf("%s: kind %s, want %s", vt, got, k)
		}
	}
}
