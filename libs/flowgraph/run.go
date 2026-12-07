package flowgraph

import (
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
	outs []map[string][]int // stream successors by node and output port, in edge order
	ncs  []NodeContext

	source string // id of the source being run
	item   int    // index of the item being run
}

// index resolves node ids and collects the stream successors of every node,
// by output port.
func (rn *runner[T]) index() {
	rn.byID = make(map[string]int, len(rn.g.Nodes))
	for i, n := range rn.g.Nodes {
		rn.byID[n.ID] = i
	}
	rn.outs = make([]map[string][]int, len(rn.g.Nodes))
	for _, e := range rn.g.Edges {
		from, okFrom := rn.byID[e.From.Node]
		to, okTo := rn.byID[e.To.Node]
		if !okFrom || !okTo {
			continue // Validate refuses such graphs; never attach to node 0
		}
		if p, _ := findPort(rn.types[from].Outputs, e.From.Port); p.Stream {
			if rn.outs[from] == nil {
				rn.outs[from] = map[string][]int{}
			}
			rn.outs[from][p.Name] = append(rn.outs[from][p.Name], to)
		}
	}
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
		rn.item = k
		rn.notify(Event{Kind: ItemStarted})
		if err := rn.forward(ctx, i, en.Item, en.Out, en.Err); err != nil {
			return err
		}
		rn.notify(Event{Kind: ItemFinished})
	}
	return nil
}

// visit runs node i on item and then its successors. Only a done context is
// returned as an error; node failures are recorded.
func (rn *runner[T]) visit(ctx context.Context, i int, item T) error {
	if err := ctx.Err(); err != nil {
		return err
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
