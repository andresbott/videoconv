package flowgraph

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type thing struct {
	Name string
	Tags []string
}

func (t thing) String() string { return strings.Join(append([]string{t.Name}, t.Tags...), ".") }

// rig builds a registry whose nodes record what they do.
type rig struct {
	sunk   []string
	called []string
	values map[string]map[string]any
	// failOn makes the transform with this node id fail for the item with this name.
	failOn  [2]string
	cancel  context.CancelFunc
	cancels string // node id whose Process cancels the context
}

func (r *rig) registry(t *testing.T) *Registry[thing] {
	t.Helper()
	tag := func(nc NodeContext, it thing) (thing, string, error) {
		r.called = append(r.called, nc.NodeID)
		if r.failOn[0] == nc.NodeID && r.failOn[1] == it.Name {
			return it, "", errors.New("boom")
		}
		if r.cancels == nc.NodeID {
			r.cancel()
		}
		return thing{Name: it.Name, Tags: append(slices.Clone(it.Tags), nc.NodeID)}, "", nil
	}
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")},
			Emit: func(_ context.Context, nc NodeContext) ([]Emitted[thing], error) {
				r.called = append(r.called, nc.NodeID)
				if nc.NodeID == "bad" {
					return nil, errors.New("no emit")
				}
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}}}, nil
			}},
		NodeType[thing]{ID: "step", Role: RoleTransform, Inputs: []Port{stream("x", "x")}, Outputs: []Port{stream("x", "x")},
			Process: func(_ context.Context, nc NodeContext, it thing) (thing, string, error) { return tag(nc, it) }},
		NodeType[thing]{ID: "sink", Role: RoleSink,
			Inputs:   []Port{stream("x", "x"), {Name: "dir", Type: "path"}, {Name: "n", Type: "number"}},
			Settings: []Setting{{Name: "mode", Kind: KindText, Default: "fast"}},
			Consume: func(_ context.Context, nc NodeContext, it thing) error {
				r.sunk = append(r.sunk, it.String())
				if r.values == nil {
					r.values = map[string]map[string]any{}
				}
				r.values[nc.NodeID] = maps.Clone(nc.Values)
				if r.values[nc.NodeID] == nil {
					r.values[nc.NodeID] = map[string]any{}
				}
				r.values[nc.NodeID]["mode"] = nc.Settings["mode"]
				return nil
			}},
		PropertyNodeType[thing]("prop.path", "Folder", Path),
		PropertyNodeType[thing]("prop.number", "Number", Number),
	)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func sinkNode(id string) Node {
	return nodeWith(id, "sink", nil, map[string]any{"dir": "/out", "n": 1})
}

func sw(id, from, to string) Edge { return e(id, from, "x", to, "x") }

// exampleGraph is the fan-out example: src -> hi,lo; hi -> mp4,mkv; lo -> mp4b,mkvb; all -> sink.
func exampleGraph() Graph {
	return Graph{
		Nodes: []Node{n("src", "src"), n("hi", "step"), n("lo", "step"), n("mp4", "step"), n("mkv", "step"),
			n("mp4b", "step"), n("mkvb", "step"), sinkNode("sink")},
		Edges: []Edge{
			sw("e1", "src", "hi"), sw("e2", "src", "lo"),
			sw("e3", "hi", "mp4"), sw("e4", "hi", "mkv"),
			sw("e5", "lo", "mp4b"), sw("e6", "lo", "mkvb"),
			sw("e7", "mp4", "sink"), sw("e8", "mkv", "sink"), sw("e9", "mp4b", "sink"), sw("e10", "mkvb", "sink"),
		},
	}
}

func TestRunUserExampleOrder(t *testing.T) {
	r := &rig{}
	rep, err := r.registry(t).Run(context.Background(), exampleGraph(), nil, nil)
	if err != nil || rep.Failed() || rep.Items != 2 {
		t.Fatalf("rep=%+v err=%v", rep, err)
	}
	want := []string{
		"a.hi.mp4", "a.hi.mkv", "a.lo.mp4b", "a.lo.mkvb",
		"b.hi.mp4", "b.hi.mkv", "b.lo.mp4b", "b.lo.mkvb",
	}
	if !slices.Equal(r.sunk, want) {
		t.Fatalf("sunk = %v\nwant   %v", r.sunk, want)
	}
}

func TestFanOutCopiesAreIndependent(t *testing.T) {
	r := &rig{}
	g := Graph{
		Nodes: []Node{n("src", "src"), n("hi", "step"), n("lo", "step"), sinkNode("sink")},
		Edges: []Edge{sw("e1", "src", "hi"), sw("e2", "src", "lo"), sw("e3", "hi", "sink"), sw("e4", "lo", "sink")},
	}
	if _, err := r.registry(t).Run(context.Background(), g, nil, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.hi", "a.lo", "b.hi", "b.lo"}; !slices.Equal(r.sunk, want) {
		t.Fatalf("sunk = %v, want %v", r.sunk, want)
	}
}

func TestNodeErrorStopsOnlyThatPath(t *testing.T) {
	r := &rig{failOn: [2]string{"hi", "a"}}
	var events []Event
	rep, err := r.registry(t).Run(context.Background(), exampleGraph(), nil, func(ev Event) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Failed() || len(rep.Errors) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	got := rep.Errors[0]
	if got.NodeID != "hi" || got.Item != 0 || got.Source != "src" || got.Err == nil {
		t.Fatalf("error = %+v", got)
	}
	want := []string{"a.lo.mp4b", "a.lo.mkvb", "b.hi.mp4", "b.hi.mkv", "b.lo.mp4b", "b.lo.mkvb"}
	if !slices.Equal(r.sunk, want) {
		t.Fatalf("sunk = %v, want %v", r.sunk, want)
	}
	failed := 0
	for _, ev := range events {
		if ev.Kind == ItemFailed {
			failed++
			if ev.NodeID != "hi" || ev.Err == nil {
				t.Fatalf("bad failed event %+v", ev)
			}
		}
	}
	if failed != 1 {
		t.Fatalf("ItemFailed events = %d", failed)
	}
}

func TestEmitErrorMovesToNextSource(t *testing.T) {
	r := &rig{}
	g := Graph{
		Nodes: []Node{n("bad", "src"), n("src", "src"), sinkNode("sink")},
		Edges: []Edge{sw("e1", "bad", "sink"), sw("e2", "src", "sink")},
	}
	// two wires into a stream input are allowed; only value inputs take one.
	rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Errors) != 1 || rep.Errors[0].Item != -1 || rep.Errors[0].NodeID != "bad" || rep.Errors[0].Source != "bad" {
		t.Fatalf("report = %+v", rep)
	}
	if want := []string{"a", "b"}; !slices.Equal(r.sunk, want) || rep.Items != 2 {
		t.Fatalf("sunk = %v items = %d", r.sunk, rep.Items)
	}
}

func TestInvalidGraphIsRefused(t *testing.T) {
	r := &rig{}
	g := Graph{Nodes: []Node{n("src", "src"), n("sink", "sink")}}
	_, err := r.registry(t).Run(context.Background(), g, nil, nil)
	var ig *InvalidGraphError
	if !errors.As(err, &ig) || len(ig.Problems) == 0 || ig.Error() == "" {
		t.Fatalf("err = %v", err)
	}
	if len(r.called) != 0 {
		t.Fatalf("nodes ran: %v", r.called)
	}
}

func propGraph(settings map[string]any) Graph {
	return Graph{
		Nodes: []Node{n("src", "src"), n("sink", "sink"),
			nodeWith("p", "prop.path", settings, nil),
			nodeWith("q", "prop.number", map[string]any{"name": "count"}, nil)},
		Edges: []Edge{sw("e1", "src", "sink"), e("e2", "p", "value", "sink", "dir"), e("e3", "q", "value", "sink", "n")},
	}
}

func TestPropertyResolution(t *testing.T) {
	ctx := context.Background()
	named := map[string]any{"name": "dir"}
	withDefault := map[string]any{"name": "dir", "default": "/def"}
	cases := []struct {
		name     string
		settings map[string]any
		props    map[string]any
		wantDir  string
		wantErr  error
		anyErr   bool
	}{
		{name: "props win", settings: withDefault, props: map[string]any{"dir": "/p", "count": 1}, wantDir: "/p"},
		{name: "default used", settings: withDefault, props: map[string]any{"count": 1}, wantDir: "/def"},
		{name: "neither", settings: named, props: map[string]any{"count": 1}, wantErr: ErrMissingProperty},
		{name: "wrong type", settings: named, props: map[string]any{"dir": 5, "count": 1}, anyErr: true},
		{name: "wrong number", settings: withDefault, props: map[string]any{"count": "x"}, anyErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &rig{}
			_, err := r.registry(t).Run(ctx, propGraph(tc.settings), tc.props, nil)
			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), "dir") {
					t.Fatalf("err = %v", err)
				}
			case tc.anyErr:
				if err == nil || errors.Is(err, ErrMissingProperty) {
					t.Fatalf("err = %v", err)
				}
				if len(r.called) != 0 {
					t.Fatal("nodes ran despite bad property")
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if got := r.values["sink"]["dir"]; got != tc.wantDir {
					t.Fatalf("dir = %v, want %v", got, tc.wantDir)
				}
			}
		})
	}
}

func TestNumberPropertyAcceptsIntAndFloat(t *testing.T) {
	for _, v := range []any{int(3), float64(3)} {
		r := &rig{}
		_, err := r.registry(t).Run(context.Background(), propGraph(map[string]any{"name": "dir", "default": "/d"}),
			map[string]any{"count": v}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.values["sink"]["n"]; got != v {
			t.Fatalf("n = %#v, want %#v", got, v)
		}
	}
}

func TestInlineValuesAndSettingDefaults(t *testing.T) {
	r := &rig{}
	g := Graph{Nodes: []Node{n("src", "src"), sinkNode("sink")}, Edges: []Edge{sw("e1", "src", "sink")}}
	if _, err := r.registry(t).Run(context.Background(), g, nil, nil); err != nil {
		t.Fatal(err)
	}
	got := r.values["sink"]
	if got["dir"] != "/out" || got["n"] != 1 || got["mode"] != "fast" {
		t.Fatalf("values = %v", got)
	}
}

func TestCancelStopsBetweenNodes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &rig{cancel: cancel, cancels: "hi"}
	rep, err := r.registry(t).Run(ctx, exampleGraph(), nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if slices.Contains(r.called, "mp4") || len(r.sunk) != 0 {
		t.Fatalf("ran after cancel: called=%v sunk=%v", r.called, r.sunk)
	}
	if rep.Items != 2 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestObserverEvents(t *testing.T) {
	r := &rig{}
	reg := r.registry(t)
	g := Graph{
		Nodes: []Node{n("src", "src"), n("step", "step"), sinkNode("sink")},
		Edges: []Edge{sw("e1", "src", "step"), sw("e2", "step", "sink")},
	}
	var got []string
	_, err := reg.Run(context.Background(), g, nil, func(ev Event) {
		if ev.Item == 0 {
			got = append(got, string(ev.Kind)+":"+ev.NodeID+":"+ev.Source)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ItemStarted::src", "NodeDone:src:src", "NodeDone:step:src", "NodeDone:sink:src", "ItemFinished::src"}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %v\nwant     %v", got, want)
	}
}

func TestRunRefusesGhostEdge(t *testing.T) {
	r := &rig{}
	g := Graph{
		Nodes: []Node{n("src", "src"), sinkNode("sink")},
		Edges: []Edge{sw("e1", "src", "sink"), sw("e2", "src", "ghost")},
	}
	_, err := r.registry(t).Run(context.Background(), g, nil, nil)
	var ig *InvalidGraphError
	if !errors.As(err, &ig) || len(r.sunk) != 0 {
		t.Fatalf("err = %v sunk = %v", err, r.sunk)
	}
}

func TestCancelInLastNodeOfLastItemIsReported(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}}, nil
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x")},
			Consume: func(ctx context.Context, _ NodeContext, _ thing) error { cancel(); return ctx.Err() }},
	)
	if err != nil {
		t.Fatal(err)
	}
	g := Graph{Nodes: []Node{n("src", "src"), n("sink", "sink")}, Edges: []Edge{sw("e1", "src", "sink")}}
	_, err = reg.Run(ctx, g, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestNodeContextMapsArePerCall(t *testing.T) {
	var seen []map[string]any
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}}}, nil
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x")},
			Settings: []Setting{{Name: "mode", Kind: KindText, Default: "fast"}},
			Consume: func(_ context.Context, nc NodeContext, _ thing) error {
				seen = append(seen, nc.Settings)
				if nc.Settings["scratch"] != nil {
					t.Error("mutation leaked between calls")
				}
				nc.Settings["scratch"] = true
				nc.Values["scratch"] = true
				return nil
			}},
	)
	if err != nil {
		t.Fatal(err)
	}
	g := Graph{Nodes: []Node{n("src", "src"), n("sink", "sink")}, Edges: []Edge{sw("e1", "src", "sink")}}
	if _, err := reg.Run(context.Background(), g, nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Fatalf("calls = %d", len(seen))
	}
}

func TestPropertyTypeSettingDecidesTheValueType(t *testing.T) {
	r := &rig{}
	g := propGraph(nil)
	// a number property type switched to path feeds the path input
	g.Nodes[2] = nodeWith("p", "prop.number", map[string]any{"name": "dir", "type": "path"}, nil)
	_, err := r.registry(t).Run(context.Background(), g, map[string]any{"dir": "/x", "count": 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.values["sink"]["dir"]; got != "/x" {
		t.Fatalf("dir = %v", got)
	}
}

func TestListPropertyRunValue(t *testing.T) {
	g := Graph{
		Nodes: []Node{n("s", "src"), nodeWith("k", "sink", nil, map[string]any{"label": "l"}),
			nodeWith("p", "prop", map[string]any{"name": "exts", "type": "list", "options": []any{"mkv", "mp4"}}, nil)},
		Edges: []Edge{e("e0", "s", "x", "k", "x"), e("e1", "p", "value", "k", "tags")},
	}
	cases := []struct {
		name   string
		props  map[string]any
		wantIs []error
	}{
		{"pick", map[string]any{"exts": []any{"mp4"}}, nil},
		{"empty pick counts as missing", map[string]any{"exts": []any{}}, []error{ErrMissingProperty, ErrEmptyPick}},
		{"not an option", map[string]any{"exts": []any{"avi"}}, []error{ErrNotAnOption}},
		{"no value", nil, []error{ErrMissingProperty}},
	}
	r := listRegistry(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.Run(context.Background(), g, tc.props, nil)
			if len(tc.wantIs) == 0 && err != nil {
				t.Fatalf("err = %v", err)
			}
			if len(tc.wantIs) > 0 && (err == nil || !strings.Contains(err.Error(), `property "exts"`)) {
				t.Fatalf("err = %v, want one naming the property", err)
			}
			for _, want := range tc.wantIs {
				if !errors.Is(err, want) {
					t.Fatalf("err = %v, want it to be %v", err, want)
				}
			}
		})
	}
}

func TestOptionalInputShadowsItsSetting(t *testing.T) {
	var seen []string
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}}}, nil
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink,
			Inputs:   []Port{stream("x", "x"), {Name: "exts", Type: "list", Optional: true}},
			Settings: []Setting{{Name: "exts", Kind: KindTextList, Default: []string{"a"}}},
			Consume: func(_ context.Context, nc NodeContext, _ thing) error {
				set, _ := textItems(nc.Settings["exts"])
				val, _ := textItems(nc.Values["exts"])
				seen = append(seen, strings.Join(set, ",")+"|"+strings.Join(val, ","))
				for _, v := range []any{nc.Settings["exts"], nc.Values["exts"]} {
					switch l := v.(type) {
					case []string:
						l[0] = "changed"
					case []any:
						l[0] = "changed"
					}
				}
				return nil
			}},
		PropertyNodeType[thing]("prop", "Property", List),
	)
	if err != nil {
		t.Fatal(err)
	}
	unwired := Graph{Nodes: []Node{n("src", "src"), n("sink", "sink")}, Edges: []Edge{sw("e1", "src", "sink")}}
	wired := Graph{
		Nodes: []Node{n("src", "src"), n("sink", "sink"), nodeWith("p", "prop", map[string]any{"name": "exts", "options": []any{"b"}}, nil)},
		Edges: []Edge{sw("e1", "src", "sink"), e("e2", "p", "value", "sink", "exts")},
	}
	picked := []any{"b"}
	cases := []struct {
		name  string
		g     Graph
		props map[string]any
		want  []string
	}{
		{"unwired", unwired, nil, []string{"a|", "a|"}},
		{"wired", wired, map[string]any{"exts": picked}, []string{"b|b", "b|b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seen = nil
			if _, err := reg.Run(context.Background(), tc.g, tc.props, nil); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(seen, tc.want) {
				t.Fatalf("seen = %v, want %v", seen, tc.want)
			}
		})
	}
	if picked[0] != "b" {
		t.Fatalf("the property value was changed: %v", picked)
	}
}

func TestListSettingsArePerCall(t *testing.T) {
	def := []string{"mkv", "mp4"}
	var seen []string
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}}}, nil
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x")},
			Settings: []Setting{{Name: "exts", Kind: KindMultiSelect, Options: []string{"mkv", "mp4", "avi"}, Default: def}},
			Consume: func(_ context.Context, nc NodeContext, _ thing) error {
				switch v := nc.Settings["exts"].(type) {
				case []string:
					seen = append(seen, nc.NodeID+":"+strings.Join(v, ","))
					v[0] = "changed"
				case []any:
					seen = append(seen, nc.NodeID+":"+v[0].(string))
					v[0] = "changed"
				default:
					t.Errorf("exts = %#v", v)
				}
				return nil
			}},
	)
	if err != nil {
		t.Fatal(err)
	}
	stored := []any{"avi"}
	g := Graph{
		Nodes: []Node{n("src", "src"), n("def", "sink"), nodeWith("set", "sink", map[string]any{"exts": stored}, nil)},
		Edges: []Edge{sw("e1", "src", "def"), sw("e2", "src", "set")},
	}
	for range 2 {
		if _, err := reg.Run(context.Background(), g, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"def:mkv,mp4", "set:avi", "def:mkv,mp4", "set:avi", "def:mkv,mp4", "set:avi", "def:mkv,mp4", "set:avi"}
	if !slices.Equal(seen, want) {
		t.Fatalf("seen = %v\nwant   %v", seen, want)
	}
	if !slices.Equal(def, []string{"mkv", "mp4"}) || stored[0] != "avi" {
		t.Fatalf("default = %v, stored = %v", def, stored)
	}
}

func TestInactiveSettingsLeftOutOfContext(t *testing.T) {
	var seen map[string]any
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}}, nil
			}},
		NodeType[thing]{ID: "rules", Role: RoleTransform, Inputs: []Port{stream("x", "x")}, Outputs: []Port{stream("x", "x")},
			Settings: ruleSettings(true),
			Process: func(_ context.Context, nc NodeContext, it thing) (thing, string, error) {
				seen = maps.Clone(nc.Settings)
				return it, "", nil
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x")},
			Consume: func(context.Context, NodeContext, thing) error { return nil }},
	)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		settings map[string]any
		want     map[string]any
	}{
		{"inactive", map[string]any{"mode": "y", "n": 7}, map[string]any{"mode": "y"}},
		{"active", map[string]any{"mode": "x", "n": 7}, map[string]any{"mode": "x", "n": 7}},
		{"active by the controller's default", map[string]any{"n": 7}, map[string]any{"mode": "x", "n": 7}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seen = nil
			g := Graph{
				Nodes: []Node{n("src", "src"), nodeWith("r", "rules", tc.settings, nil), n("sink", "sink")},
				Edges: []Edge{sw("e1", "src", "r"), sw("e2", "r", "sink")},
			}
			if _, err := reg.Run(context.Background(), g, nil, nil); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(seen, tc.want) {
				t.Fatalf("settings = %v, want %v", seen, tc.want)
			}
		})
	}
}

// joinRig builds a registry with a join and records what its nodes do. Its
// source "src" emits the items a and b on its output x (or what emit returns)
// and has an error output bad; the transform "step" tags an item with its node
// id on x and has an error output bad, and "fork" is a step with a second
// output y; the join "box"
// has the repeatable inputs v (required) and a (optional) and the output x;
// the sink "sink" records what it gets.
type joinRig struct {
	emit     func() []Emitted[thing]
	failOn   [2]string // node id and item name that "step" fails
	toY      [2]string // node id and item name that "step" sends to its output y
	cancel   context.CancelFunc
	cancels  string // id of the step or sink node that cancels the context
	failJoin string // id of the join whose Combine fails

	called   []string // "node:item" of each step, join and sink call, in order
	combined []string // "node:item:keys" of each Combine call
	sunk     map[string][]string
}

func (r *joinRig) registry(t *testing.T) *Registry[thing] {
	t.Helper()
	r.sunk = map[string][]string{}
	bad := Port{Name: "bad", Type: "x", Stream: true, Error: true}
	opt := repeat("a", "x")
	opt.Optional = true
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("x", "x"), bad},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				if r.emit != nil {
					return r.emit(), nil
				}
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}}}, nil
			}},
		NodeType[thing]{ID: "step", Role: RoleTransform, Inputs: []Port{stream("x", "x")},
			Outputs: []Port{stream("x", "x"), bad}, Process: r.step},
		NodeType[thing]{ID: "fork", Role: RoleTransform, Inputs: []Port{stream("x", "x")},
			Outputs: []Port{stream("x", "x"), stream("y", "x"), bad}, Process: r.step},
		NodeType[thing]{ID: "box", Role: RoleTransform, Inputs: []Port{repeat("v", "x"), opt},
			Outputs: []Port{stream("x", "x")}, Combine: func(_ context.Context, nc NodeContext, in map[string]thing) (thing, string, error) {
				return r.combine(t, nc, in)
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("x", "x")},
			Consume: func(_ context.Context, nc NodeContext, it thing) error {
				r.called = append(r.called, nc.NodeID+":"+it.Name)
				r.sunk[nc.NodeID] = append(r.sunk[nc.NodeID], it.String())
				if r.cancels == nc.NodeID {
					r.cancel()
				}
				return nil
			}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func (r *joinRig) step(_ context.Context, nc NodeContext, it thing) (thing, string, error) {
	r.called = append(r.called, nc.NodeID+":"+it.Name)
	if r.cancels == nc.NodeID {
		r.cancel()
	}
	out := thing{Name: it.Name, Tags: append(slices.Clone(it.Tags), nc.NodeID)}
	switch [2]string{nc.NodeID, it.Name} {
	case r.failOn:
		return it, "", errors.New("boom")
	case r.toY:
		return out, "y", nil
	}
	return out, "", nil
}

// combine records the keys it got and returns the item under the first key,
// tagged with the node id. Every item it gets must come from the same source
// item, so they all share a name.
func (r *joinRig) combine(t *testing.T, nc NodeContext, in map[string]thing) (thing, string, error) {
	keys := slices.Sorted(maps.Keys(in))
	first := in[keys[0]]
	for _, k := range keys {
		if in[k].Name != first.Name {
			t.Errorf("%s got items of different source items: %v", nc.NodeID, in)
		}
	}
	r.called = append(r.called, nc.NodeID+":"+first.Name)
	r.combined = append(r.combined, nc.NodeID+":"+first.Name+":"+strings.Join(keys, ","))
	if nc.NodeID == r.failJoin {
		return first, "", errors.New("cannot join")
	}
	return thing{Name: first.Name, Tags: append(slices.Clone(first.Tags), nc.NodeID)}, "", nil
}

// errorTexts returns "node:item:message" for each error of rep, with a "!"
// before the message when the failure is unhandled.
func errorTexts(rep Report) []string {
	var out []string
	for _, e := range rep.Errors {
		mark := ""
		if !e.Handled {
			mark = "!"
		}
		out = append(out, e.NodeID+":"+strconv.Itoa(e.Item)+":"+mark+e.Err.Error())
	}
	return out
}

// hiLoBox is src -> hi -> box.v_1, src -> lo -> box.a_1, box -> sink.
func hiLoBox() Graph {
	return Graph{
		Nodes: []Node{n("src", "src"), n("hi", "step"), n("lo", "step"), n("box", "box"), n("sink", "sink")},
		Edges: []Edge{sw("e1", "src", "hi"), sw("e2", "src", "lo"), e("e3", "hi", "x", "box", "v_1"),
			e("e4", "lo", "x", "box", "a_1"), sw("e5", "box", "sink")},
	}
}

func TestJoinCombinesPerSourceItem(t *testing.T) {
	r := &joinRig{}
	var events []string
	rep, err := r.registry(t).Run(context.Background(), hiLoBox(), nil, func(ev Event) {
		if ev.Item == 0 {
			events = append(events, string(ev.Kind)+":"+ev.NodeID)
		}
	})
	if err != nil || rep.Failed() || rep.Items != 2 {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if want := []string{"a.lo.box", "b.lo.box"}; !slices.Equal(r.sunk["sink"], want) {
		t.Fatalf("sunk = %v, want %v", r.sunk, want)
	}
	if want := []string{"box:a:a_1,v_1", "box:b:a_1,v_1"}; !slices.Equal(r.combined, want) {
		t.Fatalf("combined = %v, want %v", r.combined, want)
	}
	want := []string{"ItemStarted:", "NodeDone:src", "NodeDone:hi", "NodeDone:lo", "NodeDone:box", "NodeDone:sink",
		"ItemFinished:"}
	if !slices.Equal(events, want) {
		t.Fatalf("events = %v\nwant     %v", events, want)
	}
}

func TestJoinFanOutIntoTwoInstances(t *testing.T) {
	r := &joinRig{}
	g := Graph{
		Nodes: []Node{n("src", "src"), n("re", "step"), n("box", "box"), n("sink", "sink")},
		Edges: []Edge{sw("e1", "src", "re"), e("e2", "re", "x", "box", "v_1"), e("e3", "re", "x", "box", "v_2"),
			sw("e4", "box", "sink")},
	}
	rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
	if err != nil || rep.Failed() {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if want := []string{"box:a:v_1,v_2", "box:b:v_1,v_2"}; !slices.Equal(r.combined, want) {
		t.Fatalf("combined = %v, want %v", r.combined, want)
	}
	if want := []string{"re:a", "box:a", "sink:a", "re:b", "box:b", "sink:b"}; !slices.Equal(r.called, want) {
		t.Fatalf("called = %v, want %v", r.called, want)
	}
}

func TestJoinTwoSources(t *testing.T) {
	r := &joinRig{}
	g := Graph{
		Nodes: []Node{n("src1", "src"), n("src2", "src"), n("re", "step"), n("box", "box"), n("sink", "sink")},
		Edges: []Edge{sw("e1", "src1", "re"), sw("e2", "src2", "re"), e("e3", "re", "x", "box", "v_1"),
			sw("e4", "box", "sink")},
	}
	rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
	if err != nil || rep.Failed() || rep.Items != 4 {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if want := []string{"a.re.box", "b.re.box", "a.re.box", "b.re.box"}; !slices.Equal(r.sunk["sink"], want) {
		t.Fatalf("sunk = %v, want %v", r.sunk, want)
	}
	if len(r.combined) != 4 {
		t.Fatalf("combined = %v, want 4 calls", r.combined)
	}
}

func TestJoinMissingInputFails(t *testing.T) {
	t.Run("silent after an unhandled failure", func(t *testing.T) {
		r := &joinRig{failOn: [2]string{"lo", "b"}}
		rep, err := r.registry(t).Run(context.Background(), hiLoBox(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"lo:1:!boom"}; !slices.Equal(errorTexts(rep), want) {
			t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
		}
		if want := []string{"box:a:a_1,v_1"}; !slices.Equal(r.combined, want) {
			t.Fatalf("combined = %v, want %v", r.combined, want)
		}
	})
	t.Run("silent after a handled failure", func(t *testing.T) {
		r := &joinRig{failOn: [2]string{"lo", "b"}}
		g := hiLoBox()
		g.Nodes = append(g.Nodes, n("failed", "sink"))
		g.Edges = append(g.Edges, e("e6", "lo", "bad", "failed", "x"))
		rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
		if err != nil || rep.Failed() {
			t.Fatalf("errors = %v, err = %v", errorTexts(rep), err)
		}
		if want := []string{"lo:1:boom"}; !slices.Equal(errorTexts(rep), want) {
			t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
		}
		if want := []string{"box:a:a_1,v_1"}; !slices.Equal(r.combined, want) {
			t.Fatalf("combined = %v, want %v", r.combined, want)
		}
	})
	t.Run("fails an item that reached only some inputs", func(t *testing.T) {
		r := &joinRig{toY: [2]string{"lo", "b"}}
		g := hiLoBox()
		g.Nodes[2] = n("lo", "fork")
		g.Nodes = append(g.Nodes, n("other", "sink"))
		g.Edges = append(g.Edges, e("e6", "lo", "y", "other", "x"))
		rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{`box:1:!input "a_1" got no item`}; !slices.Equal(errorTexts(rep), want) {
			t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
		}
		if want := []string{"box:a:a_1,v_1"}; !slices.Equal(r.combined, want) {
			t.Fatalf("combined = %v, want %v", r.combined, want)
		}
		if want := []string{"b.lo"}; !slices.Equal(r.sunk["other"], want) {
			t.Fatalf("other sunk = %v, want %v", r.sunk["other"], want)
		}
	})
}

// A fork ahead of all of a join's inputs routes an item away from the join:
// that is routing, not a failure, so the join stays silent.
func TestJoinSilentWhenNoInputGotAnItem(t *testing.T) {
	r := &joinRig{toY: [2]string{"fk", "b"}}
	g := Graph{
		Nodes: []Node{n("src", "src"), n("fk", "fork"), n("hi", "step"), n("lo", "step"), n("box", "box"),
			n("sink", "sink"), n("other", "sink")},
		Edges: []Edge{sw("e1", "src", "fk"), sw("e2", "fk", "hi"), sw("e3", "fk", "lo"),
			e("e4", "hi", "x", "box", "v_1"), e("e5", "lo", "x", "box", "a_1"), sw("e6", "box", "sink"),
			e("e7", "fk", "y", "other", "x")},
	}
	var finished []int
	rep, err := r.registry(t).Run(context.Background(), g, nil, func(ev Event) {
		if ev.Kind == ItemFinished {
			finished = append(finished, ev.Item)
		}
	})
	if err != nil || len(rep.Errors) != 0 {
		t.Fatalf("errors = %v, err = %v", errorTexts(rep), err)
	}
	if want := []string{"box:a:a_1,v_1"}; !slices.Equal(r.combined, want) {
		t.Fatalf("combined = %v, want %v", r.combined, want)
	}
	if !slices.Equal(r.sunk["sink"], []string{"a.fk.lo.box"}) || !slices.Equal(r.sunk["other"], []string{"b.fk"}) {
		t.Fatalf("sunk = %v", r.sunk)
	}
	if want := []int{0, 1}; !slices.Equal(finished, want) {
		t.Fatalf("finished = %v, want %v", finished, want)
	}
}

func TestJoinSilentAfterHandledFailure(t *testing.T) {
	r := &joinRig{emit: func() []Emitted[thing] {
		return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}, Out: "bad", Err: errors.New("broken")}}
	}}
	g := hiLoBox()
	g.Nodes = append(g.Nodes, n("failed", "sink"))
	g.Edges = append(g.Edges, e("e6", "src", "bad", "failed", "x"))
	rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
	if err != nil || rep.Failed() || rep.Handled() != 1 {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if want := []string{"src:1:broken"}; !slices.Equal(errorTexts(rep), want) {
		t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
	}
	if !slices.Equal(r.sunk["failed"], []string{"b"}) || !slices.Equal(r.sunk["sink"], []string{"a.lo.box"}) {
		t.Fatalf("sunk = %v", r.sunk)
	}
}

func TestJoinDuplicateItems(t *testing.T) {
	r := &joinRig{}
	g := Graph{
		Nodes: []Node{n("src", "src"), n("hi", "step"), n("lo", "step"), n("re", "step"), n("box", "box"),
			n("sink", "sink")},
		Edges: []Edge{sw("e1", "src", "hi"), sw("e2", "src", "lo"), sw("e3", "hi", "re"), sw("e4", "lo", "re"),
			e("e5", "re", "x", "box", "v_1"), sw("e6", "box", "sink")},
	}
	rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`box:0:!input "v_1" got 2 items for one source item`,
		`box:1:!input "v_1" got 2 items for one source item`}
	if !slices.Equal(errorTexts(rep), want) {
		t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
	}
	if len(r.combined) != 0 || len(r.sunk["sink"]) != 0 {
		t.Fatalf("combined = %v, sunk = %v", r.combined, r.sunk)
	}
}

func TestNestedJoins(t *testing.T) {
	// box2 comes first in node order, so only the topological order runs
	// box1 first.
	g := Graph{
		Nodes: []Node{n("src", "src"), n("box2", "box"), n("re", "step"), n("box1", "box"), n("sink", "sink")},
		Edges: []Edge{sw("e1", "src", "re"), e("e2", "re", "x", "box1", "v_1"), e("e3", "box1", "x", "box2", "v_1"),
			e("e4", "re", "x", "box2", "v_2"), sw("e5", "box2", "sink")},
	}
	t.Run("both joins run", func(t *testing.T) {
		r := &joinRig{}
		rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
		if err != nil || rep.Failed() {
			t.Fatalf("rep = %+v, err = %v", rep, err)
		}
		want := []string{"re:a", "box1:a", "box2:a", "sink:a", "re:b", "box1:b", "box2:b", "sink:b"}
		if !slices.Equal(r.called, want) {
			t.Fatalf("called = %v, want %v", r.called, want)
		}
		want = []string{"box1:a:v_1", "box2:a:v_1,v_2", "box1:b:v_1", "box2:b:v_1,v_2"}
		if !slices.Equal(r.combined, want) {
			t.Fatalf("combined = %v, want %v", r.combined, want)
		}
		if want := []string{"a.re.box1.box2", "b.re.box1.box2"}; !slices.Equal(r.sunk["sink"], want) {
			t.Fatalf("sunk = %v, want %v", r.sunk, want)
		}
	})
	// box2's v_1 gets no item while v_2 got one, but the source item already
	// failed at box1, so box2 stays silent and is not called.
	t.Run("silent after the upstream join fails", func(t *testing.T) {
		r := &joinRig{failJoin: "box1"}
		rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"box1:0:!cannot join", "box1:1:!cannot join"}; !slices.Equal(errorTexts(rep), want) {
			t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
		}
		if want := []string{"box1:a:v_1", "box1:b:v_1"}; !slices.Equal(r.combined, want) {
			t.Fatalf("combined = %v, want %v", r.combined, want)
		}
		if len(r.sunk["sink"]) != 0 {
			t.Fatalf("sunk = %v", r.sunk)
		}
	})
}

func TestNestedJoinsMissingItems(t *testing.T) {
	// fk sends item b to other; box1 is fed only through fk, box2 through
	// box1 and, in the partial case, straight from src.
	graph := func(partial bool) Graph {
		g := Graph{
			Nodes: []Node{n("src", "src"), n("fk", "fork"), n("box1", "box"), n("box2", "box"), n("sink", "sink"),
				n("other", "sink")},
			Edges: []Edge{sw("e1", "src", "fk"), e("e2", "fk", "x", "box1", "v_1"),
				e("e3", "box1", "x", "box2", "v_1"), e("e4", "fk", "x", "box2", "v_2"), sw("e5", "box2", "sink"),
				e("e6", "fk", "y", "other", "x")},
		}
		if partial {
			g.Edges[3] = e("e4", "src", "x", "box2", "v_2")
		}
		return g
	}
	cases := []struct {
		name    string
		partial bool
		errors  []string
	}{
		{"both empty stay silent", false, nil},
		{"downstream partial fails", true, []string{`box2:1:!input "v_1" got no item`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &joinRig{toY: [2]string{"fk", "b"}}
			rep, err := r.registry(t).Run(context.Background(), graph(tc.partial), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(errorTexts(rep), tc.errors) {
				t.Fatalf("errors = %v, want %v", errorTexts(rep), tc.errors)
			}
			if want := []string{"box1:a:v_1", "box2:a:v_1,v_2"}; !slices.Equal(r.combined, want) {
				t.Fatalf("combined = %v, want %v", r.combined, want)
			}
			if !slices.Equal(r.sunk["other"], []string{"b.fk"}) {
				t.Fatalf("other sunk = %v", r.sunk["other"])
			}
		})
	}
}

func TestJoinStopsOnCancel(t *testing.T) {
	cases := []struct {
		name, cancels string
	}{
		{"in a branch", "hi"},
		// the sink ends the item's traversal: only the join itself sees the cancel
		{"after the last branch", "last"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := &joinRig{cancel: cancel, cancels: tc.cancels}
			g := hiLoBox()
			g.Nodes = append(g.Nodes, n("last", "sink"))
			g.Edges = append(g.Edges, sw("e6", "src", "last"))
			rep, err := r.registry(t).Run(ctx, g, nil, nil)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
			if len(r.combined) != 0 || len(rep.Errors) != 0 {
				t.Fatalf("combined = %v, errors = %v", r.combined, errorTexts(rep))
			}
		})
	}
}

func TestJoinResultIsRouted(t *testing.T) {
	r := &joinRig{failJoin: "box"}
	rep, err := r.registry(t).Run(context.Background(), hiLoBox(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"box:0:!cannot join", "box:1:!cannot join"}; !slices.Equal(errorTexts(rep), want) {
		t.Fatalf("errors = %v, want %v", errorTexts(rep), want)
	}
	if len(r.sunk["sink"]) != 0 {
		t.Fatalf("sunk = %v", r.sunk)
	}
}
