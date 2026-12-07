package flowgraph

import (
	"context"
	"errors"
	"maps"
	"slices"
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
