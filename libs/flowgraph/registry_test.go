package flowgraph

import (
	"context"
	"slices"
	"strings"
	"testing"
)

type items = []string

func emit(context.Context, NodeContext) ([]Emitted[items], error) { return nil, nil }
func process(_ context.Context, _ NodeContext, i items) (items, string, error) {
	return i, "", nil
}
func consume(context.Context, NodeContext, items) error { return nil }
func stream(name, typ string) Port                      { return Port{Name: name, Type: typ, Stream: true} }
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
				{Name: "multi", Kind: KindMultiSelect, Options: []string{"a", "b"}},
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
		"value output on source": {{ID: "a", Role: RoleSource, Emit: emit,
			Outputs: []Port{{Name: "v", Type: "text"}}}},
		"bad value input type": {{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{{Name: "v", Type: "file"}}}},
		"bad value output type": {{ID: "a", Role: RoleProperty,
			Outputs: []Port{{Name: "v", Type: "file"}}}},
	}
	for name, typ := range errorPortCases() {
		cases[name] = []NodeType[items]{typ.typ}
	}
	for name, typ := range joinCases() {
		cases[name] = []NodeType[items]{typ.typ}
	}
	for name, typ := range portNameCases() {
		cases[name] = []NodeType[items]{typ.typ}
	}
	for name, typ := range typeFromCases() {
		cases[name] = []NodeType[items]{typ.typ}
	}
	for name, types := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewRegistry(types...); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

// errorPortCases returns node types that misuse error outputs, with the text
// the registry's error must contain.
func errorPortCases() map[string]struct {
	typ  NodeType[items]
	want string
} {
	const notStream, noDefault = "only a stream output can be an error output", "no stream output that is not an error output"
	return map[string]struct {
		typ  NodeType[items]
		want string
	}{
		"error flag on a stream input": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{{Name: "a", Type: "x", Stream: true, Error: true}}}, notStream},
		"error flag on a value input": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{stream("in", "x"), {Name: "v", Type: "text", Error: true}}}, notStream},
		"error flag on a property output": {NodeType[items]{ID: "a", Role: RoleProperty,
			Outputs: []Port{{Name: "v", Type: "text", Error: true}}}, notStream},
		"source with only an error output": {NodeType[items]{ID: "a", Role: RoleSource, Emit: emit,
			Outputs: []Port{{Name: "bad", Type: "x", Stream: true, Error: true}}}, noDefault},
		"transform without a stream output": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Inputs: []Port{stream("in", "x")}}, noDefault},
	}
}

func TestRegistryErrorPortMessages(t *testing.T) {
	for name, tc := range errorPortCases() {
		t.Run(name, func(t *testing.T) {
			_, err := NewRegistry(tc.typ)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// portNameCases returns node types that repeat a port name among their inputs
// or among their outputs, with the text the registry's error must contain.
func portNameCases() map[string]struct {
	typ  NodeType[items]
	want string
} {
	return map[string]struct {
		typ  NodeType[items]
		want string
	}{
		"two value inputs of one name": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{stream("in", "x"), {Name: "v", Type: "text"}, {Name: "v", Type: "number"}}}, `input "v" is repeated`},
		"a stream and a value input of one name": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{stream("in", "x"), {Name: "in", Type: "text"}}}, `input "in" is repeated`},
		"two stream outputs of one name": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Inputs: []Port{stream("in", "x")}, Outputs: []Port{stream("out", "x"), stream("out", "y")}}, `output "out" is repeated`},
		"an output and an error output of one name": {NodeType[items]{ID: "a", Role: RoleSource, Emit: emit,
			Outputs: []Port{stream("out", "x"), {Name: "out", Type: "x", Stream: true, Error: true}}}, `output "out" is repeated`},
	}
}

func TestRegistryPortNameMessages(t *testing.T) {
	for name, tc := range portNameCases() {
		t.Run(name, func(t *testing.T) {
			_, err := NewRegistry(tc.typ)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// typed returns a stream port whose type comes from the setting "kind".
func typed(name, typ string) Port {
	return Port{Name: name, Type: typ, Stream: true, TypeFrom: "kind"}
}

// mergeType returns a transform whose stream input "in" and output "out" take
// their type from the select setting "kind" (options a and b, default a).
func mergeType() NodeType[items] {
	return NodeType[items]{ID: "merge", Role: RoleTransform, Process: process,
		Inputs: []Port{typed("in", "a")}, Outputs: []Port{typed("out", "a")},
		Settings: []Setting{{Name: "kind", Kind: KindSelect, Options: []string{"a", "b"}, Default: "a"}}}
}

// typeFromCases returns node types that misuse Port.TypeFrom, with the text the
// registry's error must contain.
func typeFromCases() map[string]struct {
	typ  NodeType[items]
	want string
} {
	with := func(change func(*NodeType[items])) NodeType[items] {
		t := mergeType()
		change(&t)
		return t
	}
	return map[string]struct {
		typ  NodeType[items]
		want string
	}{
		"typeFrom names a missing setting": {with(func(t *NodeType[items]) { t.Inputs[0].TypeFrom = "nope" }),
			`typeFrom names "nope", which is not a setting of the type`},
		"typeFrom names a text setting": {with(func(t *NodeType[items]) {
			t.Settings[0] = Setting{Name: "kind", Kind: KindText, Default: "a"}
		}), `typeFrom names "kind", a text setting, not a select`},
		"typeFrom names a select without a default": {with(func(t *NodeType[items]) { t.Settings[0].Default = nil }),
			`typeFrom names "kind", which has no default`},
		"port type differs from the default": {with(func(t *NodeType[items]) { t.Inputs[0].Type = "b" }),
			`port "in" has type "b", but its typeFrom default is "a"`},
		"typeFrom names a select with a show-when": {with(func(t *NodeType[items]) {
			t.Settings = append(t.Settings, Setting{Name: "mode", Kind: KindSelect, Options: []string{"x"}})
			t.Settings[0].ShowWhen = &ShowWhen{Setting: "mode", Values: []string{"x"}}
		}), `typeFrom names "kind", which has a show-when rule`},
		"typeFrom on a value port": {with(func(t *NodeType[items]) {
			t.Inputs = append(t.Inputs, Port{Name: "v", Type: "text", TypeFrom: "kind"})
		}), `typeFrom on value port "v": only stream ports may take their type from a setting`},
		"typeFrom names a shadowed select": {with(func(t *NodeType[items]) {
			t.Inputs = append(t.Inputs, Port{Name: "kind", Type: "text", Optional: true})
		}), `typeFrom names "kind", which an optional input shadows`},
	}
}

func TestRegistryTypeFromMessages(t *testing.T) {
	for name, tc := range typeFromCases() {
		t.Run(name, func(t *testing.T) {
			_, err := NewRegistry(tc.typ)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRegistryAcceptsTypeFrom(t *testing.T) {
	if _, err := NewRegistry(mergeType()); err != nil {
		t.Fatal(err)
	}
}

// An input and an output may share a name: an edge names the side of each end.
func TestRegistryAcceptsInputAndOutputOfOneName(t *testing.T) {
	_, err := NewRegistry(NodeType[items]{ID: "t", Role: RoleTransform, Process: process,
		Inputs: []Port{stream("x", "x")}, Outputs: []Port{stream("x", "x")}})
	if err != nil {
		t.Fatal(err)
	}
}

func combine(_ context.Context, _ NodeContext, in map[string]items) (items, string, error) {
	var out items
	for _, i := range in {
		out = append(out, i...)
	}
	return out, "", nil
}

func repeat(name, typ string) Port { return Port{Name: name, Type: typ, Stream: true, Repeat: true} }

// fanIn is a repeatable stream input whose instances form one fan-in.
func fanIn(name, typ string) Port {
	p := repeat(name, typ)
	p.FanIn = true
	return p
}

// TestFanInGroupIsNoJoin registers a transform whose only stream input is a
// fan-in group: it sets Process, not Combine, and is no join.
func TestFanInGroupIsNoJoin(t *testing.T) {
	merge := NodeType[items]{ID: "merge", Role: RoleTransform, Process: process,
		Inputs: []Port{fanIn("in", "x")}, Outputs: []Port{stream("out", "x")}}
	if _, err := NewRegistry(merge); err != nil {
		t.Fatal(err)
	}
	if IsJoin(merge) {
		t.Error("a fan-in group made the node a join")
	}
}

// joinCases returns node types that misuse repeatable inputs or Combine, with
// the text the registry's error must contain.
func joinCases() map[string]struct {
	typ  NodeType[items]
	want string
} {
	const onlyStream, onlyTransform = "only a stream input can repeat", "only a transform's stream input can repeat"
	const needsCombine, onlyJoin, mismatch = "needs Combine", "Combine is only for a join", "do not match role"
	out := []Port{stream("out", "x")}
	join := func(in ...Port) NodeType[items] {
		return NodeType[items]{ID: "a", Role: RoleTransform, Combine: combine, Inputs: in, Outputs: out}
	}
	return map[string]struct {
		typ  NodeType[items]
		want string
	}{
		"repeatable stream output": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Inputs: []Port{stream("in", "x")}, Outputs: []Port{repeat("out", "x")}}, `output "out": ` + onlyStream},
		"repeatable value output": {NodeType[items]{ID: "a", Role: RoleProperty,
			Outputs: []Port{{Name: "v", Type: "text", Repeat: true}}}, `output "v": ` + onlyStream},
		"repeatable value input": {join(repeat("p", "x"), Port{Name: "v", Type: "text", Repeat: true}),
			`input "v": ` + onlyStream},
		"repeatable input on a sink": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{repeat("p", "x")}}, `input "p": ` + onlyTransform},
		"repeatable input on a source": {NodeType[items]{ID: "a", Role: RoleSource, Emit: emit,
			Inputs: []Port{repeat("p", "x")}, Outputs: out}, `input "p": ` + onlyTransform},
		"plain input named like an instance":      {join(repeat("p", "x"), stream("p_1", "x")), `input "p_1" shadows an instance of "p"`},
		"repeatable input named like an instance": {join(repeat("p", "x"), repeat("p_2", "x")), `input "p_2" shadows an instance of "p"`},
		"value input named like an instance": {join(repeat("p", "x"), Port{Name: "p_12", Type: "text"}),
			`input "p_12" shadows an instance of "p"`},
		"repeatable join with process": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Inputs: []Port{repeat("p", "x")}, Outputs: out}, needsCombine},
		"two stream inputs with process": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Inputs: []Port{stream("a", "x"), stream("b", "x")}, Outputs: out}, needsCombine},
		"join without functions": {NodeType[items]{ID: "a", Role: RoleTransform,
			Inputs: []Port{repeat("p", "x")}, Outputs: out}, needsCombine},
		"combine on a plain transform": {NodeType[items]{ID: "a", Role: RoleTransform, Combine: combine,
			Inputs: []Port{stream("in", "x")}, Outputs: out}, onlyJoin},
		"combine on a source": {NodeType[items]{ID: "a", Role: RoleSource, Emit: emit, Combine: combine,
			Outputs: out}, onlyJoin},
		"combine on a sink": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume, Combine: combine,
			Inputs: []Port{stream("in", "x")}}, onlyJoin},
		"combine on a property": {NodeType[items]{ID: "a", Role: RoleProperty, Combine: combine}, onlyJoin},
		"fan-in on a plain input": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Inputs: []Port{{Name: "in", Type: "x", Stream: true, FanIn: true}}, Outputs: out},
			`input "in": only a repeatable stream input can be a fan-in`},
		"fan-in beside another stream input": {join(fanIn("p", "x"), stream("q", "x")),
			`input "p": a fan-in group must be the node's only stream input`},
		"fan-in with combine": {NodeType[items]{ID: "a", Role: RoleTransform, Combine: combine,
			Inputs: []Port{fanIn("p", "x")}, Outputs: out}, onlyJoin},
		"join with process and combine": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process, Combine: combine,
			Inputs: []Port{repeat("p", "x")}, Outputs: out}, mismatch},
		"plain transform with process and combine": {NodeType[items]{ID: "a", Role: RoleTransform, Process: process,
			Combine: combine, Inputs: []Port{stream("in", "x")}, Outputs: out}, mismatch},
		"two stream inputs on a sink": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs: []Port{stream("a", "x"), stream("b", "x")}}, "more than one stream input"},
		"two stream inputs on a source": {NodeType[items]{ID: "a", Role: RoleSource, Emit: emit,
			Inputs: []Port{stream("a", "x"), stream("b", "x")}, Outputs: out}, "more than one stream input"},
		"optional plain stream input on a join": {join(repeat("p", "x"), Port{Name: "s", Type: "x", Stream: true, Optional: true}),
			`stream input "s" cannot be optional`},
	}
}

func TestRegistryJoinMessages(t *testing.T) {
	for name, tc := range joinCases() {
		t.Run(name, func(t *testing.T) {
			_, err := NewRegistry(tc.typ)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRegistryAcceptsJoins(t *testing.T) {
	optional := func(p Port) Port { p.Optional = true; return p }
	_, err := NewRegistry(
		// A required group and two optional ones; the setting named like the
		// optional group "b" is not shadowed by it, so it may have a show-when.
		NodeType[items]{ID: "box", Role: RoleTransform, Combine: combine,
			Inputs:  []Port{repeat("a", "x"), optional(repeat("b", "y")), optional(repeat("c", "z")), {Name: "v", Type: "text"}},
			Outputs: []Port{stream("out", "f")},
			Settings: []Setting{{Name: "m", Kind: KindSelect, Options: []string{"x"}},
				{Name: "b", Kind: KindText, ShowWhen: &ShowWhen{Setting: "m", Values: []string{"x"}}}}},
		NodeType[items]{ID: "pair", Role: RoleTransform, Combine: combine,
			Inputs: []Port{stream("l", "x"), stream("r", "x")}, Outputs: []Port{stream("out", "x")}},
		// A plain input named like an instance of a group it does not belong to.
		NodeType[items]{ID: "near", Role: RoleTransform, Combine: combine,
			Inputs: []Port{repeat("a", "x"), stream("b_1", "x")}, Outputs: []Port{stream("out", "x")}},
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRegistryAcceptsSeveralOutputs(t *testing.T) {
	bad := Port{Name: "bad", Type: "x", Stream: true, Error: true}
	_, err := NewRegistry(
		NodeType[items]{ID: "t", Role: RoleTransform, Process: process,
			Inputs: []Port{stream("in", "x")}, Outputs: []Port{stream("a", "x"), stream("b", "x"), bad}},
		NodeType[items]{ID: "s", Role: RoleSource, Emit: emit, Outputs: []Port{bad, stream("main", "x")}},
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRegistryRejectsOptional(t *testing.T) {
	cases := map[string]struct {
		typ  NodeType[items]
		want string
	}{
		"value output": {NodeType[items]{ID: "a", Role: RoleProperty,
			Outputs: []Port{{Name: "v", Type: "text", Optional: true}}},
			`output "v" cannot be optional`},
		"stream output": {NodeType[items]{ID: "a", Role: RoleSource, Emit: emit,
			Outputs: []Port{{Name: "x", Type: "x", Stream: true, Optional: true}}},
			`output "x" cannot be optional`},
		"stream input": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs:   []Port{{Name: "x", Type: "x", Stream: true, Optional: true}},
			Settings: []Setting{{Name: "x", Kind: KindText}}},
			`stream input "x" cannot be optional`},
		"input without its setting": {NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
			Inputs:   []Port{stream("x", "x"), {Name: "v", Type: "text", Optional: true}},
			Settings: []Setting{{Name: "w", Kind: KindText}}},
			`optional input "v" has no setting of the same name`},
		"list input over a text setting":   {optionalSink("list", Setting{Kind: KindText}), "type list cannot shadow a text setting"},
		"text input over a list setting":   {optionalSink("text", Setting{Kind: KindTextList}), "type text cannot shadow a textList setting"},
		"number input over a text setting": {optionalSink("number", Setting{Kind: KindText}), "type number cannot shadow a text setting"},
		"path input over a select setting": {optionalSink("path", Setting{Kind: KindSelect, Options: []string{"a"}}),
			"type path cannot shadow a select setting"},
		"bool input over a value setting": {optionalSink("bool", Setting{Kind: KindValue}), "type bool cannot shadow a value setting"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewRegistry(tc.typ)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// optionalSink returns a sink with an optional value input "v" of type typ
// over the setting s, renamed to "v".
func optionalSink(typ string, s Setting) NodeType[items] {
	s.Name = "v"
	return NodeType[items]{ID: "a", Role: RoleSink, Consume: consume,
		Inputs:   []Port{stream("x", "x"), {Name: "v", Type: typ, Optional: true}},
		Settings: []Setting{s}}
}

func TestRegistryAcceptsOptionalInputs(t *testing.T) {
	cases := []struct {
		typ string
		s   Setting
	}{
		{"text", Setting{Kind: KindText}},
		{"text", Setting{Kind: KindSelect, Options: []string{"a"}}},
		{"path", Setting{Kind: KindPath}},
		{"number", Setting{Kind: KindNumber}},
		{"bool", Setting{Kind: KindBool}},
		{"list", Setting{Kind: KindTextList}},
		{"list", Setting{Kind: KindMultiSelect, Options: []string{"a"}}},
	}
	for _, tc := range cases {
		t.Run(tc.typ+" over "+string(tc.s.Kind), func(t *testing.T) {
			if _, err := NewRegistry(optionalSink(tc.typ, tc.s)); err != nil {
				t.Fatal(err)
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
	nt := PropertyNodeType[items]("property", "Property", Number)
	if nt.Role != RoleProperty || len(nt.Inputs) != 0 || len(nt.Outputs) != 1 {
		t.Fatalf("bad shape: %+v", nt)
	}
	if o := nt.Outputs[0]; o.Name != "value" || o.Type != "number" || o.Stream {
		t.Fatalf("bad output: %+v", o)
	}
	if len(nt.Settings) != 4 || nt.Settings[0].Name != "name" || !nt.Settings[0].Required ||
		nt.Settings[1].Name != PropertyTypeSetting || nt.Settings[1].Kind != KindSelect || nt.Settings[1].Default != "number" ||
		nt.Settings[2].Name != PropertyOptionsSetting || nt.Settings[2].Kind != KindTextList || nt.Settings[2].Required ||
		nt.Settings[3].Name != "default" || nt.Settings[3].Kind != KindValue || nt.Settings[3].Required {
		t.Fatalf("bad settings: %+v", nt.Settings)
	}
	if want := []string{"text", "number", "bool", "path", "list"}; !slices.Equal(nt.Settings[1].Options, want) {
		t.Fatalf("type options = %v, want %v", nt.Settings[1].Options, want)
	}
}

func TestPropertyType(t *testing.T) {
	nt := PropertyNodeType[items]("property", "Property", Path)
	cases := map[string]struct {
		settings map[string]any
		want     ValueType
	}{
		"setting wins":         {map[string]any{"type": "bool"}, Bool},
		"list":                 {map[string]any{"type": "list"}, List},
		"unset uses default":   {nil, Path},
		"invalid uses default": {map[string]any{"type": "file"}, Path},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := propertyType(nt, Node{Settings: tc.settings}); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
	custom := NodeType[items]{Role: RoleProperty, Outputs: []Port{{Name: "v", Type: "number"}}}
	if got := propertyType(custom, Node{}); got != Number {
		t.Fatalf("custom property: got %s", got)
	}
	if got := propertyType(NodeType[items]{Role: RoleProperty}, Node{}); got != Text {
		t.Fatalf("bare property: got %s", got)
	}
}

func TestRegistryPropertyType(t *testing.T) {
	r := testRegistry(t)
	if vt, ok := r.PropertyType(Node{Type: "prop.path", Settings: map[string]any{"type": "number"}}); !ok || vt != Number {
		t.Fatalf("typed property: got %s %t", vt, ok)
	}
	if vt, ok := r.PropertyType(Node{Type: "prop.path", Settings: map[string]any{"type": "list"}}); !ok || vt != List {
		t.Fatalf("list property: got %s %t", vt, ok)
	}
	if vt, ok := r.PropertyType(Node{Type: "prop.path"}); !ok || vt != Path {
		t.Fatalf("untyped property: got %s %t", vt, ok)
	}
	for _, typ := range []string{"src", "nope"} {
		if _, ok := r.PropertyType(Node{Type: typ}); ok {
			t.Fatalf("%s: reported as a property", typ)
		}
	}
}

func ptr(f float64) *float64 { return &f }

// ruleSettings returns a select "mode" (x, y; default x; only x labelled) and
// a number "n" (1 to 10, whole, default 5, with a help text) shown only while
// mode is x; required sets n's Required.
func ruleSettings(required bool) []Setting {
	return []Setting{
		{Name: "mode", Kind: KindSelect, Options: []string{"x", "y"}, OptionLabels: map[string]string{"x": "Mode X"},
			Default: "x"},
		{Name: "n", Kind: KindNumber, Min: ptr(1), Max: ptr(10), Integer: true, Default: 5, Required: required,
			ShowWhen: &ShowWhen{Setting: "mode", Values: []string{"x"}}, Help: "From 1 to 10."},
	}
}

func TestRegistryRejectsBadSettingRules(t *testing.T) {
	sel := func(name string, opts ...string) Setting { return Setting{Name: name, Kind: KindSelect, Options: opts} }
	when := func(setting string, values ...string) *ShowWhen { return &ShowWhen{Setting: setting, Values: values} }
	// Every case breaks a rule of setting "a"; reason is what the error says
	// is wrong with it.
	cases := map[string]struct {
		settings []Setting
		inputs   []Port
		reason   string
	}{
		"min on text": {[]Setting{{Name: "a", Kind: KindText, Min: ptr(1)}}, nil,
			"apply only to a number setting, not text"},
		"max on bool": {[]Setting{{Name: "a", Kind: KindBool, Max: ptr(1)}}, nil,
			"apply only to a number setting, not bool"},
		"integer on select": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x"}, Integer: true}}, nil,
			"apply only to a number setting, not select"},
		"min above max": {[]Setting{{Name: "a", Kind: KindNumber, Min: ptr(5), Max: ptr(1)}}, nil,
			"min 5 is above max 1"},
		"default out of range": {[]Setting{{Name: "a", Kind: KindNumber, Max: ptr(10), Default: 11}}, nil,
			"default: must be at most 10, got 11"},
		"default below min": {[]Setting{{Name: "a", Kind: KindNumber, Min: ptr(1), Default: 0.5}}, nil,
			"default: must be at least 1, got 0.5"},
		"fractional default on integer": {[]Setting{{Name: "a", Kind: KindNumber, Integer: true, Default: 1.5}}, nil,
			"default: must be a whole number, got 1.5"},
		"default not a number": {[]Setting{{Name: "a", Kind: KindNumber, Default: "5"}}, nil,
			"default: expected a number"},
		"showWhen missing setting": {[]Setting{{Name: "a", Kind: KindText, ShowWhen: when("nope", "x")}}, nil,
			`show-when names "nope", which is not a setting of the type`},
		"showWhen on non-select": {[]Setting{{Name: "m", Kind: KindText}, {Name: "a", Kind: KindText, ShowWhen: when("m", "x")}},
			nil, `show-when names "m", a text setting, not a select`},
		"showWhen on itself": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x"}, ShowWhen: when("a", "x")}},
			nil, "show-when names the setting itself"},
		"showWhen without values": {[]Setting{sel("m", "x"), {Name: "a", Kind: KindText, ShowWhen: when("m")}}, nil,
			"show-when lists no value"},
		"showWhen value not an option": {[]Setting{sel("m", "x"), {Name: "a", Kind: KindText, ShowWhen: when("m", "y")}},
			nil, `show-when value "y" is not an option of "m"`},
		"showWhen on a dependent setting": {[]Setting{sel("m", "x"), {Name: "b", Kind: KindSelect, Options: []string{"z"},
			ShowWhen: when("m", "x")}, {Name: "a", Kind: KindText, ShowWhen: when("b", "z")}}, nil,
			`show-when names "b", which has a show-when rule of its own`},
		"showWhen on shadowed setting": {[]Setting{sel("m", "x"), {Name: "a", Kind: KindNumber, ShowWhen: when("m", "x")}},
			[]Port{{Name: "a", Type: "number", Optional: true}}, "an optional input shadows it"},
		"showWhen on shadowed controller": {[]Setting{sel("m", "x"), {Name: "a", Kind: KindNumber, ShowWhen: when("m", "x")}},
			[]Port{{Name: "m", Type: "text", Optional: true}}, `show-when names "m", which an optional input shadows`},
		"labels on text": {[]Setting{{Name: "a", Kind: KindText, OptionLabels: map[string]string{"x": "X"}}}, nil,
			"option labels apply only to a select setting, not text"},
		"labels on multiSelect": {[]Setting{{Name: "a", Kind: KindMultiSelect, Options: []string{"x"},
			OptionLabels: map[string]string{"x": "X"}}}, nil,
			"option labels apply only to a select setting, not multiSelect"},
		"label for a non-option": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x"},
			OptionLabels: map[string]string{"y": "Y"}}}, nil, `option label for "y", which is not an option`},
		"blank label": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x"},
			OptionLabels: map[string]string{"x": " "}}}, nil, `option "x" has a blank label`},
		"two labels alike": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x", "y"},
			OptionLabels: map[string]string{"x": "Same", "y": "Same"}}}, nil, `options "x" and "y" both show as "Same"`},
		"two labels alike but for spaces": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x", "y"},
			OptionLabels: map[string]string{"x": "Same", "y": " Same "}}}, nil, `options "x" and "y" both show as "Same"`},
		"label like an unlabelled option": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x", "y"},
			OptionLabels: map[string]string{"x": "y"}}}, nil, `options "x" and "y" both show as "y"`},
		"repeated option": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x", "x"}}}, nil,
			`option "x" is repeated`},
		"repeated labelled option": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x", "x"},
			OptionLabels: map[string]string{"x": "X"}}}, nil, `option "x" is repeated`},
		"repeated multiSelect option": {[]Setting{{Name: "a", Kind: KindMultiSelect, Options: []string{"x", "y", "x"}}},
			nil, `option "x" is repeated`},
		"unlabelled options alike but for spaces": {[]Setting{{Name: "a", Kind: KindSelect, Options: []string{"x", " x"}}},
			nil, `options "x" and " x" both show as "x"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			typ := NodeType[items]{ID: "t", Role: RoleSink, Consume: consume,
				Inputs: append([]Port{stream("x", "x")}, tc.inputs...), Settings: tc.settings}
			_, err := NewRegistry(typ)
			if err == nil {
				t.Fatal("registered, want an error")
			}
			for _, want := range []string{`node type "t"`, `setting "a"`, tc.reason} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestRegistryAcceptsSettingRules(t *testing.T) {
	typ := NodeType[items]{ID: "t", Role: RoleSink, Consume: consume, Inputs: []Port{stream("x", "x")},
		Settings: append(ruleSettings(true), Setting{Name: "f", Kind: KindNumber, Min: ptr(0.5), Default: 0.5})}
	if _, err := NewRegistry(typ); err != nil {
		t.Fatal(err)
	}
}

func TestSettingActive(t *testing.T) {
	typ := NodeType[items]{Settings: ruleSettings(false)}
	n := typ.Settings[1]
	cases := map[string]struct {
		settings map[string]any
		want     bool
	}{
		"listed value":         {map[string]any{"mode": "x"}, true},
		"other value":          {map[string]any{"mode": "y"}, false},
		"controller default":   {nil, true},
		"nil uses the default": {map[string]any{"mode": nil}, true},
		"not an option":        {map[string]any{"mode": "zzz"}, false},
		"not text":             {map[string]any{"mode": 1}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := SettingActive(typ, tc.settings, n); got != tc.want {
				t.Fatalf("active = %t, want %t", got, tc.want)
			}
		})
	}
	if !SettingActive(typ, map[string]any{"mode": "y"}, typ.Settings[0]) {
		t.Fatal("a setting without ShowWhen is always active")
	}
	// The registry refuses a listed value that is not an option; checked here
	// on an unregistered type, the value must still be an option.
	n.ShowWhen = &ShowWhen{Setting: "mode", Values: []string{"x", "w"}}
	if SettingActive(typ, map[string]any{"mode": "w"}, n) {
		t.Fatal("a controller value that is not an option made the setting active")
	}
}
