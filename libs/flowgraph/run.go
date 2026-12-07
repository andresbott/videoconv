package flowgraph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrMissingProperty is returned, wrapped with the property name, when a
// property has neither a supplied value nor a default, or a list property's
// value is empty (then wrapped with ErrEmptyPick too).
var ErrMissingProperty = errors.New("missing property value")

// InvalidGraphError is returned by Run when the graph does not validate.
type InvalidGraphError struct{ Problems []Problem }

func (e *InvalidGraphError) Error() string {
	msgs := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		msgs[i] = p.Pointer + ": " + p.Msg
	}
	return "invalid graph: " + strings.Join(msgs, "; ")
}

// EventKind tells what an Event reports.
type EventKind string

// The event kinds.
const (
	ItemStarted  EventKind = "ItemStarted"
	NodeDone     EventKind = "NodeDone"
	ItemFailed   EventKind = "ItemFailed"
	ItemFinished EventKind = "ItemFinished"
)

// Event is a progress notification. Source is the id of the source node and
// Item the item's index within that source. NodeID and Err are set where they
// apply; Handled is set on an ItemFailed whose item continued on a wired
// error output.
type Event struct {
	Kind    EventKind
	Source  string
	Item    int
	NodeID  string
	Err     error
	Handled bool
}

// Observer receives events while a graph runs. It may be nil.
type Observer func(Event)

// ItemError is a node failure for one item. Item is -1 when the source itself
// failed to emit. Handled is true when the item continued on a wired error
// output; an unhandled failure ended the item's path.
type ItemError struct {
	Source  string
	Item    int
	NodeID  string
	Err     error
	Handled bool
}

// Report summarises a run: the number of items emitted by all sources (failed
// entries of a source included) and the failures, handled or not.
type Report struct {
	Items  int
	Errors []ItemError
}

// Failed reports whether an unhandled failure happened.
func (r Report) Failed() bool {
	return slices.ContainsFunc(r.Errors, func(e ItemError) bool { return !e.Handled })
}

// Handled returns the number of handled failures.
func (r Report) Handled() int {
	n := 0
	for _, e := range r.Errors {
		if e.Handled {
			n++
		}
	}
	return n
}

// Run validates g and runs it: sources in node order, each item pushed depth
// first through the stream edges of the output its node chose, in edge order,
// before the next item starts. props supplies property values by name. A
// failure is recorded in the report; it ends that item's path unless the node
// sent the item to a wired error output (see NodeType for the routing rules).
//
// An item that reaches a join is parked there. When the source item's
// traversal is done, the joins the source reaches run in topological order (a
// join after the joins upstream of it), each on the items parked for it, and
// their results are pushed on like any node's; ItemFinished follows them.
// A join whose every wired input got exactly one item is called. A join
// whose inputs got no item at all is skipped silently: which way an item
// takes is routing, not failure. An input with more than one item is an
// unhandled failure on the join. An input with no item while another input
// got one is one too, unless the source item already failed, handled or not:
// the earlier failure explains it.
//
// When ctx is done the run stops before the next node call, or after a node
// call that failed with ctx done, handled or not, and returns ctx.Err() with
// the report so far. A source's whole-source Emit error counts as such a call:
// it is recorded, and with ctx done the run returns ctx.Err() rather than
// going on to the next source.
func (r *Registry[T]) Run(ctx context.Context, g Graph, props map[string]any, obs Observer) (Report, error) {
	if ps := r.Validate(g); len(ps) > 0 {
		return Report{}, &InvalidGraphError{Problems: ps}
	}
	rn := &runner[T]{g: g, obs: obs, types: make([]NodeType[T], len(g.Nodes))}
	for i, n := range g.Nodes {
		rn.types[i], _ = r.Type(n.Type)
	}
	rn.index()
	propVals, err := rn.propertyValues(props)
	if err != nil {
		return Report{}, err
	}
	rn.buildContexts(propVals)
	err = rn.runSources(ctx)
	return rn.report, err
}

type runner[T any] struct {
	g      Graph
	types  []NodeType[T]
	obs    Observer
	report Report

	byID map[string]int
	outs []map[string][]target // stream successors by node and output port, in edge order
	ncs  []NodeContext

	joins   map[int][]int    // the joins each source reaches, in topological order
	wired   [][]string       // the wired stream inputs of each join, in port order
	pending []map[string][]T // the items parked at each join for the current source item

	source string // id of the source being run
	item   int    // index of the item being run
	failed bool   // whether the current source item has a failure, handled or not
}

// target is the input port (an instance name for a repeatable input) of a
// stream successor.
type target struct {
	node int
	port string
}

// index resolves node ids, collects the stream successors of every node by
// output port, and prepares the joins.
func (rn *runner[T]) index() {
	rn.byID = make(map[string]int, len(rn.g.Nodes))
	for i, n := range rn.g.Nodes {
		rn.byID[n.ID] = i
	}
	rn.outs = make([]map[string][]target, len(rn.g.Nodes))
	rn.wired = make([][]string, len(rn.g.Nodes))
	for _, e := range rn.g.Edges {
		from, okFrom := rn.byID[e.From.Node]
		to, okTo := rn.byID[e.To.Node]
		if !okFrom || !okTo {
			continue // Validate refuses such graphs; never attach to node 0
		}
		if p, _ := findPort(rn.types[from].Outputs, e.From.Port); p.Stream {
			if rn.outs[from] == nil {
				rn.outs[from] = map[string][]target{}
			}
			rn.outs[from][p.Name] = append(rn.outs[from][p.Name], target{node: to, port: e.To.Port})
			if !slices.Contains(rn.wired[to], e.To.Port) {
				rn.wired[to] = append(rn.wired[to], e.To.Port)
			}
		}
	}
	rn.indexJoins()
}

// indexJoins orders each join's wired inputs, makes its pending set, and
// lists the joins each source reaches in topological order.
func (rn *runner[T]) indexJoins() {
	rn.pending = make([]map[string][]T, len(rn.g.Nodes))
	var joins []int
	for _, i := range rn.topoOrder() {
		if !IsJoin(rn.types[i]) {
			continue
		}
		joins = append(joins, i)
		ports := rn.types[i].Inputs
		slices.SortFunc(rn.wired[i], func(a, b string) int {
			pa, na := inputOrder(ports, a)
			pb, nb := inputOrder(ports, b)
			return cmp.Or(cmp.Compare(pa, pb), cmp.Compare(na, nb))
		})
		rn.pending[i] = map[string][]T{}
	}
	rn.joins = map[int][]int{}
	for i, t := range rn.types {
		if t.Role == RoleSource {
			reached := rn.reachable(i)
			rn.joins[i] = slices.DeleteFunc(slices.Clone(joins), func(j int) bool { return !reached[j] })
		}
	}
}

// inputOrder returns the sort key of input name among ports: the index of
// its port, then its instance number (0 for a plain port).
func inputOrder(ports []Port, name string) (port, n int) {
	group := name
	if p, ok := findPort(ports, name); !ok || p.Repeat {
		group, n, _ = InstanceGroup(name)
	}
	return slices.IndexFunc(ports, func(p Port) bool { return p.Name == group }), n
}

// successors returns node i's stream successors, output by output in the
// type's port order, each in edge order.
func (rn *runner[T]) successors(i int) []target {
	var out []target
	for _, p := range rn.types[i].Outputs {
		out = append(out, rn.outs[i][p.Name]...)
	}
	return out
}

// topoOrder returns the nodes in an order where each comes after the nodes
// with a stream wire into it, ties in node order. Validate refuses cycles,
// so every node is in it.
func (rn *runner[T]) topoOrder() []int {
	indeg := make([]int, len(rn.g.Nodes))
	for i := range rn.g.Nodes {
		for _, s := range rn.successors(i) {
			indeg[s.node]++
		}
	}
	var queue, order []int
	for i, d := range indeg {
		if d == 0 {
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		order = append(order, i)
		for _, s := range rn.successors(i) {
			if indeg[s.node]--; indeg[s.node] == 0 {
				queue = append(queue, s.node)
			}
		}
	}
	return order
}

// reachable returns the nodes reached from node i along stream wires, i
// excluded.
func (rn *runner[T]) reachable(i int) map[int]bool {
	seen := map[int]bool{}
	stack := []int{i}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, s := range rn.successors(u) {
			if !seen[s.node] {
				seen[s.node] = true
				stack = append(stack, s.node)
			}
		}
	}
	return seen
}

// propertyValues resolves the value of every property node, by node index,
// and checks it as Registry.CheckPropertyValue does.
func (rn *runner[T]) propertyValues(props map[string]any) (map[int]any, error) {
	vals := map[int]any{}
	for i, n := range rn.g.Nodes {
		if rn.types[i].Role != RoleProperty {
			continue
		}
		name, _ := n.Settings["name"].(string)
		val, ok := props[name]
		if !ok {
			val = n.Settings["default"]
		}
		if val == nil {
			return nil, fmt.Errorf("property %q: %w", name, ErrMissingProperty)
		}
		if err := checkPropertyValue(rn.types[i], n, val); err != nil {
			if errors.Is(err, ErrEmptyPick) {
				// an empty pick counts as no value
				return nil, fmt.Errorf("property %q: %w (%w)", name, ErrMissingProperty, err)
			}
			return nil, fmt.Errorf("property %q: %w", name, err)
		}
		vals[i] = val
	}
	return vals, nil
}

// buildContexts prepares each node's settings (defaults applied) and value
// inputs (from the wired property, else the inline value). A wired optional
// input also replaces the setting it shadows.
func (rn *runner[T]) buildContexts(propVals map[int]any) {
	rn.ncs = make([]NodeContext, len(rn.g.Nodes))
	for i := range rn.g.Nodes {
		rn.ncs[i] = rn.baseContext(i)
	}
	for _, e := range rn.g.Edges {
		from, okFrom := rn.byID[e.From.Node]
		to, okTo := rn.byID[e.To.Node]
		if !okFrom || !okTo {
			continue
		}
		if v, ok := propVals[from]; ok {
			rn.setInput(to, e.To.Port, v)
		}
	}
}

// setInput gives node i the wired value v on its value input port; on an
// optional input v also replaces the setting of the same name.
func (rn *runner[T]) setInput(i int, port string, v any) {
	rn.ncs[i].Values[port] = v
	if p, _ := findPort(rn.types[i].Inputs, port); p.Optional {
		rn.ncs[i].Settings[port] = v
	}
}

// baseContext returns node i's context with defaults applied, inactive
// settings left out and inline values set; wired property values are added by
// the caller.
func (rn *runner[T]) baseContext(i int) NodeContext {
	n := rn.g.Nodes[i]
	nc := NodeContext{NodeID: n.ID, Settings: map[string]any{}, Values: map[string]any{}}
	for _, s := range rn.types[i].Settings {
		if !SettingActive(rn.types[i], n.Settings, s) {
			continue
		}
		if v := n.Settings[s.Name]; v != nil {
			nc.Settings[s.Name] = v
		} else if s.Default != nil {
			nc.Settings[s.Name] = s.Default
		}
	}
	for _, p := range rn.types[i].Inputs {
		if !p.Stream && n.Inputs[p.Name] != nil {
			nc.Values[p.Name] = n.Inputs[p.Name]
		}
	}
	return nc
}

// callContext returns node i's context with its own copies of the maps and of
// the list values in them, so a node cannot affect other calls, the graph's
// stored settings and values, the property values or the type's defaults by
// mutating them.
func (rn *runner[T]) callContext(i int) NodeContext {
	nc := rn.ncs[i]
	nc.Settings = cloneValues(nc.Settings)
	nc.Values = cloneValues(nc.Values)
	return nc
}

// cloneValues returns a copy of m with its list values copied too.
func cloneValues(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneList(v)
	}
	return out
}

// cloneList returns a copy of a []string or []any value, so a node changing
// its list in place does not change the stored value, the property value or
// the type's default; other values are returned as they are.
func cloneList(v any) any {
	switch l := v.(type) {
	case []string:
		return slices.Clone(l)
	case []any:
		return slices.Clone(l)
	}
	return v
}

// notify sends ev, stamped with the current source and item, to the observer.
func (rn *runner[T]) notify(ev Event) {
	if rn.obs != nil {
		ev.Source, ev.Item = rn.source, rn.item
		rn.obs(ev)
	}
}

func (rn *runner[T]) fail(nodeID string, err error, handled bool) {
	rn.failed = true
	rn.report.Errors = append(rn.report.Errors,
		ItemError{Source: rn.source, Item: rn.item, NodeID: nodeID, Err: err, Handled: handled})
	rn.notify(Event{Kind: ItemFailed, NodeID: nodeID, Err: err, Handled: handled})
}

func (rn *runner[T]) runSources(ctx context.Context) error {
	for i, t := range rn.types {
		if t.Role != RoleSource {
			continue
		}
		if err := rn.runSource(ctx, i); err != nil {
			return err
		}
	}
	return nil
}

// runSource runs source node i and routes each entry it emits, one item to
// its end before the next. A whole-source failure is recorded as item -1.
func (rn *runner[T]) runSource(ctx context.Context, i int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id := rn.g.Nodes[i].ID
	rn.source, rn.item = id, -1
	entries, err := rn.types[i].Emit(ctx, rn.callContext(i))
	if err != nil {
		rn.fail(id, err, false)
		return ctx.Err()
	}
	rn.report.Items += len(entries)
	for k, en := range entries {
		rn.startItem(i, k)
		if err := rn.forward(ctx, i, en.Item, en.Out, en.Err); err != nil {
			return err
		}
		if err := rn.runJoins(ctx, i); err != nil {
			return err
		}
		rn.notify(Event{Kind: ItemFinished})
	}
	return nil
}

// startItem starts item k of source node i: no failure yet, nothing parked.
func (rn *runner[T]) startItem(i, k int) {
	rn.item, rn.failed = k, false
	for _, j := range rn.joins[i] {
		clear(rn.pending[j])
	}
	rn.notify(Event{Kind: ItemStarted})
}

// runJoins runs the joins source node i reaches, in topological order, on the
// items parked for them by the current source item.
func (rn *runner[T]) runJoins(ctx context.Context, i int) error {
	for _, j := range rn.joins[i] {
		if err := rn.join(ctx, j); err != nil {
			return err
		}
	}
	return nil
}

// join calls join node j with one parked item per wired input and forwards
// its result. A join with no parked item is skipped: the source item went
// another way. An input with more than one item, or with none while another
// input got one and the source item has no failure yet, is recorded as an
// unhandled failure instead.
func (rn *runner[T]) join(ctx context.Context, j int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(rn.pending[j]) == 0 {
		return nil // routing, not failure: no input got the item
	}
	in, missing, failure := rn.parked(j)
	id := rn.g.Nodes[j].ID
	switch {
	case failure != nil:
		rn.fail(id, failure, false)
		return nil
	case missing != "" && rn.failed:
		return nil // the earlier failure explains the missing item
	case missing != "":
		rn.fail(id, fmt.Errorf("input %q got no item", missing), false)
		return nil
	}
	item, out, err := rn.types[j].Combine(ctx, rn.callContext(j), in)
	return rn.forward(ctx, j, item, out, err)
}

// parked returns the items parked at join j, one per wired input. Otherwise
// it returns the failure of the first input with more than one item, else the
// first input with none.
func (rn *runner[T]) parked(j int) (in map[string]T, missing string, failure error) {
	got := rn.pending[j]
	for _, name := range rn.wired[j] {
		if c := len(got[name]); c > 1 {
			return nil, "", fmt.Errorf("input %q got %d items for one source item", name, c)
		}
	}
	in = make(map[string]T, len(rn.wired[j]))
	for _, name := range rn.wired[j] {
		if len(got[name]) == 0 {
			return nil, name, nil
		}
		in[name] = got[name][0]
	}
	return in, "", nil
}

// visit runs node to.node on item and then its successors; at a join it
// parks the item under the input to.port instead (see runJoins). Only a done
// context is returned as an error; node failures are recorded.
func (rn *runner[T]) visit(ctx context.Context, to target, item T) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	i := to.node
	if IsJoin(rn.types[i]) {
		rn.pending[i][to.port] = append(rn.pending[i][to.port], item)
		return nil
	}
	t, nc := rn.types[i], rn.callContext(i)
	var out string
	var err error
	if t.Role == RoleSink {
		err = t.Consume(ctx, nc, item)
	} else {
		item, out, err = t.Process(ctx, nc, item)
	}
	return rn.forward(ctx, i, item, out, err)
}

// forward routes node i's result (item, the output it named and its error)
// and visits the successors on the output the item takes. A failure is
// recorded without a NodeDone; when ctx is done after it, the run stops before
// any successor runs.
func (rn *runner[T]) forward(ctx context.Context, i int, item T, out string, err error) error {
	id := rn.g.Nodes[i].ID
	port, handled, failure := rn.route(i, out, err)
	if failure != nil {
		rn.fail(id, failure, handled)
		if err := ctx.Err(); err != nil {
			return err
		}
	} else {
		rn.notify(Event{Kind: NodeDone, NodeID: id})
	}
	for _, next := range rn.outs[i][port] {
		if err := rn.visit(ctx, next, item); err != nil {
			return err
		}
	}
	return nil
}

// route applies the routing rules (see NodeType) to node i's result. It
// returns the output port the item continues on ("" when its path ends),
// whether the failure is handled, and the failure to record (nil when none).
func (rn *runner[T]) route(i int, out string, err error) (port string, handled bool, failure error) {
	if err == nil {
		port, failure = rn.routeItem(i, out)
		return port, false, failure
	}
	return rn.routeFailure(i, out, err)
}

// routeItem is rule 1: an item without an error takes the named output, or
// the default output; naming an unknown or an error output is a node bug. A
// sink has no outputs, so its items take none.
func (rn *runner[T]) routeItem(i int, out string) (string, error) {
	outputs := rn.types[i].Outputs
	if out == "" {
		p, _ := defaultOutput(outputs)
		return p.Name, nil
	}
	p, ok := findPort(outputs, out)
	switch {
	case !ok || !p.Stream:
		return "", fmt.Errorf("node returned unknown output %q", out)
	case p.Error:
		return "", fmt.Errorf("node sent an item to error output %q without an error", out)
	}
	return p.Name, nil
}

// routeFailure is rules 2 and 3: a failed item continues on the error output
// it names, or on the node's first one when it names none, while that output
// has a wire; otherwise its path ends and the failure is unhandled.
func (rn *runner[T]) routeFailure(i int, out string, err error) (port string, handled bool, failure error) {
	outputs := rn.types[i].Outputs
	target, ok := firstErrorOutput(outputs)
	if out != "" {
		target, ok = findPort(outputs, out)
		ok = ok && target.Stream && target.Error
	}
	if !ok || len(rn.outs[i][target.Name]) == 0 {
		return "", false, err
	}
	return target.Name, true, err
}
