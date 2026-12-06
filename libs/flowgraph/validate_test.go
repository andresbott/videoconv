package flowgraph

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func n(id, typ string) Node { return Node{ID: id, Type: typ} }

func nodeWith(id, typ string, settings map[string]any, inputs map[string]any) Node {
	return Node{ID: id, Type: typ, Settings: settings, Inputs: inputs}
}

func e(id, from, fromPort, to, toPort string) Edge {
	return Edge{ID: id, From: Endpoint{from, fromPort}, To: Endpoint{to, toPort}}
}

func pointers(ps []Problem) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Pointer)
	}
	return out
}

func sinkWithDir() Node {
	return nodeWith("k", "sink", nil, map[string]any{"dir": "/out"})
}

func srcNode() Node {
	return nodeWith("s", "src", map[string]any{"req": "r"}, nil)
}

func TestValidateValidChain(t *testing.T) {
	g := Graph{
		Nodes: []Node{srcNode(), n("t", "step"), sinkWithDir()},
		Edges: []Edge{e("e0", "s", "x", "t", "x"), e("e1", "t", "x", "k", "x")},
	}
	if ps := testRegistry(t).Validate(g); ps != nil {
		t.Fatalf("expected no problems, got %v", ps)
	}
}

func TestValueInputWiredFromProperty(t *testing.T) {
	g := Graph{
		Nodes: []Node{srcNode(), n("k", "sink"), nodeWith("p", "prop.path", map[string]any{"name": "dir"}, nil)},
		Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", "dir")},
	}
	if ps := testRegistry(t).Validate(g); ps != nil {
		t.Fatalf("expected no problems, got %v", ps)
	}
}

func TestValidateProblems(t *testing.T) {
	prop := func(id, name string) Node {
		return nodeWith(id, "prop.path", map[string]any{"name": name}, nil)
	}
	cases := []struct {
		name string
		g    Graph
		want []string
	}{
		{"empty graph", Graph{}, []string{"", ""}},
		{"unknown type", Graph{Nodes: []Node{srcNode(), sinkWithDir(), n("z", "nope")}, Edges: []Edge{e("e0", "s", "x", "k", "x")}},
			[]string{"/nodes/2/type"}},
		{"unknown port", Graph{Nodes: []Node{srcNode(), sinkWithDir()}, Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "s", "q", "k", "x")}},
			[]string{"/edges/1"}},
		{"input to input", Graph{Nodes: []Node{srcNode(), n("t", "step"), sinkWithDir()},
			Edges: []Edge{e("e0", "s", "x", "t", "x"), e("e1", "t", "x", "k", "x"), e("e2", "k", "x", "t", "x")}},
			[]string{"/edges/2"}},
		{"output to output", Graph{Nodes: []Node{srcNode(), n("t", "step"), sinkWithDir()},
			Edges: []Edge{e("e0", "s", "x", "t", "x"), e("e1", "t", "x", "k", "x"), e("e2", "s", "x", "t", "x"), e("e3", "t", "x", "s", "x")}},
			[]string{"/edges/3"}},
		{"socket mismatch", Graph{Nodes: []Node{srcNode(), n("o", "other"), sinkWithDir()},
			Edges: []Edge{e("e0", "s", "x", "o", "y"), e("e1", "s", "x", "k", "x")}},
			[]string{"/edges/0", "/nodes/1", "/nodes/1"}},
		{"stream into value", Graph{Nodes: []Node{srcNode(), sinkWithDir()},
			Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "s", "x", "k", "dir")}},
			[]string{"/edges/1"}},
		{"cycle", Graph{Nodes: []Node{srcNode(), n("a", "step"), n("b", "step"), sinkWithDir()},
			Edges: []Edge{e("e0", "s", "x", "a", "x"), e("e1", "a", "x", "b", "x"), e("e2", "b", "x", "a", "x"), e("e3", "b", "x", "k", "x")}},
			[]string{"/edges/2"}},
		{"value input two wires", Graph{Nodes: []Node{srcNode(), n("k", "sink"), prop("p", "a"), prop("q", "b")},
			Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", "dir"), e("e2", "q", "value", "k", "dir")}},
			[]string{"/edges/2"}},
		{"value input unset", Graph{Nodes: []Node{srcNode(), n("k", "sink")}, Edges: []Edge{e("e0", "s", "x", "k", "x")}},
			[]string{"/nodes/1/inputs/dir"}},
		{"stream input unwired", Graph{Nodes: []Node{srcNode(), sinkWithDir(), n("t", "step")},
			Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "t", "x", "k", "x")}},
			[]string{"/nodes/2"}},
		{"stream output unwired", Graph{Nodes: []Node{srcNode(), sinkWithDir(), n("t", "step")},
			Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "s", "x", "t", "x")}},
			[]string{"/nodes/2"}},
		{"property unwired", Graph{Nodes: []Node{srcNode(), sinkWithDir(), prop("p", "a")}, Edges: []Edge{e("e0", "s", "x", "k", "x")}},
			[]string{"/nodes/2"}},
		{"source reaches no sink", Graph{Nodes: []Node{srcNode(), sinkWithDir(), nodeWith("s2", "src", map[string]any{"req": "r"}, nil), n("t", "step")},
			Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "s2", "x", "t", "x")}},
			[]string{"/nodes/3", "/nodes/2"}},
		{"no source", Graph{Nodes: []Node{sinkWithDir()}, Edges: nil},
			[]string{"/nodes/0", ""}},
		{"no sink", Graph{Nodes: []Node{srcNode()}, Edges: nil},
			[]string{"/nodes/0", "/nodes/0", ""}},
		{"duplicate property name", Graph{Nodes: []Node{srcNode(), n("k", "sink"), prop("p", "dir"), prop("q", "dir")},
			Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", "dir"), e("e2", "q", "value", "k", "dir")}},
			[]string{"/edges/2", "/nodes/3/settings/name"}},
	}
	r := testRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := pointers(r.Validate(tc.g))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pointers = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateSettings(t *testing.T) {
	cases := []struct {
		name     string
		settings map[string]any
		want     []string
	}{
		{"optional missing", map[string]any{"req": "r"}, nil},
		{"required missing", map[string]any{}, []string{"/nodes/0/settings/req"}},
		{"required nil", map[string]any{"req": nil}, []string{"/nodes/0/settings/req"}},
		{"required empty text", map[string]any{"req": ""}, []string{"/nodes/0/settings/req"}},
		{"required blank text is kept", map[string]any{"req": " "}, nil},
		{"optional empty text", map[string]any{"req": "r", "p": ""}, nil},
		{"number float", map[string]any{"req": "r", "n": 1.5}, nil},
		{"number int", map[string]any{"req": "r", "n": 3}, nil},
		{"number int64", map[string]any{"req": "r", "n": int64(3)}, nil},
		{"number string", map[string]any{"req": "r", "n": "x"}, []string{"/nodes/0/settings/n"}},
		{"select ok", map[string]any{"req": "r", "mode": "a"}, nil},
		{"select outside", map[string]any{"req": "r", "mode": "c"}, []string{"/nodes/0/settings/mode"}},
		{"select not string", map[string]any{"req": "r", "mode": 1}, []string{"/nodes/0/settings/mode"}},
		{"list any ok", map[string]any{"req": "r", "list": []any{"a", "b"}}, nil},
		{"list strings ok", map[string]any{"req": "r", "list": []string{"a"}}, nil},
		{"list mixed", map[string]any{"req": "r", "list": []any{"a", 1}}, []string{"/nodes/0/settings/list"}},
		{"list scalar", map[string]any{"req": "r", "list": "a"}, []string{"/nodes/0/settings/list"}},
		{"text wrong", map[string]any{"req": 5}, []string{"/nodes/0/settings/req"}},
		{"bool ok", map[string]any{"req": "r", "flag": true}, nil},
		{"bool wrong", map[string]any{"req": "r", "flag": "yes"}, []string{"/nodes/0/settings/flag"}},
		{"path wrong", map[string]any{"req": "r", "p": 1}, []string{"/nodes/0/settings/p"}},
		{"multi any ok", map[string]any{"req": "r", "multi": []any{"a", "b"}}, nil},
		{"multi strings ok", map[string]any{"req": "r", "multi": []string{"a"}}, nil},
		{"multi repeated ok", map[string]any{"req": "r", "multi": []any{"a", "a"}}, nil},
		{"multi outside", map[string]any{"req": "r", "multi": []any{"c"}}, []string{"/nodes/0/settings/multi"}},
		{"multi mixed", map[string]any{"req": "r", "multi": []any{"a", 1}}, []string{"/nodes/0/settings/multi"}},
		{"multi scalar", map[string]any{"req": "r", "multi": "a"}, []string{"/nodes/0/settings/multi"}},
		{"optional multi empty", map[string]any{"req": "r", "multi": []any{}}, nil},
		{"optional list empty", map[string]any{"req": "r", "list": []any{}}, nil},
	}
	r := testRegistry(t)
	for i, tc := range cases {
		t.Run(strconv.Itoa(i)+" "+tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: []Node{nodeWith("s", "src", tc.settings, nil), sinkWithDir()},
				Edges: []Edge{e("e0", "s", "x", "k", "x")},
			}
			got := pointers(r.Validate(g))
			if len(tc.want) == 0 {
				tc.want = []string{}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pointers = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateRequiredList(t *testing.T) {
	r, err := NewRegistry(
		NodeType[items]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")}, Emit: emit,
			Settings: []Setting{
				{Name: "multi", Kind: KindMultiSelect, Options: []string{"a", "b"}, Required: true},
				{Name: "list", Kind: KindTextList, Required: true},
			}},
		NodeType[items]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x")}, Consume: consume},
	)
	if err != nil {
		t.Fatal(err)
	}
	both := func(v any) map[string]any { return map[string]any{"multi": v, "list": v} }
	missing := []string{"/nodes/0/settings/multi", "/nodes/0/settings/list"}
	cases := []struct {
		name     string
		settings map[string]any
		want     []string
	}{
		{"missing", map[string]any{}, missing},
		{"nil", both(nil), missing},
		{"empty any", both([]any{}), missing},
		{"empty strings", both([]string{}), missing},
		{"set", both([]any{"a"}), []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: []Node{nodeWith("s", "src", tc.settings, nil), n("k", "sink")},
				Edges: []Edge{e("e0", "s", "x", "k", "x")},
			}
			got := pointers(r.Validate(g))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pointers = %q, want %q", got, tc.want)
			}
			for _, p := range r.Validate(g) {
				if !strings.HasSuffix(p.Msg, "is required") {
					t.Errorf("%s: message %q, want a required problem", p.Pointer, p.Msg)
				}
			}
		})
	}
}

func TestValidateEmptyPropertyName(t *testing.T) {
	g := Graph{
		Nodes: []Node{srcNode(), n("k", "sink"), nodeWith("p", "prop.path", map[string]any{"name": ""}, nil)},
		Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", "dir")},
	}
	got := pointers(testRegistry(t).Validate(g))
	if want := []string{"/nodes/2/settings/name"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pointers = %q, want %q", got, want)
	}
}

func TestValidateInlineValueTypes(t *testing.T) {
	cases := []struct {
		name string
		val  any
		want []string
	}{
		{"string", "/out", nil},
		{"number", 5, []string{"/nodes/1/inputs/dir"}},
		{"bool", true, []string{"/nodes/1/inputs/dir"}},
	}
	r := testRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: []Node{srcNode(), nodeWith("k", "sink", nil, map[string]any{"dir": tc.val})},
				Edges: []Edge{e("e0", "s", "x", "k", "x")},
			}
			got := pointers(r.Validate(g))
			if len(tc.want) == 0 {
				tc.want = []string{}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pointers = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValueTypeAccepts(t *testing.T) {
	cases := []struct {
		vt   ValueType
		val  any
		want bool
	}{
		{Text, "a", true}, {Text, 1, false},
		{Path, "a", true}, {Path, true, false},
		{Number, 1.5, true}, {Number, int32(2), true}, {Number, "1", false},
		{Bool, true, true}, {Bool, "true", false},
		{List, []string{}, true}, {List, []string{"a"}, true}, {List, []any{"a"}, true}, {List, []any{}, true},
		{List, "a", false}, {List, []any{1}, false}, {List, []any{"a", 1}, false}, {List, nil, false},
	}
	for _, tc := range cases {
		if got := tc.vt.Accepts(tc.val); got != tc.want {
			t.Errorf("%s.Accepts(%#v) = %t, want %t", tc.vt, tc.val, got, tc.want)
		}
	}
}

// listRegistry has a sink with a text and a list value input and a property
// node whose type defaults to text.
func listRegistry(t *testing.T) *Registry[items] {
	t.Helper()
	r, err := NewRegistry(
		srcType(),
		NodeType[items]{ID: "sink", Role: RoleSink, Consume: consume,
			Inputs: []Port{stream("x", "x"), {Name: "label", Type: "text"}, {Name: "tags", Type: "list"}}},
		PropertyNodeType[items]("prop", "Property", Text),
	)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestListPropertyWiring(t *testing.T) {
	listProp := nodeWith("p", "prop", map[string]any{"name": "tags", "type": "list", "default": []any{"a"}}, nil)
	cases := []struct {
		name   string
		inputs map[string]any
		port   string
		want   []Problem
	}{
		{"into a list input", map[string]any{"label": "l"}, "tags", nil},
		{"into a text input", map[string]any{"label": "l", "tags": []any{"a"}}, "label", []Problem{
			{"/edges/0", "cannot connect list to text"},
			{"/nodes/2", "property is not connected to anything"},
		}},
	}
	r := listRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: []Node{n("s", "src"), nodeWith("k", "sink", nil, tc.inputs), listProp},
				Edges: []Edge{e("e0", "p", "value", "k", tc.port), e("e1", "s", "x", "k", "x")},
			}
			if got := r.Validate(g); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("problems = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestValidateInlineListValue(t *testing.T) {
	cases := []struct {
		name string
		val  any
		want []string
	}{
		{"strings", []string{"a"}, []string{}},
		{"any of strings", []any{"a"}, []string{}},
		{"scalar", "a", []string{"/nodes/1/inputs/tags"}},
		{"mixed", []any{"a", 1}, []string{"/nodes/1/inputs/tags"}},
	}
	r := listRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: []Node{n("s", "src"), nodeWith("k", "sink", nil, map[string]any{"label": "l", "tags": tc.val})},
				Edges: []Edge{e("e0", "s", "x", "k", "x")},
			}
			if got := pointers(r.Validate(g)); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pointers = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateOptionalInput(t *testing.T) {
	r, err := NewRegistry(
		srcType(),
		NodeType[items]{ID: "sink", Role: RoleSink, Consume: consume,
			Inputs:   []Port{stream("x", "x"), {Name: "exts", Type: "list", Optional: true}},
			Settings: []Setting{{Name: "exts", Kind: KindMultiSelect, Options: []string{"a", "b"}, Required: true}}},
		PropertyNodeType[items]("prop", "Property", List),
	)
	if err != nil {
		t.Fatal(err)
	}
	prop := func(id string, settings map[string]any) Node {
		return nodeWith(id, "prop", settings, nil)
	}
	listProp := prop("p", map[string]any{"name": "exts"})
	wire := e("e1", "p", "value", "k", "exts")
	cases := []struct {
		name     string
		settings map[string]any
		inputs   map[string]any
		props    []Node
		edges    []Edge
		want     []Problem
	}{
		{name: "unwired uses the setting", settings: map[string]any{"exts": []any{"a"}}},
		{name: "unwired checks the setting", settings: map[string]any{"exts": []any{"c"}},
			want: []Problem{{"/nodes/1/settings/exts", `setting "exts": expected a list of values from [a b], got [c]`}}},
		{name: "unwired requires the setting",
			want: []Problem{{"/nodes/1/settings/exts", `setting "exts" is required`}}},
		{name: "inline value", settings: map[string]any{"exts": []any{"a"}}, inputs: map[string]any{"exts": []any{"b"}},
			want: []Problem{{"/nodes/1/inputs/exts", `optional input "exts" takes no inline value; use the "exts" setting`}}},
		{name: "wired skips a missing setting", props: []Node{listProp}, edges: []Edge{wire}},
		{name: "wired skips a bad setting", settings: map[string]any{"exts": []any{"c"}}, props: []Node{listProp}, edges: []Edge{wire}},
		{name: "wired and inline", settings: map[string]any{"exts": []any{"a"}}, inputs: map[string]any{"exts": []any{"b"}},
			props: []Node{listProp}, edges: []Edge{wire},
			want: []Problem{{"/nodes/1/inputs/exts", `optional input "exts" takes no inline value; use the "exts" setting`}}},
		{name: "two wires", props: []Node{listProp, prop("q", map[string]any{"name": "more"})},
			edges: []Edge{wire, e("e2", "q", "value", "k", "exts")},
			want:  []Problem{{"/edges/2", `value input "exts" has more than one wire`}}},
		{name: "miswired skips the setting", props: []Node{prop("p", map[string]any{"name": "exts", "type": "text"})},
			edges: []Edge{wire},
			want: []Problem{
				{"/edges/1", "cannot connect text to list"},
				{"/nodes/2", "property is not connected to anything"},
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: append([]Node{n("s", "src"), nodeWith("k", "sink", tc.settings, tc.inputs)}, tc.props...),
				Edges: append([]Edge{e("e0", "s", "x", "k", "x")}, tc.edges...),
			}
			if got := r.Validate(g); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("problems = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestValidateReportsBadIDs(t *testing.T) {
	cases := []struct {
		name string
		g    Graph
		want string
	}{
		{"empty node id", Graph{Nodes: []Node{srcNode(), n("", "step")}}, "/nodes/1/id"},
		{"duplicate node id", Graph{Nodes: []Node{srcNode(), n("s", "step")}}, "/nodes/1/id"},
		{"empty edge id", Graph{Nodes: []Node{srcNode(), n("t", "step")}, Edges: []Edge{e("", "s", "x", "t", "x")}}, "/edges/0/id"},
		{"duplicate edge id", Graph{Nodes: []Node{srcNode(), n("t", "step")},
			Edges: []Edge{e("e", "s", "x", "t", "x"), e("e", "s", "x", "t", "x")}}, "/edges/1/id"},
		{"ghost from", Graph{Nodes: []Node{srcNode()}, Edges: []Edge{e("e", "nope", "x", "s", "x")}}, "/edges/0"},
		{"ghost to", Graph{Nodes: []Node{srcNode()}, Edges: []Edge{e("e", "s", "x", "nope", "x")}}, "/edges/0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := pointers(testRegistry(t).Validate(tc.g))
			for _, p := range got {
				if p == tc.want {
					return
				}
			}
			t.Fatalf("pointers = %v, want %s among them", got, tc.want)
		})
	}
}

func TestValidatePropertyTypeSetting(t *testing.T) {
	cases := []struct {
		name     string
		settings map[string]any
		want     []string
	}{
		{"default type fits", map[string]any{"name": "dir"}, []string{}},
		{"path default ok", map[string]any{"name": "dir", "default": "/in"}, []string{}},
		{"text type wires into nothing typed path", map[string]any{"name": "dir", "type": "text"}, []string{"/edges/1", "/nodes/1/inputs/dir", "/nodes/2"}},
		{"default of wrong type", map[string]any{"name": "dir", "default": 3}, []string{"/nodes/2/settings/default"}},
		{"number default for number type", map[string]any{"name": "dir", "type": "number", "default": 3},
			[]string{"/edges/1", "/nodes/1/inputs/dir", "/nodes/2"}},
		{"unknown type", map[string]any{"name": "dir", "type": "file"}, []string{"/nodes/2/settings/type"}},
	}
	r := testRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := Graph{
				Nodes: []Node{srcNode(), n("k", "sink"), nodeWith("p", "prop.path", tc.settings, nil)},
				Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", "dir")},
			}
			got := pointers(r.Validate(g))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pointers = %q, want %q", got, tc.want)
			}
		})
	}
}
