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
// apply.
type Event struct {
	Kind   EventKind
	Source string
	Item   int
	NodeID string
	Err    error
}

// Observer receives events while a graph runs. It may be nil.
type Observer func(Event)

// ItemError is a node failure for one item. Item is -1 when the source itself
// failed to emit.
type ItemError struct {
	Source string
	Item   int
	NodeID string
	Err    error
}

// Report summarises a run: the number of items emitted by all sources and the
// failures.
type Report struct {
	Items  int
	Errors []ItemError
}

// Failed reports whether any node failed.
func (r Report) Failed() bool { return len(r.Errors) > 0 }

// Run validates g and runs it: sources in node order, each item pushed depth
// first through the outgoing stream edges, in edge order, before the next
// item starts. props supplies property values by name. A node error is
// recorded in the report and ends that item's path only. When ctx is done the
// run stops before the next node call, or after a node call that failed with
// ctx done, and returns ctx.Err() with the report so far.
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
	outs [][]int // stream successors by node, in edge order
	ncs  []NodeContext

	source string // id of the source being run
	item   int    // index of the item being run
}

// index resolves node ids and collects the stream successors of every node.
func (rn *runner[T]) index() {
	rn.byID = make(map[string]int, len(rn.g.Nodes))
	for i, n := range rn.g.Nodes {
		rn.byID[n.ID] = i
	}
	rn.outs = make([][]int, len(rn.g.Nodes))
	for _, e := range rn.g.Edges {
		from, okFrom := rn.byID[e.From.Node]
		to, okTo := rn.byID[e.To.Node]
		if !okFrom || !okTo {
			continue // Validate refuses such graphs; never attach to node 0
		}
		if p, _ := findPort(rn.types[from].Outputs, e.From.Port); p.Stream {
			rn.outs[from] = append(rn.outs[from], to)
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

// baseContext returns node i's context with defaults applied and inline
// values set; wired property values are added by the caller.
func (rn *runner[T]) baseContext(i int) NodeContext {
	n := rn.g.Nodes[i]
	nc := NodeContext{NodeID: n.ID, Settings: map[string]any{}, Values: map[string]any{}}
	for _, s := range rn.types[i].Settings {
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

func (rn *runner[T]) notify(kind EventKind, nodeID string, err error) {
	if rn.obs != nil {
		rn.obs(Event{Kind: kind, Source: rn.source, Item: rn.item, NodeID: nodeID, Err: err})
	}
}

func (rn *runner[T]) fail(nodeID string, err error) {
	rn.report.Errors = append(rn.report.Errors, ItemError{Source: rn.source, Item: rn.item, NodeID: nodeID, Err: err})
	rn.notify(ItemFailed, nodeID, err)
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

func (rn *runner[T]) runSource(ctx context.Context, i int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id := rn.g.Nodes[i].ID
	rn.source, rn.item = id, -1
	items, err := rn.types[i].Emit(ctx, rn.callContext(i))
	if err != nil {
		rn.fail(id, err)
		return nil
	}
	rn.report.Items += len(items)
	for k, it := range items {
		rn.item = k
		rn.notify(ItemStarted, "", nil)
		rn.notify(NodeDone, id, nil)
		for _, next := range rn.outs[i] {
			if err := rn.visit(ctx, next, it); err != nil {
				return err
			}
		}
		rn.notify(ItemFinished, "", nil)
	}
	return nil
}

// visit runs node i on item and then its successors. Only a done context is
// returned as an error; node errors are recorded and end the path.
func (rn *runner[T]) visit(ctx context.Context, i int, item T) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t, nc, id := rn.types[i], rn.callContext(i), rn.g.Nodes[i].ID
	var err error
	if t.Role == RoleSink {
		err = t.Consume(ctx, nc, item)
	} else {
		item, err = t.Process(ctx, nc, item)
	}
	if err != nil {
		rn.fail(id, err)
		return ctx.Err()
	}
	rn.notify(NodeDone, id, nil)
	for _, next := range rn.outs[i] {
		if err := rn.visit(ctx, next, item); err != nil {
			return err
		}
	}
	return nil
}
