package flowgraph

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// routeRig builds a registry of nodes whose results each test sets, and
// records the names its sinks receive by node id.
type routeRig struct {
	emit func() ([]Emitted[thing], error)
	pick func(it thing) (thing, string, error)
	sunk map[string][]string
}

func (r *routeRig) registry(t *testing.T) *Registry[thing] {
	t.Helper()
	bad := func(name string) Port { return Port{Name: name, Type: "x", Stream: true, Error: true} }
	pick := func(_ context.Context, _ NodeContext, it thing) (thing, string, error) { return r.pick(it) }
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("main", "x"), bad("bad")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) { return r.emit() }},
		NodeType[thing]{ID: "pick", Role: RoleTransform, Inputs: []Port{stream("in", "x")},
			Outputs: []Port{stream("a", "x"), stream("b", "x"), bad("bad")}, Process: pick},
		NodeType[thing]{ID: "late", Role: RoleTransform, Inputs: []Port{stream("in", "x")},
			Outputs: []Port{bad("bad"), stream("main", "x")}, Process: pick},
		NodeType[thing]{ID: "two", Role: RoleTransform, Inputs: []Port{stream("in", "x")},
			Outputs: []Port{stream("main", "x"), bad("bad1"), bad("bad2")}, Process: pick},
		NodeType[thing]{ID: "merge", Role: RoleTransform, Outputs: []Port{stream("main", "x")},
			Process: func(_ context.Context, _ NodeContext, it thing) (thing, string, error) { return it, "", nil },
			Inputs:  []Port{{Name: "in", Type: "x", Stream: true, Repeat: true, FanIn: true}}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("in", "x")},
			Consume: func(_ context.Context, nc NodeContext, it thing) error {
				r.sunk[nc.NodeID] = append(r.sunk[nc.NodeID], it.Name)
				return nil
			}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// newRouteRig returns a rig whose source emits the items named names, without
// failures, and whose transforms pass every item on to their default output.
func newRouteRig(names ...string) *routeRig {
	r := &routeRig{sunk: map[string][]string{}}
	r.emit = func() ([]Emitted[thing], error) {
		out := make([]Emitted[thing], len(names))
		for i, n := range names {
			out[i] = Emitted[thing]{Item: thing{Name: n}}
		}
		return out, nil
	}
	r.pick = func(it thing) (thing, string, error) { return it, "", nil }
	return r
}

// pickGraph is src -> pick, with pick.a -> sinkA and pick.b -> sinkB, and
// with wireErrors also pick.bad -> sinkE.
func pickGraph(wireErrors bool) Graph {
	g := Graph{
		Nodes: []Node{n("src", "src"), n("pick", "pick"), n("sinkA", "sink"), n("sinkB", "sink")},
		Edges: []Edge{e("e0", "src", "main", "pick", "in"), e("e1", "pick", "a", "sinkA", "in"),
			e("e2", "pick", "b", "sinkB", "in")},
	}
	if wireErrors {
		g.Nodes = append(g.Nodes, n("sinkE", "sink"))
		g.Edges = append(g.Edges, e("e3", "pick", "bad", "sinkE", "in"))
	}
	return g
}

// failB makes pick send item "a" to its output "a" and fail item "b",
// returning the item "b!" with out.
func failB(out string) func(thing) (thing, string, error) {
	return func(it thing) (thing, string, error) {
		if it.Name == "b" {
			return thing{Name: "b!"}, out, errors.New("bad")
		}
		return it, "a", nil
	}
}

func TestRouteByNamedOutput(t *testing.T) {
	r := newRouteRig("a", "b")
	r.pick = func(it thing) (thing, string, error) { return it, it.Name, nil }
	rep, err := r.registry(t).Run(context.Background(), pickGraph(false), nil, nil)
	if err != nil || rep.Failed() {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if !slices.Equal(r.sunk["sinkA"], []string{"a"}) || !slices.Equal(r.sunk["sinkB"], []string{"b"}) {
		t.Fatalf("sunk = %v", r.sunk)
	}
}

// TestFanInGroupMergesBranches routes item a to pick.a and item b to pick.b,
// both into instances of one fan-in group: each item passes the merge on its
// own, and the instance that gets no item fails nothing, as no join waits.
func TestFanInGroupMergesBranches(t *testing.T) {
	r := newRouteRig("a", "b")
	r.pick = func(it thing) (thing, string, error) { return it, it.Name, nil }
	g := Graph{
		Nodes: []Node{n("src", "src"), n("pick", "pick"), n("merge", "merge"), n("out", "sink")},
		Edges: []Edge{e("e0", "src", "main", "pick", "in"), e("e1", "pick", "a", "merge", "in_1"),
			e("e2", "pick", "b", "merge", "in_2"), e("e3", "merge", "main", "out", "in")},
	}
	reg := r.registry(t)
	if ps := reg.Validate(g); len(ps) != 0 {
		t.Fatalf("problems = %v", ps)
	}
	rep, err := reg.Run(context.Background(), g, nil, nil)
	if err != nil || rep.Failed() {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if !slices.Equal(r.sunk["out"], []string{"a", "b"}) {
		t.Fatalf("sunk = %v", r.sunk)
	}
}

func TestRouteEmptyOutputIsDefault(t *testing.T) {
	r := newRouteRig("a")
	g := Graph{
		Nodes: []Node{n("src", "src"), n("late", "late"), n("main", "sink"), n("err", "sink")},
		Edges: []Edge{e("e0", "src", "main", "late", "in"), e("e1", "late", "main", "main", "in"),
			e("e2", "late", "bad", "err", "in")},
	}
	rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
	if err != nil || rep.Failed() {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	if !slices.Equal(r.sunk["main"], []string{"a"}) || len(r.sunk["err"]) != 0 {
		t.Fatalf("sunk = %v", r.sunk)
	}
}

func TestRouteNodeBugs(t *testing.T) {
	cases := map[string]struct {
		out, want string
	}{
		"unknown output":            {"nope", `unknown output "nope"`},
		"error output without err":  {"bad", "without an error"},
		"stream input as an output": {"in", `unknown output "in"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRouteRig("a")
			r.pick = func(it thing) (thing, string, error) { return it, tc.out, nil }
			rep, err := r.registry(t).Run(context.Background(), pickGraph(true), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !rep.Failed() || len(rep.Errors) != 1 {
				t.Fatalf("report = %+v", rep)
			}
			got := rep.Errors[0]
			if got.Handled || got.NodeID != "pick" || got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) {
				t.Fatalf("error = %+v, want an unhandled one in pick containing %q", got, tc.want)
			}
			if len(r.sunk) != 0 {
				t.Fatalf("sinks ran: %v", r.sunk)
			}
		})
	}
}

func TestErrorOutputWired(t *testing.T) {
	r := newRouteRig("a", "b")
	r.pick = failB("")
	var events []string
	rep, err := r.registry(t).Run(context.Background(), pickGraph(true), nil, func(ev Event) {
		if ev.Item == 1 {
			events = append(events, string(ev.Kind)+":"+ev.NodeID+":"+strconv.FormatBool(ev.Handled))
		}
	})
	if err != nil || rep.Failed() || rep.Handled() != 1 || len(rep.Errors) != 1 {
		t.Fatalf("rep = %+v, err = %v", rep, err)
	}
	got := rep.Errors[0]
	if got.Err == nil {
		t.Fatal("no error recorded")
	}
	got.Err = nil
	if want := (ItemError{Source: "src", Item: 1, NodeID: "pick", Handled: true}); got != want {
		t.Fatalf("error = %+v, want %+v", got, want)
	}
	if !slices.Equal(r.sunk["sinkE"], []string{"b!"}) || !slices.Equal(r.sunk["sinkA"], []string{"a"}) {
		t.Fatalf("sunk = %v", r.sunk)
	}
	want := []string{"ItemStarted::false", "NodeDone:src:false", "ItemFailed:pick:true", "NodeDone:sinkE:false", "ItemFinished::false"}
	if !slices.Equal(events, want) {
		t.Fatalf("events = %v\nwant     %v", events, want)
	}
}

func TestErrorOutputUnwired(t *testing.T) {
	r := newRouteRig("a", "b")
	r.pick = failB("")
	rep, err := r.registry(t).Run(context.Background(), pickGraph(false), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Failed() || rep.Handled() != 0 || len(rep.Errors) != 1 || rep.Errors[0].Handled || rep.Errors[0].Item != 1 {
		t.Fatalf("report = %+v", rep)
	}
	for id, names := range r.sunk {
		if slices.Contains(names, "b!") {
			t.Fatalf("sink %s got the failed item", id)
		}
	}
}

func TestErrorNamingOrdinaryOutputIsUnhandled(t *testing.T) {
	r := newRouteRig("b")
	r.pick = failB("a")
	rep, err := r.registry(t).Run(context.Background(), pickGraph(true), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Failed() || len(rep.Errors) != 1 || rep.Errors[0].Handled {
		t.Fatalf("report = %+v", rep)
	}
	if len(r.sunk) != 0 {
		t.Fatalf("sinks ran: %v", r.sunk)
	}
}

// TestNamedErrorOutputIsUsed has node two fail its item naming its error
// output bad2: the item takes bad2 when it is wired, and never falls back to
// another wired error output (bad1) when it is not.
func TestNamedErrorOutputIsUsed(t *testing.T) {
	cases := map[string]struct {
		wireBad2 bool
		handled  bool
		sunk     map[string][]string
	}{
		"named output wired":   {wireBad2: true, handled: true, sunk: map[string][]string{"s2": {"a"}}},
		"named output unwired": {wireBad2: false, handled: false, sunk: map[string][]string{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRouteRig("a")
			r.pick = func(it thing) (thing, string, error) { return it, "bad2", errors.New("bad") }
			g := Graph{
				Nodes: []Node{n("src", "src"), n("two", "two"), n("main", "sink"), n("s1", "sink")},
				Edges: []Edge{e("e0", "src", "main", "two", "in"), e("e1", "two", "main", "main", "in"),
					e("e2", "two", "bad1", "s1", "in")},
			}
			if tc.wireBad2 {
				g.Nodes = append(g.Nodes, n("s2", "sink"))
				g.Edges = append(g.Edges, e("e3", "two", "bad2", "s2", "in"))
			}
			rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			wantHandled := 0
			if tc.handled {
				wantHandled = 1
			}
			if len(rep.Errors) != 1 || rep.Failed() == tc.handled || rep.Handled() != wantHandled {
				t.Fatalf("report = %+v", rep)
			}
			if got := rep.Errors[0]; got.Handled != tc.handled || got.NodeID != "two" {
				t.Fatalf("error = %+v, want one in two with handled %v", got, tc.handled)
			}
			if !reflect.DeepEqual(r.sunk, tc.sunk) {
				t.Fatalf("sunk = %v, want %v", r.sunk, tc.sunk)
			}
		})
	}
}

func TestSourcePerItemFailures(t *testing.T) {
	errB := errors.New("no b")
	cases := map[string]struct {
		wired   bool
		handled bool
		sunkE   []string
	}{
		"error output wired":   {wired: true, handled: true, sunkE: []string{"b"}},
		"error output unwired": {wired: false, handled: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRouteRig()
			r.emit = func() ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}, Err: errB}, {Item: thing{Name: "c"}}}, nil
			}
			g := Graph{Nodes: []Node{n("src", "src"), n("sinkM", "sink")}, Edges: []Edge{e("e0", "src", "main", "sinkM", "in")}}
			if tc.wired {
				g.Nodes = append(g.Nodes, n("sinkE", "sink"))
				g.Edges = append(g.Edges, e("e1", "src", "bad", "sinkE", "in"))
			}
			rep, err := r.registry(t).Run(context.Background(), g, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := []ItemError{{Source: "src", Item: 1, NodeID: "src", Err: errB, Handled: tc.handled}}
			if rep.Items != 3 || !reflect.DeepEqual(rep.Errors, want) || rep.Failed() == tc.handled {
				t.Fatalf("report = %+v, want items 3 and errors %+v", rep, want)
			}
			if !slices.Equal(r.sunk["sinkM"], []string{"a", "c"}) || !slices.Equal(r.sunk["sinkE"], tc.sunkE) {
				t.Fatalf("sunk = %v", r.sunk)
			}
		})
	}
}

func TestCancelDuringHandledFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := newRouteRig("a")
	r.pick = func(it thing) (thing, string, error) {
		cancel()
		return it, "", errors.New("bad")
	}
	rep, err := r.registry(t).Run(ctx, pickGraph(true), nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(rep.Errors) != 1 || !rep.Errors[0].Handled {
		t.Fatalf("report = %+v", rep)
	}
	if len(r.sunk) != 0 {
		t.Fatalf("sinks ran after cancel: %v", r.sunk)
	}
}

func TestCancelDuringEmit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := newRouteRig()
	r.emit = func() ([]Emitted[thing], error) {
		cancel()
		return nil, errors.New("no emit")
	}
	g := Graph{Nodes: []Node{n("src", "src"), n("sink", "sink")}, Edges: []Edge{e("e0", "src", "main", "sink", "in")}}
	rep, err := r.registry(t).Run(ctx, g, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(rep.Errors) != 1 || rep.Errors[0].Item != -1 || rep.Errors[0].NodeID != "src" || rep.Errors[0].Handled {
		t.Fatalf("report = %+v", rep)
	}
}

// TestOldGraphStaysValid covers graphs built before nodes could have several
// stream outputs: every node has one ordinary stream output, written in the new
// form (Emit entries and Process results naming no output), and the graph has
// no error outputs. It validates and runs as before: each item on the one
// output, no failures.
func TestOldGraphStaysValid(t *testing.T) {
	var sunk []string
	reg, err := NewRegistry(
		NodeType[thing]{ID: "src", Role: RoleSource, Outputs: []Port{stream("out", "x")},
			Emit: func(context.Context, NodeContext) ([]Emitted[thing], error) {
				return []Emitted[thing]{{Item: thing{Name: "a"}}, {Item: thing{Name: "b"}}}, nil
			}},
		NodeType[thing]{ID: "step", Role: RoleTransform, Inputs: []Port{stream("in", "x")},
			Outputs: []Port{stream("out", "x")},
			Process: func(_ context.Context, nc NodeContext, it thing) (thing, string, error) {
				return thing{Name: it.Name, Tags: append(slices.Clone(it.Tags), nc.NodeID)}, "", nil
			}},
		NodeType[thing]{ID: "sink", Role: RoleSink, Inputs: []Port{stream("in", "x")},
			Consume: func(_ context.Context, _ NodeContext, it thing) error {
				sunk = append(sunk, it.String())
				return nil
			}},
	)
	if err != nil {
		t.Fatal(err)
	}
	g := Graph{
		Nodes: []Node{n("load", "src"), n("tag", "step"), n("save", "sink")},
		Edges: []Edge{e("e0", "load", "out", "tag", "in"), e("e1", "tag", "out", "save", "in")},
	}
	if ps := reg.Validate(g); len(ps) > 0 {
		t.Fatalf("problems = %v", ps)
	}
	rep, err := reg.Run(context.Background(), g, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Items != 2 || len(rep.Errors) != 0 || rep.Failed() || rep.Handled() != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if want := []string{"a.tag", "b.tag"}; !slices.Equal(sunk, want) {
		t.Fatalf("sunk = %v, want %v", sunk, want)
	}
}
