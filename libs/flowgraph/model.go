package flowgraph

import "context"

// ValueType is the type of a plain value port. Stream ports use a
// consumer-defined type name instead.
type ValueType string

// The value types a value port may carry.
const (
	Text   ValueType = "text"
	Number ValueType = "number"
	Bool   ValueType = "bool"
	Path   ValueType = "path"
	// List is a list of strings.
	List ValueType = "list"
)

func (v ValueType) valid() bool {
	switch v {
	case Text, Number, Bool, Path, List:
		return true
	}
	return false
}

// Accepts reports whether val is a Go value of this type: a string for text
// and path, a bool for bool, a float64 or any Go int type for number, a
// []string or a []any holding only strings for list (an empty list too).
func (v ValueType) Accepts(val any) bool {
	switch v {
	case Text, Path:
		_, ok := val.(string)
		return ok
	case Bool:
		_, ok := val.(bool)
		return ok
	case Number:
		return isNumber(val)
	case List:
		_, ok := textItems(val)
		return ok
	}
	return false
}

// Port is an input or output socket of a node type. For a value port Type is
// one of the ValueTypes; for a stream port it is defined by the consumer.
// Name is unique among a type's inputs and among its outputs; an input and an
// output may share one.
type Port struct {
	Name, Label, Type string
	Stream            bool
	// Optional on a value input requires a setting of the same name whose kind
	// holds the port's type. The input shadows that setting: unwired, the
	// setting applies; wired, the wired value replaces the setting for the
	// run. An optional input takes no inline value. The wired value is written
	// over the setting after validation, so the setting's Options do not
	// constrain it: a node that relies on them must check the value itself.
	//
	// Optional on a repeatable stream input lets the group have no wired
	// instance; it shadows no setting. It is refused on a plain stream input
	// and on any output.
	Optional bool
	// Repeat makes a stream input a group of instances: a repeatable input
	// "p" stands for the inputs "p_1", "p_2", … (an underscore, then a whole
	// number ≥ 1 without a leading zero; see InstanceGroup and InputPort), each
	// of the group's type and taking at most one wire. "p" itself is not an
	// input. The group needs a wired instance unless it is Optional. Only a
	// transform's stream input can repeat, and such a transform is a join (see
	// IsJoin and NodeType.Combine) unless the group is a FanIn. No other input
	// may be named like one of the group's instances.
	Repeat bool
	// FanIn makes a repeatable stream input one fan-in drawn as instances: each
	// instance still takes one wire, but the node is no join. It sets Process,
	// and each item that arrives on any instance is processed on its own, so an
	// instance that gets no item fails nothing (the branches of a router may
	// meet there). The group must be the node's only stream input.
	FanIn bool
	// Error marks an error output and is only allowed on a stream output. A
	// node sends the items it fails there; while the port has a wire, such a
	// failure is handled and the item continues on it. The validator does not
	// require a wire on an error output.
	Error bool
	// TypeFrom names a KindSelect setting of the same node type whose value is
	// the port's type: the node's stored value when it is one of the setting's
	// options, else the setting's Default. Type must equal that default, so
	// code that ignores TypeFrom still sees a sensible type. Only a stream port
	// may have it; the registry also refuses a setting that is missing, is not
	// a select, has no default, has a ShowWhen or is shadowed by an optional
	// input. A repeatable input's instances share it. See PortType.
	TypeFrom string
}

// SettingKind is the kind of a node setting.
type SettingKind string

// The kinds a setting may have.
const (
	KindText     SettingKind = "text"
	KindNumber   SettingKind = "number"
	KindBool     SettingKind = "bool"
	KindPath     SettingKind = "path"
	KindSelect   SettingKind = "select"
	KindTextList SettingKind = "textList"
	// KindMultiSelect is a list of values, each one of the setting's Options.
	// Repeated values are allowed; consumers treat the list as a set.
	KindMultiSelect SettingKind = "multiSelect"
	// KindValue is a value of the node's own value type: on a property node,
	// the type its "type" setting chooses.
	KindValue SettingKind = "value"
)

// Setting describes a configurable value of a node type.
type Setting struct {
	Name, Label string
	Kind        SettingKind
	Options     []string // KindSelect and KindMultiSelect only
	// OptionLabels maps an option to the text the editor shows for it;
	// KindSelect only. An option without a label shows as itself. The stored
	// value is always the option, never its label. The registry refuses a
	// label for a value that is not an option, a blank label, and two options
	// that would show the same text.
	OptionLabels map[string]string
	// Help is a short text the editor shows under the setting's field; "" is none.
	Help     string
	Default  any
	Required bool
	// Min and Max bound a KindNumber value, both inclusive; nil is no bound.
	Min, Max *float64
	// Integer makes a KindNumber value a whole number.
	Integer bool
	// ShowWhen makes the setting depend on another one; nil is always active.
	ShowWhen *ShowWhen
}

// ShowWhen makes a setting active only while the KindSelect setting named
// Setting has one of Values: its stored value, else its default. A value that
// is not one of that setting's Options makes the dependent setting inactive
// (the controlling setting's own problem says what is wrong). An inactive
// setting is not required, not checked and left out of NodeContext.Settings;
// see SettingActive. The registry refuses a rule naming a missing setting, a
// setting that is not a select, the setting itself, a setting that has a
// ShowWhen of its own, or a value that is not an option, and a rule on or
// over a setting an optional input shadows.
type ShowWhen struct {
	Setting string
	Values  []string
}

// Role tells what a node type does in a graph.
type Role string

// The node roles.
const (
	RoleSource    Role = "source"
	RoleTransform Role = "transform"
	RoleSink      Role = "sink"
	RoleProperty  Role = "property"
)

// NodeContext is what a node's function receives when it runs. The maps, and
// the []string and []any values in them, are copies made for each call;
// changing them does not affect other calls.
type NodeContext struct {
	NodeID string
	// Settings has the defaults applied. A setting shadowed by a wired
	// optional input holds the wired value instead. An inactive setting (see
	// ShowWhen) is left out.
	Settings map[string]any
	// Values holds the resolved value inputs by port name.
	Values map[string]any
}

// Emitted is one entry a source emits: the item, the stream output it takes
// ("" for the node's default output) and the failure of this item only (nil
// when it has none). It is routed like a transform's result (see NodeType).
type Emitted[T any] struct {
	Item T
	Out  string
	Err  error
}

// NodeType describes a kind of node. A source sets Emit, a transform sets
// Process (Combine when it is a join, see IsJoin), a sink sets Consume and a
// property sets none of them.
//
// Emit returns the source's entries, each routed on its own, and an error
// when the whole source fails: then nothing is emitted. Process returns the
// item, the name of the stream output it takes ("" for the default output, the
// first stream output that is not an error output) and the item's failure.
// The runner routes each result:
//
//  1. No error: the item takes the named output, or the default one. Naming
//     an unknown output or an error output is a node bug, recorded as an
//     unhandled failure; the item's path ends.
//  2. An error, with an error output named, or none named and the node has
//     one (the first is used): when that output has a wire the item continues
//     there and the failure is handled; unwired, the path ends and the failure
//     is unhandled.
//  3. Any other error is unhandled and ends the item's path.
//
// On a handled failure the returned item continues, so a node with an error
// output must return the real item, not a zero value, together with the error.
//
// Combine is a join's Process: it is called once per source item with one
// item per wired stream input, keyed by input name, an instance name ("p_2")
// for a repeatable input. Every source that reaches one of a join's wired
// inputs must reach all of them, so the items of a call come from the same
// source item. The runner parks the items that reach a join and calls Combine
// after the source item's traversal, joins in topological order (see
// Registry.Run). It is not called when no input got the item, which is not a
// failure (the item went another way), nor when a wired input got more than
// one item, or none while another input got one; that is a failure on the
// join, except a missing item after an earlier failure of the source item.
// Its result is routed like Process's.
type NodeType[T any] struct {
	ID, Label, Category string
	Role                Role
	Inputs, Outputs     []Port
	Settings            []Setting

	Emit    func(ctx context.Context, nc NodeContext) ([]Emitted[T], error)
	Process func(ctx context.Context, nc NodeContext, item T) (T, string, error)
	Combine func(ctx context.Context, nc NodeContext, in map[string]T) (T, string, error)
	Consume func(ctx context.Context, nc NodeContext, item T) error
}

// Node is an instance of a node type inside a graph.
type Node struct {
	ID, Type string
	// Settings holds JSON-decoded setting values by name.
	Settings map[string]any
	// Inputs holds inline values for value input ports by port name.
	Inputs map[string]any
}

// Endpoint names a port of a node.
type Endpoint struct{ Node, Port string }

// Edge is a wire from an output port to an input port.
type Edge struct {
	ID       string
	From, To Endpoint
}

// Graph is a set of nodes and the wires between them.
type Graph struct {
	Nodes []Node
	Edges []Edge
}

// Problem is one broken rule in a graph. Pointer locates it relative to the
// graph: "" for the whole graph, "/nodes/{i}", "/nodes/{i}/type",
// "/nodes/{i}/settings/{name}", "/nodes/{i}/inputs/{port}" or "/edges/{j}".
type Problem struct{ Pointer, Msg string }
