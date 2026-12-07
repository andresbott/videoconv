package flowgraph

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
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
	v.checkJoinSources()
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
	unwired  map[int]bool // nodes with a reported unwired required stream input
	problems []Problem
}

func newValidator[T any](r *Registry[T], g Graph) *validator[T] {
	v := &validator[T]{g: g, types: make([]NodeType[T], len(g.Nodes)), known: make([]bool, len(g.Nodes)),
		unwired: map[int]bool{}}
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

// defaultOutput returns the default output among ports: the first stream
// port that is not an error output.
func defaultOutput(ports []Port) (Port, bool) {
	for _, p := range ports {
		if p.Stream && !p.Error {
			return p, true
		}
	}
	return Port{}, false
}

// firstErrorOutput returns the first error output among ports.
func firstErrorOutput(ports []Port) (Port, bool) {
	for _, p := range ports {
		if p.Stream && p.Error {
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

// checkNodes reports unknown node types, bad settings and list properties
// without options.
func (v *validator[T]) checkNodes() {
	for i, n := range v.g.Nodes {
		if !v.known[i] {
			v.add(nodePtr(i)+"/type", "unknown node type %q", n.Type)
			continue
		}
		for _, s := range v.types[i].Settings {
			if v.wiredOptional(i, s.Name) {
				continue // the wire replaces the setting
			}
			if !SettingActive(v.types[i], n.Settings, s) {
				continue // an inactive setting is not required and not checked
			}
			v.checkSetting(i, s)
		}
		v.checkPropertyOptions(i)
	}
}

// checkPropertyOptions reports a list property node i without a non-blank
// option, as no value could be picked. Options that are not a list of text
// are already reported by checkSetting.
func (v *validator[T]) checkPropertyOptions(i int) {
	n := v.g.Nodes[i]
	if v.types[i].Role != RoleProperty || propertyType(v.types[i], n) != List {
		return
	}
	val := n.Settings[PropertyOptionsSetting]
	options, ok := textItems(val)
	if val != nil && !ok {
		return
	}
	if !slices.ContainsFunc(options, func(o string) bool { return strings.TrimSpace(o) != "" }) {
		v.add(nodePtr(i)+"/settings/"+PropertyOptionsSetting, "a list property needs at least one option")
	}
}

// wiredOptional reports whether node i has an optional value input with the
// given name and an edge ends at it. An optional stream input (a repeatable
// one) shadows no setting. It reads the raw edges, as it runs before
// resolveEdges: a bad edge is reported there.
func (v *validator[T]) wiredOptional(i int, name string) bool {
	if p, ok := findPort(v.types[i].Inputs, name); !ok || !p.Optional || p.Stream {
		return false
	}
	id := v.g.Nodes[i].ID
	return slices.ContainsFunc(v.g.Edges, func(e Edge) bool { return e.To.Node == id && e.To.Port == name })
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
		if err := checkPropertyValue(v.types[i], v.g.Nodes[i], val); err != nil {
			v.add(ptr, "setting %q: %s", s.Name, err)
		}
		return
	}
	if err := checkSettingValue(s, val); err != nil {
		v.add(ptr, "setting %q: %s", s.Name, err)
		return
	}
	if s.Required && isEmpty(s, val) {
		v.add(ptr, "setting %q is required", s.Name)
	}
}

// isEmpty reports whether val, already of s's kind, counts as no value: an
// empty string for text and path, an empty list for textList and multiSelect.
func isEmpty(s Setting, val any) bool {
	switch s.Kind {
	case KindText, KindPath:
		return val == ""
	case KindTextList, KindMultiSelect:
		l, _ := textItems(val)
		return len(l) == 0
	}
	return false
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
		f, ok := toFloat(val)
		if !ok {
			return fmt.Errorf("expected a number, got %T", val)
		}
		return checkNumber(s, f)
	case KindSelect:
		str, ok := val.(string)
		if !ok || !slices.Contains(s.Options, str) {
			return fmt.Errorf("expected one of %v, got %v", s.Options, val)
		}
	case KindTextList:
		if _, ok := textItems(val); !ok {
			return fmt.Errorf("expected a list of text, got %v", val)
		}
	case KindMultiSelect:
		return checkMultiSelect(s, val)
	default:
		return fmt.Errorf("unknown kind %q", s.Kind)
	}
	return nil
}

// checkNumber returns why f breaks s's range or whole-number rule, or nil.
func checkNumber(s Setting, f float64) error {
	switch {
	case s.Min != nil && s.Max != nil && (f < *s.Min || f > *s.Max):
		return fmt.Errorf("must be between %v and %v, got %v", *s.Min, *s.Max, f)
	case s.Min != nil && f < *s.Min:
		return fmt.Errorf("must be at least %v, got %v", *s.Min, f)
	case s.Max != nil && f > *s.Max:
		return fmt.Errorf("must be at most %v, got %v", *s.Max, f)
	case s.Integer && f != math.Trunc(f):
		return fmt.Errorf("must be a whole number, got %v", f)
	}
	return nil
}

func isNumber(val any) bool {
	_, ok := toFloat(val)
	return ok
}

// toFloat returns val as a float64 when it is a float64 (as JSON decodes a
// number) or any other Go number type (as a Go default holds one).
func toFloat(val any) (float64, bool) {
	switch x := val.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

// textItems returns the strings of val when it is a []string or a []any
// holding only strings.
func textItems(val any) ([]string, bool) {
	switch l := val.(type) {
	case []string:
		return l, true
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			str, ok := x.(string)
			if !ok {
				return nil, false
			}
			out = append(out, str)
		}
		return out, true
	}
	return nil, false
}

func checkMultiSelect(s Setting, val any) error {
	l, ok := textItems(val)
	if !ok || slices.ContainsFunc(l, func(x string) bool { return !slices.Contains(s.Options, x) }) {
		return fmt.Errorf("expected a list of values from %v, got %v", s.Options, val)
	}
	return nil
}

// resolveEdges reports miswired edges and collects the sound ones as wires.
// An edge into an instance of a repeatable input gets the group's port named
// after the instance (see InputPort).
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
		out, okOut := v.outputPort(from, e.From.Port)
		in, okIn := InputPort(v.types[to].Inputs, e.To.Port)
		in.Type = PortType(v.types[to], v.g.Nodes[to], in)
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

// outputPort returns the output port name of node i with its type resolved for
// the node: a property's value output takes the node's own type (see
// propertyType), any other port its PortType. The registry refuses TypeFrom on
// value ports, so the two rules never meet.
func (v *validator[T]) outputPort(i int, name string) (Port, bool) {
	t, n := v.types[i], v.g.Nodes[i]
	p, ok := findPort(t.Outputs, name)
	if !ok {
		return p, false
	}
	if t.Role == RoleProperty {
		p.Type = string(propertyType(t, n))
	} else {
		p.Type = PortType(t, n, p)
	}
	return p, true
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
// wire nor an inline value, or with an inline value of the wrong type, and
// optional inputs with an inline value. An unwired optional input is fine:
// its setting applies.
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
	if p.Optional {
		if inline != nil {
			v.add(ptr, "optional input %q takes no inline value; use the %q setting", p.Name, p.Name)
		}
		return
	}
	switch {
	case len(in) == 0 && inline == nil:
		v.add(ptr, "value input %q has no wire and no value", p.Name)
	case inline != nil && !ValueType(p.Type).Accepts(inline):
		v.add(ptr, "value input %q: expected %s, got %T", p.Name, p.Type, inline)
	}
}

// checkStreamWiring reports unwired stream inputs, and unwired stream outputs
// of nodes that are not sinks. An error output may stay unwired: a failure
// sent there then ends the item's path, as on a node without one. A
// repeatable input is checked as a group (see checkGroup).
func (v *validator[T]) checkStreamWiring() {
	for i := range v.g.Nodes {
		if !v.known[i] {
			continue
		}
		t := v.types[i]
		for _, p := range t.Inputs {
			switch {
			case !p.Stream:
			case p.Repeat:
				v.checkGroup(i, p)
			default:
				v.checkStreamInput(i, p, IsJoin(t))
			}
		}
		for _, p := range t.Outputs {
			if p.Stream && !p.Error && t.Role != RoleSink && !v.hasOutgoing(i, p.Name) {
				v.add(nodePtr(i), "stream output %q is not connected", p.Name)
			}
		}
	}
}

// checkStreamInput reports a plain stream input p of node i without a wire
// and, when the node is a join, each wire after the first, on that wire: a
// join takes one item per input for each source item, while any other node
// takes every item that arrives (a fan-in).
func (v *validator[T]) checkStreamInput(i int, p Port, join bool) {
	in := v.incoming(i, p.Name)
	if len(in) == 0 {
		v.add(nodePtr(i), "stream input %q is not connected", p.Name)
		v.unwired[i] = true
		return
	}
	if !join {
		return
	}
	for _, w := range in[1:] {
		v.add(fmt.Sprintf("/edges/%d", w.idx), "input %q has more than one wire", p.Name)
	}
}

// checkGroup reports a required repeatable input p of node i without a wired
// instance, and each wire after the first into one instance, on that wire.
func (v *validator[T]) checkGroup(i int, p Port) {
	var in []wire
	for _, w := range v.wires {
		if group, _, ok := InstanceGroup(w.toPort.Name); ok && w.to == i && w.toPort.Repeat && group == p.Name {
			in = append(in, w)
		}
	}
	if len(in) == 0 && !p.Optional {
		v.add(nodePtr(i), "stream input %q is not connected", p.Name)
		v.unwired[i] = true
	}
	seen := map[string]bool{}
	for _, w := range in {
		if seen[w.toPort.Name] {
			v.add(fmt.Sprintf("/edges/%d", w.idx), "input %q has more than one wire", w.toPort.Name)
		}
		seen[w.toPort.Name] = true
	}
}

// checkJoinSources reports a join node that a source reaches, along stream
// wires, on one of its wired stream inputs but not on another. The runner
// joins the items of one source item, so each source that reaches a join must
// reach all of its wired inputs; several sources may feed one join that way.
// A wired input that no source reaches does not count when an unwired
// required stream input upstream of it is reported already (by
// checkStreamWiring, which runs first): that problem explains it. Any other
// input no source reaches (behind a transform without a stream input, or a
// join whose optional inputs are all unwired) counts as reached by no source.
func (v *validator[T]) checkJoinSources() {
	for i := range v.g.Nodes {
		if v.known[i] && IsJoin(v.types[i]) && !v.sameSources(i) {
			v.add(nodePtr(i), "inputs come from different sources")
		}
	}
}

// sameSources reports whether the same sources reach each wired stream input
// of node i, leaving out an input no source reaches behind a reported
// unwired input.
func (v *validator[T]) sameSources(i int) bool {
	feeds := map[string][]int{} // wired stream input -> the nodes wired into it
	for _, w := range v.wires {
		if w.to == i && w.toPort.Stream {
			feeds[w.toPort.Name] = append(feeds[w.toPort.Name], w.from)
		}
	}
	var first map[int]bool
	for _, from := range feeds {
		sources, hitUnwired := v.sourcesReaching(from)
		if len(sources) == 0 && hitUnwired {
			continue
		}
		if first == nil {
			first = sources
		} else if !maps.Equal(first, sources) {
			return false
		}
	}
	return true
}

// sourcesReaching returns the source nodes from which one of the nodes in
// starts can be reached along stream wires, a start node included, and
// whether the walk met a node with a reported unwired required stream input.
func (v *validator[T]) sourcesReaching(starts []int) (sources map[int]bool, hitUnwired bool) {
	sources = map[int]bool{}
	seen := map[int]bool{}
	queue := slices.Clone(starts)
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		if seen[u] {
			continue
		}
		seen[u] = true
		if v.types[u].Role == RoleSource {
			sources[u] = true
		}
		hitUnwired = hitUnwired || v.unwired[u]
		for _, w := range v.wires {
			if w.to == u && w.fromPort.Stream {
				queue = append(queue, w.from)
			}
		}
	}
	return sources, hitUnwired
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
