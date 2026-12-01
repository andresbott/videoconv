package flowgraph

import (
	"fmt"
	"slices"
)

// Validate checks g against the registered types and returns one Problem per
// broken rule, or nil when the graph is valid. It also reports empty or
// duplicate node and edge IDs and edges naming a node that does not exist.
func (r *Registry[T]) Validate(g Graph) []Problem {
	v := newValidator(r, g)
	v.checkIDs()
	v.checkNodes()
	v.resolveEdges()
	v.checkCycles()
	v.checkValueInputs()
	v.checkStreamWiring()
	v.checkProperties()
	v.checkReachability()
	v.checkEnds()
	v.checkDuplicateProperties()
	return v.problems
}

// wire is an edge whose ports and socket types have been checked.
type wire struct {
	idx      int // index into Graph.Edges
	from, to int // node indexes
	fromPort Port
	toPort   Port
}

type validator[T any] struct {
	g        Graph
	types    []NodeType[T]
	known    []bool
	wires    []wire
	problems []Problem
}

func newValidator[T any](r *Registry[T], g Graph) *validator[T] {
	v := &validator[T]{g: g, types: make([]NodeType[T], len(g.Nodes)), known: make([]bool, len(g.Nodes))}
	for i, n := range g.Nodes {
		v.types[i], v.known[i] = r.Type(n.Type)
	}
	return v
}

func (v *validator[T]) add(pointer, format string, args ...any) {
	v.problems = append(v.problems, Problem{Pointer: pointer, Msg: fmt.Sprintf(format, args...)})
}

func nodePtr(i int) string { return fmt.Sprintf("/nodes/%d", i) }

func findPort(ports []Port, name string) (Port, bool) {
	for _, p := range ports {
		if p.Name == name {
			return p, true
		}
	}
	return Port{}, false
}

// nodeIndex returns the index of the node with the given id, or -1.
func (v *validator[T]) nodeIndex(id string) int {
	return slices.IndexFunc(v.g.Nodes, func(n Node) bool { return n.ID == id })
}

// checkIDs reports empty and duplicate node and edge ids, on the later entry.
func (v *validator[T]) checkIDs() {
	seen := map[string]bool{}
	for i, n := range v.g.Nodes {
		v.checkID(seen, n.ID, nodePtr(i)+"/id", "node")
	}
	seen = map[string]bool{}
	for j, e := range v.g.Edges {
		v.checkID(seen, e.ID, fmt.Sprintf("/edges/%d/id", j), "edge")
	}
}

func (v *validator[T]) checkID(seen map[string]bool, id, ptr, what string) {
	switch {
	case id == "":
		v.add(ptr, "%s id is empty", what)
	case seen[id]:
		v.add(ptr, "%s id %q is already used", what, id)
	}
	seen[id] = true
}

// checkNodes reports unknown node types and bad settings.
func (v *validator[T]) checkNodes() {
	for i, n := range v.g.Nodes {
		if !v.known[i] {
			v.add(nodePtr(i)+"/type", "unknown node type %q", n.Type)
			continue
		}
		for _, s := range v.types[i].Settings {
			v.checkSetting(i, s)
		}
	}
}

func (v *validator[T]) checkSetting(i int, s Setting) {
	val := v.g.Nodes[i].Settings[s.Name]
	ptr := nodePtr(i) + "/settings/" + s.Name
	if val == nil {
		if s.Required {
			v.add(ptr, "setting %q is required", s.Name)
		}
		return
	}
	if s.Kind == KindValue {
		if vt := propertyType(v.types[i], v.g.Nodes[i]); !vt.Accepts(val) {
			v.add(ptr, "setting %q: expected %s, got %T", s.Name, vt, val)
		}
		return
	}
	if err := checkSettingValue(s, val); err != nil {
		v.add(ptr, "setting %q: %s", s.Name, err)
		return
	}
	if str, ok := val.(string); ok && str == "" && s.Required && (s.Kind == KindText || s.Kind == KindPath) {
		v.add(ptr, "setting %q is required", s.Name)
	}
}

func checkSettingValue(s Setting, val any) error {
	switch s.Kind {
	case KindText, KindPath:
		if _, ok := val.(string); !ok {
			return fmt.Errorf("expected text, got %T", val)
		}
	case KindBool:
		if _, ok := val.(bool); !ok {
			return fmt.Errorf("expected true or false, got %T", val)
		}
	case KindNumber:
		if !isNumber(val) {
			return fmt.Errorf("expected a number, got %T", val)
		}
	case KindSelect:
		str, ok := val.(string)
		if !ok || !slices.Contains(s.Options, str) {
			return fmt.Errorf("expected one of %v, got %v", s.Options, val)
		}
	case KindTextList:
		if !isTextList(val) {
			return fmt.Errorf("expected a list of text, got %v", val)
		}
	default:
		return fmt.Errorf("unknown kind %q", s.Kind)
	}
	return nil
}

func isNumber(val any) bool {
	switch val.(type) {
	case float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	}
	return false
}

func isTextList(val any) bool {
	switch l := val.(type) {
	case []string:
		return true
	case []any:
		return !slices.ContainsFunc(l, func(x any) bool { _, ok := x.(string); return !ok })
	}
	return false
}

// resolveEdges reports miswired edges and collects the sound ones as wires.
func (v *validator[T]) resolveEdges() {
	for j, e := range v.g.Edges {
		from, to := v.nodeIndex(e.From.Node), v.nodeIndex(e.To.Node)
		if from < 0 || to < 0 {
			v.add(fmt.Sprintf("/edges/%d", j), "edge names a node that does not exist")
			continue
		}
		if !v.known[from] || !v.known[to] {
			continue // unknown types are already reported
		}
		out, okOut := findPort(v.types[from].Outputs, e.From.Port)
		if okOut && v.types[from].Role == RoleProperty {
			out.Type = string(propertyType(v.types[from], v.g.Nodes[from]))
		}
		in, okIn := findPort(v.types[to].Inputs, e.To.Port)
		switch {
		case !okOut:
			v.add(fmt.Sprintf("/edges/%d", j), "%q is not an output port of node %q", e.From.Port, e.From.Node)
		case !okIn:
			v.add(fmt.Sprintf("/edges/%d", j), "%q is not an input port of node %q", e.To.Port, e.To.Node)
		case out.Stream != in.Stream || out.Type != in.Type:
			v.add(fmt.Sprintf("/edges/%d", j), "cannot connect %s to %s", out.Type, in.Type)
		default:
			v.wires = append(v.wires, wire{idx: j, from: from, to: to, fromPort: out, toPort: in})
		}
	}
}

// checkCycles reports each edge that closes a cycle, found by depth-first
// search in node order, following edges in edge order.
func (v *validator[T]) checkCycles() {
	const (
		fresh = iota
		active
		done
	)
	state := make([]int, len(v.g.Nodes))
	var visit func(u int)
	visit = func(u int) {
		state[u] = active
		for _, w := range v.wires {
			if w.from != u {
				continue
			}
			switch state[w.to] {
			case active:
				v.add(fmt.Sprintf("/edges/%d", w.idx), "edge closes a cycle")
			case fresh:
				visit(w.to)
			}
		}
		state[u] = done
	}
	for i := range v.g.Nodes {
		if state[i] == fresh {
			visit(i)
		}
	}
}

// incoming returns the wires that end at the given input port.
func (v *validator[T]) incoming(node int, port string) []wire {
	var out []wire
	for _, w := range v.wires {
		if w.to == node && w.toPort.Name == port {
			out = append(out, w)
		}
	}
	return out
}

func (v *validator[T]) outgoing(node int) []wire {
	var out []wire
	for _, w := range v.wires {
		if w.from == node {
			out = append(out, w)
		}
	}
	return out
}

// checkValueInputs reports value inputs with several wires, with neither a
// wire nor an inline value, or with an inline value of the wrong type.
func (v *validator[T]) checkValueInputs() {
	for i := range v.g.Nodes {
		if !v.known[i] {
			continue
		}
		for _, p := range v.types[i].Inputs {
			if !p.Stream {
				v.checkValueInput(i, p)
			}
		}
	}
}

func (v *validator[T]) checkValueInput(i int, p Port) {
	in := v.incoming(i, p.Name)
	for _, w := range in[min(1, len(in)):] {
		v.add(fmt.Sprintf("/edges/%d", w.idx), "value input %q has more than one wire", p.Name)
	}
	ptr := nodePtr(i) + "/inputs/" + p.Name
	inline := v.g.Nodes[i].Inputs[p.Name]
	switch {
	case len(in) == 0 && inline == nil:
		v.add(ptr, "value input %q has no wire and no value", p.Name)
	case inline != nil && !ValueType(p.Type).Accepts(inline):
		v.add(ptr, "value input %q: expected %s, got %T", p.Name, p.Type, inline)
	}
}

// checkStreamWiring reports unwired stream inputs, and unwired stream outputs
// of nodes that are not sinks.
func (v *validator[T]) checkStreamWiring() {
	for i := range v.g.Nodes {
		if !v.known[i] {
			continue
		}
		t := v.types[i]
		for _, p := range t.Inputs {
			if p.Stream && len(v.incoming(i, p.Name)) == 0 {
				v.add(nodePtr(i), "stream input %q is not connected", p.Name)
			}
		}
		for _, p := range t.Outputs {
			if p.Stream && t.Role != RoleSink && !v.hasOutgoing(i, p.Name) {
				v.add(nodePtr(i), "stream output %q is not connected", p.Name)
			}
		}
	}
}

func (v *validator[T]) hasOutgoing(node int, port string) bool {
	return slices.ContainsFunc(v.wires, func(w wire) bool { return w.from == node && w.fromPort.Name == port })
}

// checkProperties reports property nodes that feed nothing.
func (v *validator[T]) checkProperties() {
	for i := range v.g.Nodes {
		if v.known[i] && v.types[i].Role == RoleProperty && len(v.outgoing(i)) == 0 {
			v.add(nodePtr(i), "property is not connected to anything")
		}
	}
}

// checkReachability reports sources from which no sink can be reached along
// stream edges.
func (v *validator[T]) checkReachability() {
	for i := range v.g.Nodes {
		if v.known[i] && v.types[i].Role == RoleSource && !v.reachesSink(i) {
			v.add(nodePtr(i), "source does not reach a sink")
		}
	}
}

func (v *validator[T]) reachesSink(start int) bool {
	seen := map[int]bool{start: true}
	queue := []int{start}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, w := range v.outgoing(u) {
			if !w.fromPort.Stream || seen[w.to] {
				continue
			}
			if v.types[w.to].Role == RoleSink {
				return true
			}
			seen[w.to] = true
			queue = append(queue, w.to)
		}
	}
	return false
}

// checkEnds reports a graph without any source or without any sink.
func (v *validator[T]) checkEnds() {
	has := map[Role]bool{}
	for i := range v.g.Nodes {
		if v.known[i] {
			has[v.types[i].Role] = true
		}
	}
	if !has[RoleSource] {
		v.add("", "graph has no source")
	}
	if !has[RoleSink] {
		v.add("", "graph has no sink")
	}
}

// checkDuplicateProperties reports property nodes reusing a name, on the
// later node.
func (v *validator[T]) checkDuplicateProperties() {
	seen := map[string]bool{}
	for i, n := range v.g.Nodes {
		if !v.known[i] || v.types[i].Role != RoleProperty {
			continue
		}
		name, _ := n.Settings["name"].(string)
		if name == "" {
			continue
		}
		if seen[name] {
			v.add(nodePtr(i)+"/settings/name", "property name %q is already used", name)
		}
		seen[name] = true
	}
}
