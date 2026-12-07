package flowgraph

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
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
	listProp := nodeWith("p", "prop", map[string]any{"name": "tags", "type": "list", "options": []any{"a"}, "default": []any{"a"}}, nil)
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

func TestValidateListPropertyOptions(t *testing.T) {
	list := func(extra map[string]any) map[string]any {
		s := map[string]any{"name": "tags", "type": "list"}
		maps.Copy(s, extra)
		return s
	}
	type m = map[string]any
	opts := []any{"mkv", "mp4"}
	noOption := Problem{"/nodes/2/settings/options", "a list property needs at least one option"}
	cases := []struct {
		name     string
		settings map[string]any
		port     string
		want     []Problem
	}{
		{"pick of the options", list(m{"options": opts, "default": []any{"mkv"}}), "tags", nil},
		{"no default", list(m{"options": opts}), "tags", nil},
		{"strings", list(m{"options": []string{"mkv"}, "default": []string{"mkv"}}), "tags", nil},
		{"not an option", list(m{"options": opts, "default": []any{"mkv", "avi"}}), "tags",
			[]Problem{{"/nodes/2/settings/default", `setting "default": "avi" is not one of the options`}}},
		{"empty pick", list(m{"options": opts, "default": []any{}}), "tags",
			[]Problem{{"/nodes/2/settings/default", `setting "default": pick at least one`}}},
		{"scalar default", list(m{"options": opts, "default": "mkv"}), "tags",
			[]Problem{{"/nodes/2/settings/default", `setting "default": expected list, got string`}}},
		{"options missing", list(nil), "tags", []Problem{noOption}},
		{"options empty", list(m{"options": []any{}}), "tags", []Problem{noOption}},
		{"options blank", list(m{"options": []any{" ", ""}}), "tags", []Problem{noOption}},
		{"options not a list", list(m{"options": "mkv"}), "tags",
			[]Problem{{"/nodes/2/settings/options", `setting "options": expected a list of text, got mkv`}}},
		{"text property ignores options", map[string]any{"name": "tags", "options": opts, "default": "x"}, "label", nil},
		{"text property without options", map[string]any{"name": "tags", "default": "x"}, "label", nil},
	}
	r := listRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inputs := map[string]any{"label": "l", "tags": []any{"a"}}
			delete(inputs, tc.port)
			g := Graph{
				Nodes: []Node{n("s", "src"), nodeWith("k", "sink", nil, inputs), nodeWith("p", "prop", tc.settings, nil)},
				Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", tc.port)},
			}
			if got := r.Validate(g); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("problems = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCheckPropertyValue(t *testing.T) {
	r := listRegistry(t)
	list := Node{Type: "prop", Settings: map[string]any{"type": "list", "options": []any{"mkv", "mp4"}}}
	cases := []struct {
		name    string
		n       Node
		val     any
		wantIs  error
		wantMsg string
	}{
		{name: "pick", n: list, val: []any{"mp4", "mkv"}},
		{name: "strings", n: list, val: []string{"mkv"}},
		{name: "empty pick", n: list, val: []any{}, wantIs: ErrEmptyPick, wantMsg: "pick at least one"},
		{name: "not an option", n: list, val: []any{"avi"}, wantIs: ErrNotAnOption, wantMsg: `"avi" is not one of the options`},
		{name: "a blank option is no option", val: []any{" "}, wantIs: ErrNotAnOption, wantMsg: `" " is not one of the options`,
			n: Node{Type: "prop", Settings: map[string]any{"type": "list", "options": []any{"mkv", " "}}}},
		{name: "wrong type", n: list, val: "mkv", wantMsg: "expected list, got string"},
		{name: "text property", n: Node{Type: "prop"}, val: "x"},
		{name: "text property, wrong type", n: Node{Type: "prop"}, val: 3, wantMsg: "expected text, got int"},
		{name: "unknown type", n: Node{Type: "nope"}, val: "x", wantMsg: `node type "nope" is not a property type`},
		{name: "not a property", n: Node{Type: "sink"}, val: "x", wantMsg: `node type "sink" is not a property type`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := r.CheckPropertyValue(tc.n, tc.val)
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantMsg {
				t.Fatalf("err = %v, want %q", err, tc.wantMsg)
			}
			if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
				t.Fatalf("err = %v, want it to be %v", err, tc.wantIs)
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
	listProp := prop("p", map[string]any{"name": "exts", "options": []any{"a"}})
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
		{name: "two wires", props: []Node{listProp, prop("q", map[string]any{"name": "more", "options": []any{"a"}})},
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

// splitRegistry returns a registry with a source, a sink and a transform
// "split" with the ordinary stream outputs "a" and "b" and the error output
// "bad".
func splitRegistry(t *testing.T) *Registry[items] {
	t.Helper()
	r, err := NewRegistry(
		NodeType[items]{ID: "src", Role: RoleSource, Emit: emit, Outputs: []Port{stream("out", "x")}},
		NodeType[items]{ID: "split", Role: RoleTransform, Process: process, Inputs: []Port{stream("in", "x")},
			Outputs: []Port{stream("a", "x"), stream("b", "x"), {Name: "bad", Type: "x", Stream: true, Error: true}}},
		NodeType[items]{ID: "sink", Role: RoleSink, Consume: consume, Inputs: []Port{stream("in", "x")}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUnwiredErrorOutputIsFine(t *testing.T) {
	g := Graph{
		Nodes: []Node{n("s", "src"), n("p", "split"), n("ka", "sink"), n("kb", "sink")},
		Edges: []Edge{e("e0", "s", "out", "p", "in"), e("e1", "p", "a", "ka", "in"), e("e2", "p", "b", "kb", "in")},
	}
	if ps := splitRegistry(t).Validate(g); ps != nil {
		t.Fatalf("expected no problems, got %v", ps)
	}
}

func TestUnwiredOrdinaryOutputIsAProblem(t *testing.T) {
	g := Graph{
		Nodes: []Node{n("s", "src"), n("p", "split"), n("ka", "sink")},
		Edges: []Edge{e("e0", "s", "out", "p", "in"), e("e1", "p", "a", "ka", "in")},
	}
	want := []Problem{{Pointer: "/nodes/1", Msg: `stream output "b" is not connected`}}
	if ps := splitRegistry(t).Validate(g); !reflect.DeepEqual(ps, want) {
		t.Fatalf("got %v, want %v", ps, want)
	}
}

func TestWiredErrorOutputIsValid(t *testing.T) {
	g := Graph{
		Nodes: []Node{n("s", "src"), n("p", "split"), n("ka", "sink"), n("kb", "sink"), n("ke", "sink")},
		Edges: []Edge{e("e0", "s", "out", "p", "in"), e("e1", "p", "a", "ka", "in"), e("e2", "p", "b", "kb", "in"),
			e("e3", "p", "bad", "ke", "in")},
	}
	if ps := splitRegistry(t).Validate(g); ps != nil {
		t.Fatalf("expected no problems, got %v", ps)
	}
}

// rulesRegistry registers a source and a sink "rules" with ruleSettings.
func rulesRegistry(t *testing.T, required bool) *Registry[items] {
	t.Helper()
	r, err := NewRegistry(srcType(),
		NodeType[items]{ID: "rules", Role: RoleSink, Consume: consume, Inputs: []Port{stream("x", "x")},
			Settings: ruleSettings(required)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// validateRules validates src -> rules with the given settings on the rules node.
func validateRules(t *testing.T, required bool, settings map[string]any) []Problem {
	t.Helper()
	g := Graph{
		Nodes: []Node{n("s", "src"), nodeWith("k", "rules", settings, nil)},
		Edges: []Edge{e("e0", "s", "x", "k", "x")},
	}
	return rulesRegistry(t, required).Validate(g)
}

func TestSettingRangeAndInteger(t *testing.T) {
	cases := []struct {
		val  any
		want string // "" for no problem
	}{
		{0, "between 1 and 10"},
		{11, "between 1 and 10"},
		{float64(0.5), "between 1 and 10"},
		{2.5, "whole number"},
		{3.0, ""},
		{1, ""},
		{10, ""},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.val), func(t *testing.T) {
			ps := validateRules(t, false, map[string]any{"n": tc.val})
			if tc.want == "" {
				if ps != nil {
					t.Fatalf("expected no problems, got %v", ps)
				}
				return
			}
			if len(ps) != 1 || ps[0].Pointer != "/nodes/1/settings/n" || !strings.Contains(ps[0].Msg, tc.want) {
				t.Fatalf("problems = %v, want one on /nodes/1/settings/n containing %q", ps, tc.want)
			}
		})
	}
}

func TestSettingOneBoundMessages(t *testing.T) {
	r, err := NewRegistry(srcType(),
		NodeType[items]{ID: "k", Role: RoleSink, Consume: consume, Inputs: []Port{stream("x", "x")},
			Settings: []Setting{{Name: "lo", Kind: KindNumber, Min: ptr(1)}, {Name: "hi", Kind: KindNumber, Max: ptr(9)}}})
	if err != nil {
		t.Fatal(err)
	}
	g := Graph{
		Nodes: []Node{n("s", "src"), nodeWith("k", "k", map[string]any{"lo": 0, "hi": 10}, nil)},
		Edges: []Edge{e("e0", "s", "x", "k", "x")},
	}
	ps := r.Validate(g)
	if len(ps) != 2 || !strings.Contains(ps[0].Msg, "at least 1") || !strings.Contains(ps[1].Msg, "at most 9") {
		t.Fatalf("problems = %v", ps)
	}
}

func TestSettingRangeAcceptsIntAndFloat(t *testing.T) {
	for _, val := range []any{4, float64(4), int64(4), uint8(4), float32(4)} {
		if ps := validateRules(t, true, map[string]any{"n": val}); ps != nil {
			t.Fatalf("%T(4): expected no problems, got %v", val, ps)
		}
	}
}

func TestShowWhenInactiveSettingIsNotChecked(t *testing.T) {
	for name, settings := range map[string]map[string]any{
		"out of range": {"mode": "y", "n": 99},
		"wrong type":   {"mode": "y", "n": "text"},
		"absent":       {"mode": "y"},
	} {
		t.Run(name, func(t *testing.T) {
			if ps := validateRules(t, true, settings); ps != nil {
				t.Fatalf("expected no problems, got %v", ps)
			}
		})
	}
}

func TestShowWhenActiveRequiredSettingIsChecked(t *testing.T) {
	ps := validateRules(t, true, map[string]any{"mode": "x"})
	if len(ps) != 1 || ps[0].Pointer != "/nodes/1/settings/n" || ps[0].Msg != `setting "n" is required` {
		t.Fatalf("problems = %v", ps)
	}
}

func TestShowWhenUsesControllerDefault(t *testing.T) {
	ps := validateRules(t, true, nil)
	if len(ps) != 1 || ps[0].Pointer != "/nodes/1/settings/n" || ps[0].Msg != `setting "n" is required` {
		t.Fatalf("problems = %v", ps)
	}
}

func TestShowWhenInvalidControllerHidesDependents(t *testing.T) {
	ps := validateRules(t, true, map[string]any{"mode": "zzz", "n": 99})
	if len(ps) != 1 || ps[0].Pointer != "/nodes/1/settings/mode" {
		t.Fatalf("problems = %v, want exactly one on /nodes/1/settings/mode", ps)
	}
}

// joinRegistry returns a registry with a source "src" (out x), transforms
// "re" (x to v) and "lo" (x to a), a join "box" with the repeatable inputs v
// (required) and a (optional) and the output f, a join "pair" with the plain
// stream inputs v and a and the output f, a join "vbox" with the repeatable
// input v and the output v, a transform "gen" with no input and the output v,
// a join "obox" with the optional repeatable input v and the output v, and a
// sink "sink" (in f).
func joinRegistry(t *testing.T) *Registry[items] {
	t.Helper()
	optional := repeat("a", "a")
	optional.Optional = true
	optionalV := repeat("v", "v")
	optionalV.Optional = true
	r, err := NewRegistry(
		NodeType[items]{ID: "src", Role: RoleSource, Emit: emit, Outputs: []Port{stream("x", "x")}},
		NodeType[items]{ID: "re", Role: RoleTransform, Process: process, Inputs: []Port{stream("x", "x")},
			Outputs: []Port{stream("v", "v")}},
		NodeType[items]{ID: "lo", Role: RoleTransform, Process: process, Inputs: []Port{stream("x", "x")},
			Outputs: []Port{stream("a", "a")}},
		NodeType[items]{ID: "box", Role: RoleTransform, Combine: combine, Inputs: []Port{repeat("v", "v"), optional},
			Outputs: []Port{stream("f", "f")}},
		NodeType[items]{ID: "pair", Role: RoleTransform, Combine: combine, Inputs: []Port{stream("v", "v"), stream("a", "a")},
			Outputs: []Port{stream("f", "f")}},
		NodeType[items]{ID: "vbox", Role: RoleTransform, Combine: combine, Inputs: []Port{repeat("v", "v")},
			Outputs: []Port{stream("v", "v")}},
		NodeType[items]{ID: "gen", Role: RoleTransform, Process: process, Outputs: []Port{stream("v", "v")}},
		NodeType[items]{ID: "obox", Role: RoleTransform, Combine: combine, Inputs: []Port{optionalV},
			Outputs: []Port{stream("v", "v")}},
		NodeType[items]{ID: "sink", Role: RoleSink, Consume: consume, Inputs: []Port{stream("f", "f")}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// joinChain returns the nodes s (src), r (re), b (box), k (sink) and the
// edges s -> r -> b.v_1, b -> k, followed by extra.
func joinChain(extra ...Edge) Graph {
	return Graph{
		Nodes: []Node{n("s", "src"), n("r", "re"), n("b", "box"), n("k", "sink")},
		Edges: append([]Edge{e("e0", "s", "x", "r", "x"), e("e1", "r", "v", "b", "v_1"), e("e2", "b", "f", "k", "f")},
			extra...),
	}
}

func TestValidateInstanceNames(t *testing.T) {
	r := joinRegistry(t)
	if ps := r.Validate(joinChain(e("e3", "r", "v", "b", "v_2"))); ps != nil {
		t.Fatalf("v_1 and v_2: expected no problems, got %v", ps)
	}
	for _, port := range []string{"v", "v_0", "v_01", "v_x", "a"} {
		t.Run(port, func(t *testing.T) {
			want := []Problem{{Pointer: "/edges/3", Msg: fmt.Sprintf("%q is not an input port of node %q", port, "b")}}
			if ps := r.Validate(joinChain(e("e3", "r", "v", "b", port))); !reflect.DeepEqual(ps, want) {
				t.Fatalf("got %v, want %v", ps, want)
			}
		})
	}
}

func TestValidateRequiredGroup(t *testing.T) {
	r := joinRegistry(t)
	if ps := r.Validate(joinChain()); ps != nil {
		t.Fatalf("no a_* wire: expected no problems, got %v", ps)
	}
	g := Graph{
		Nodes: []Node{n("s", "src"), n("l", "lo"), n("b", "box"), n("k", "sink")},
		Edges: []Edge{e("e0", "s", "x", "l", "x"), e("e1", "l", "a", "b", "a_1"), e("e2", "b", "f", "k", "f")},
	}
	want := []Problem{{Pointer: "/nodes/2", Msg: `stream input "v" is not connected`}}
	if ps := r.Validate(g); !reflect.DeepEqual(ps, want) {
		t.Fatalf("got %v, want %v", ps, want)
	}
}

func TestValidateInstanceOneWire(t *testing.T) {
	g := joinChain(e("e3", "r", "v", "b", "v_2"), e("e4", "r", "v", "b", "v_1"), e("e5", "r", "v", "b", "v_1"))
	want := []Problem{
		{Pointer: "/edges/4", Msg: `input "v_1" has more than one wire`},
		{Pointer: "/edges/5", Msg: `input "v_1" has more than one wire`},
	}
	if ps := joinRegistry(t).Validate(g); !reflect.DeepEqual(ps, want) {
		t.Fatalf("got %v, want %v", ps, want)
	}
}

// nodesOf returns the nodes of all that one of edges names, in the order of all.
func nodesOf(all []Node, edges []Edge) []Node {
	var out []Node
	for _, nd := range all {
		if slices.ContainsFunc(edges, func(ed Edge) bool { return ed.From.Node == nd.ID || ed.To.Node == nd.ID }) {
			out = append(out, nd)
		}
	}
	return out
}

func TestValidateJoinSources(t *testing.T) {
	// The graph of a case has the nodes its edges name, b always first.
	all := []Node{n("b", "box"), n("k", "sink"), n("s1", "src"), n("s2", "src"), n("r1", "re"), n("r2", "re"), n("l", "lo"),
		n("vb", "vbox")}
	out := e("eo", "b", "f", "k", "f")
	different := []Problem{{Pointer: "/nodes/0", Msg: "inputs come from different sources"}}
	cases := []struct {
		name  string
		edges []Edge
		want  []Problem
	}{
		{"one source per instance", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s2", "x", "r2", "x"),
			e("e2", "r1", "v", "b", "v_1"), e("e3", "r2", "v", "b", "v_2")}, different},
		{"a second source on one instance", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s1", "x", "r2", "x"),
			e("e2", "s2", "x", "r2", "x"), e("e3", "r1", "v", "b", "v_1"), e("e4", "r2", "v", "b", "v_2")}, different},
		{"a second source on another group", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s1", "x", "l", "x"),
			e("e2", "s2", "x", "l", "x"), e("e3", "r1", "v", "b", "v_1"), e("e4", "l", "a", "b", "a_1")}, different},
		{"merged sources reach every instance", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s2", "x", "r1", "x"),
			e("e2", "r1", "v", "b", "v_1"), e("e3", "r1", "v", "b", "v_2")}, nil},
		{"merged sources on two branches", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s2", "x", "r1", "x"),
			e("e2", "s1", "x", "l", "x"), e("e3", "s2", "x", "l", "x"),
			e("e4", "r1", "v", "b", "v_1"), e("e5", "l", "a", "b", "a_1")}, nil},
		{"a source missing two of three instances", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s1", "x", "r2", "x"),
			e("e2", "s2", "x", "l", "x"), e("e3", "s1", "x", "l", "x"),
			e("e4", "r1", "v", "b", "v_1"), e("e5", "r2", "v", "b", "v_2"), e("e6", "l", "a", "b", "a_1")}, different},
		{"nested joins", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "r1", "v", "vb", "v_1"),
			e("e2", "vb", "v", "b", "v_1"), e("e3", "r1", "v", "b", "v_2")}, nil},
		{"a nested join of another source", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s2", "x", "r2", "x"),
			e("e2", "r1", "v", "vb", "v_1"), e("e3", "vb", "v", "b", "v_1"), e("e4", "r2", "v", "b", "v_2")}, different},
	}
	r := joinRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			edges := slices.Concat(tc.edges, []Edge{out})
			g := Graph{Nodes: nodesOf(all, edges), Edges: edges}
			if ps := r.Validate(g); !reflect.DeepEqual(ps, tc.want) {
				t.Fatalf("got %v, want %v", ps, tc.want)
			}
		})
	}
}

func TestValidatePlainJoinInputs(t *testing.T) {
	// The graph of a case has the nodes its edges name, p always first.
	all := []Node{n("p", "pair"), n("k", "sink"), n("s1", "src"), n("s2", "src"), n("r1", "re"), n("r2", "re"), n("l", "lo")}
	out := e("eo", "p", "f", "k", "f")
	cases := []struct {
		name  string
		edges []Edge
		want  []Problem
	}{
		{"one source", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s1", "x", "l", "x"),
			e("e2", "r1", "v", "p", "v"), e("e3", "l", "a", "p", "a")}, nil},
		{"different sources", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s2", "x", "l", "x"),
			e("e2", "r1", "v", "p", "v"), e("e3", "l", "a", "p", "a")},
			[]Problem{{Pointer: "/nodes/0", Msg: "inputs come from different sources"}}},
		{"a second wire into a plain input", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s1", "x", "r2", "x"),
			e("e2", "s1", "x", "l", "x"), e("e3", "r1", "v", "p", "v"), e("e4", "r2", "v", "p", "v"),
			e("e5", "l", "a", "p", "a")},
			[]Problem{{Pointer: "/edges/4", Msg: `input "v" has more than one wire`}}},
		{"fan-in into a non-join input", []Edge{e("e0", "s1", "x", "r1", "x"), e("e1", "s2", "x", "r1", "x"),
			e("e2", "s1", "x", "l", "x"), e("e3", "s2", "x", "l", "x"),
			e("e4", "r1", "v", "p", "v"), e("e5", "l", "a", "p", "a")}, nil},
	}
	r := joinRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			edges := slices.Concat(tc.edges, []Edge{out})
			g := Graph{Nodes: nodesOf(all, edges), Edges: edges}
			if ps := r.Validate(g); !reflect.DeepEqual(ps, tc.want) {
				t.Fatalf("got %v, want %v", ps, tc.want)
			}
		})
	}
}

// A join behind a node with an unwired stream input gets the "not connected"
// problem of that node only: no source reaches the input it feeds, and that
// node's problem explains why, so that input does not count in the
// same-source rule.
func TestValidateJoinBehindUnwiredInput(t *testing.T) {
	g := joinChain(e("e3", "r2", "v", "b", "v_2"))
	g.Nodes = append(g.Nodes, n("r2", "re"))
	want := []Problem{{Pointer: "/nodes/4", Msg: `stream input "x" is not connected`}}
	if ps := joinRegistry(t).Validate(g); !reflect.DeepEqual(ps, want) {
		t.Fatalf("got %v, want %v", ps, want)
	}
}

// A wired input that no source reaches still counts in the same-source rule
// when no unwired required stream input upstream of it is reported: nothing
// else explains why its items never come.
func TestValidateJoinBehindNodeWithoutSource(t *testing.T) {
	for _, typ := range []string{"gen", "obox"} {
		t.Run(typ, func(t *testing.T) {
			g := joinChain(e("e3", "u", "v", "b", "v_2"))
			g.Nodes = append(g.Nodes, n("u", typ))
			want := []Problem{{Pointer: "/nodes/2", Msg: "inputs come from different sources"}}
			if ps := joinRegistry(t).Validate(g); !reflect.DeepEqual(ps, want) {
				t.Fatalf("got %v, want %v", ps, want)
			}
		})
	}
}

func TestValidateFreeGroupTypeMatch(t *testing.T) {
	want := []Problem{{Pointer: "/edges/3", Msg: "cannot connect x to v"}}
	if ps := joinRegistry(t).Validate(joinChain(e("e3", "s", "x", "b", "v_2"))); !reflect.DeepEqual(ps, want) {
		t.Fatalf("got %v, want %v", ps, want)
	}
}

// A setting named like an optional repeatable input is not shadowed by it: a
// wire ending at the group's own name does not exempt the setting from its
// checks.
func TestValidateRepeatableInputShadowsNoSetting(t *testing.T) {
	optional := repeat("a", "a")
	optional.Optional = true
	r, err := NewRegistry(
		NodeType[items]{ID: "src", Role: RoleSource, Emit: emit, Outputs: []Port{stream("x", "x")}},
		NodeType[items]{ID: "lo", Role: RoleTransform, Process: process, Inputs: []Port{stream("x", "x")},
			Outputs: []Port{stream("a", "a")}},
		NodeType[items]{ID: "box", Role: RoleTransform, Combine: combine, Inputs: []Port{repeat("v", "x"), optional},
			Outputs: []Port{stream("f", "x")}, Settings: []Setting{{Name: "a", Kind: KindText, Required: true}}},
		NodeType[items]{ID: "sink", Role: RoleSink, Consume: consume, Inputs: []Port{stream("x", "x")}},
	)
	if err != nil {
		t.Fatal(err)
	}
	g := Graph{
		Nodes: []Node{n("s", "src"), n("l", "lo"), n("b", "box"), n("k", "sink")},
		Edges: []Edge{e("e0", "s", "x", "l", "x"), e("e1", "s", "x", "b", "v_1"), e("e2", "b", "f", "k", "x"),
			e("e3", "l", "a", "b", "a")},
	}
	got := r.Validate(g)
	want := Problem{Pointer: "/nodes/2/settings/a", Msg: `setting "a" is required`}
	if !slices.Contains(got, want) {
		t.Fatalf("got %v, want it to contain %v", got, want)
	}
}

// typeFromRegistry returns a source "src" with an output "x" of type a, the
// type "merge" (see mergeType) and a sink "sinkB" with an input "in" of type b.
func typeFromRegistry(t *testing.T) *Registry[items] {
	t.Helper()
	r, err := NewRegistry(
		NodeType[items]{ID: "src", Role: RoleSource, Emit: emit, Outputs: []Port{stream("x", "a")}},
		mergeType(),
		NodeType[items]{ID: "sinkB", Role: RoleSink, Consume: consume, Inputs: []Port{stream("in", "b")}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// typeFromChain returns src → merge → sinkB with the merge's "kind" setting
// set to kind (left out when nil).
func typeFromChain(kind any) Graph {
	settings := map[string]any{}
	if kind != nil {
		settings["kind"] = kind
	}
	return Graph{
		Nodes: []Node{n("s", "src"), nodeWith("m", "merge", settings, nil), n("k", "sinkB")},
		Edges: []Edge{e("e0", "s", "x", "m", "in"), e("e1", "m", "out", "k", "in")},
	}
}

// edgeProblems returns the problems of ps on an edge; a broken edge also
// leaves its ports unwired, which the tests below do not look at.
func edgeProblems(ps []Problem) []Problem {
	var out []Problem
	for _, p := range ps {
		if strings.HasPrefix(p.Pointer, "/edges/") {
			out = append(out, p)
		}
	}
	return out
}

func TestTypeFromFollowsSetting(t *testing.T) {
	cases := []struct {
		kind string
		want []Problem
	}{
		{"b", []Problem{{Pointer: "/edges/0", Msg: "cannot connect a to b"}}},
		{"a", []Problem{{Pointer: "/edges/1", Msg: "cannot connect a to b"}}},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			if ps := edgeProblems(typeFromRegistry(t).Validate(typeFromChain(tc.kind))); !reflect.DeepEqual(ps, tc.want) {
				t.Fatalf("got %v, want %v", ps, tc.want)
			}
		})
	}
}

func TestTypeFromInvalidValueUsesDefault(t *testing.T) {
	ps := typeFromRegistry(t).Validate(typeFromChain("file"))
	if !slices.Contains(pointers(ps), "/nodes/1/settings/kind") {
		t.Errorf("got %v, want a problem on /nodes/1/settings/kind", ps)
	}
	// The ports take the default type a: src → merge fits, merge → sinkB does not.
	want := []Problem{{Pointer: "/edges/1", Msg: "cannot connect a to b"}}
	if got := edgeProblems(ps); !reflect.DeepEqual(got, want) {
		t.Fatalf("edge problems %v, want %v", got, want)
	}
}

func TestPortType(t *testing.T) {
	m := mergeType()
	in := m.Inputs[0]
	cases := []struct {
		name     string
		settings map[string]any
		p        Port
		want     string
	}{
		{"no typeFrom", map[string]any{"kind": "b"}, stream("in", "z"), "z"},
		{"stored option", map[string]any{"kind": "b"}, in, "b"},
		{"unknown value", map[string]any{"kind": "file"}, in, "a"},
		{"not a string", map[string]any{"kind": 3}, in, "a"},
		{"missing value", nil, in, "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PortType(m, Node{Type: "merge", Settings: tc.settings}, tc.p); got != tc.want {
				t.Fatalf("PortType = %q, want %q", got, tc.want)
			}
		})
	}
}
