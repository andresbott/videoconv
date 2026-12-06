package flowgraph

import (
	"errors"
	"fmt"
	"slices"
)

// Registry holds the node types a graph may use.
type Registry[T any] struct {
	types []NodeType[T]
	byID  map[string]int
}

// PropertyTypeSetting is the setting of a property node that chooses the type
// of its value.
const PropertyTypeSetting = "type"

// PropertyNodeType returns a property node type: a named, user-set value that
// can be wired into value inputs. It has the settings "name" (required),
// "type" (one of the ValueTypes, vt when unset) and "default" (a value of the
// node's type), and one value output "value" whose type is the node's type.
func PropertyNodeType[T any](id, label string, vt ValueType) NodeType[T] {
	return NodeType[T]{
		ID:       id,
		Label:    label,
		Category: "Properties",
		Role:     RoleProperty,
		Outputs:  []Port{{Name: "value", Label: "Value", Type: string(vt)}},
		Settings: []Setting{
			{Name: "name", Label: "Name", Kind: KindText, Required: true},
			{Name: PropertyTypeSetting, Label: "Type", Kind: KindSelect,
				Options: []string{string(Text), string(Number), string(Bool), string(Path), string(List)}, Default: string(vt)},
			{Name: "default", Label: "Default", Kind: KindValue},
		},
	}
}

// propertyType returns the value type of a property node n of type t: its
// "type" setting when that is a ValueType, else the setting's default, else
// the type of t's value output.
func propertyType[T any](t NodeType[T], n Node) ValueType {
	if vt, ok := n.Settings[PropertyTypeSetting].(string); ok && ValueType(vt).valid() {
		return ValueType(vt)
	}
	for _, s := range t.Settings {
		if vt, ok := s.Default.(string); ok && s.Name == PropertyTypeSetting && ValueType(vt).valid() {
			return ValueType(vt)
		}
	}
	if len(t.Outputs) > 0 {
		return ValueType(t.Outputs[0].Type)
	}
	return Text
}

// NewRegistry validates the given types and returns a registry of them.
func NewRegistry[T any](types ...NodeType[T]) (*Registry[T], error) {
	r := &Registry[T]{types: make([]NodeType[T], 0, len(types)), byID: map[string]int{}}
	for _, t := range types {
		if err := checkType(t); err != nil {
			return nil, fmt.Errorf("node type %q: %w", t.ID, err)
		}
		if _, dup := r.byID[t.ID]; dup {
			return nil, fmt.Errorf("node type %q: duplicate id", t.ID)
		}
		r.byID[t.ID] = len(r.types)
		r.types = append(r.types, t)
	}
	return r, nil
}

// Types returns the registered types in registration order.
func (r *Registry[T]) Types() []NodeType[T] {
	return append([]NodeType[T](nil), r.types...)
}

// Type returns the type with the given id.
func (r *Registry[T]) Type(id string) (NodeType[T], bool) {
	i, ok := r.byID[id]
	if !ok {
		return NodeType[T]{}, false
	}
	return r.types[i], true
}

// PropertyType returns the value type of n when n is a property node: its
// "type" setting when that is a ValueType, else the type's default. ok is
// false when n's type is unknown or not a property type.
func (r *Registry[T]) PropertyType(n Node) (vt ValueType, ok bool) {
	t, ok := r.Type(n.Type)
	if !ok || t.Role != RoleProperty {
		return "", false
	}
	return propertyType(t, n), true
}

func checkType[T any](t NodeType[T]) error {
	if t.ID == "" {
		return errors.New("empty id")
	}
	if err := checkRole(t); err != nil {
		return err
	}
	if err := checkStreams(t); err != nil {
		return err
	}
	if err := checkValuePorts(t); err != nil {
		return err
	}
	return checkOptional(t)
}

func checkRole[T any](t NodeType[T]) error {
	var want [3]bool // emit, process, consume
	switch t.Role {
	case RoleSource:
		want[0] = true
	case RoleTransform:
		want[1] = true
	case RoleSink:
		want[2] = true
	case RoleProperty:
	default:
		return fmt.Errorf("unknown role %q", t.Role)
	}
	got := [3]bool{t.Emit != nil, t.Process != nil, t.Consume != nil}
	if got != want {
		return fmt.Errorf("functions set (emit=%t process=%t consume=%t) do not match role %q",
			got[0], got[1], got[2], t.Role)
	}
	return nil
}

func countStreams(ports []Port) int {
	n := 0
	for _, p := range ports {
		if p.Stream {
			n++
		}
	}
	return n
}

func checkStreams[T any](t NodeType[T]) error {
	if countStreams(t.Inputs) > 1 {
		return errors.New("more than one stream input")
	}
	if countStreams(t.Outputs) > 1 {
		return errors.New("more than one stream output")
	}
	return nil
}

func checkValuePorts[T any](t NodeType[T]) error {
	for _, p := range t.Outputs {
		if !p.Stream && t.Role != RoleProperty {
			return fmt.Errorf("value output %q on a non-property node", p.Name)
		}
	}
	for _, p := range append(append([]Port(nil), t.Inputs...), t.Outputs...) {
		if !p.Stream && !ValueType(p.Type).valid() {
			return fmt.Errorf("value port %q has invalid type %q", p.Name, p.Type)
		}
	}
	return nil
}

// shadowKinds lists, by value type, the setting kinds an optional input of
// that type may shadow: the kinds whose values the type accepts.
var shadowKinds = map[ValueType][]SettingKind{
	Text:   {KindText, KindSelect},
	Path:   {KindPath},
	Number: {KindNumber},
	Bool:   {KindBool},
	List:   {KindTextList, KindMultiSelect},
}

// checkOptional checks the optional ports of t: only value inputs may be
// optional, each one over a setting of the same name whose kind holds the
// port's type. It runs after checkValuePorts, so the port types are valid.
func checkOptional[T any](t NodeType[T]) error {
	for _, p := range t.Outputs {
		if p.Optional {
			return fmt.Errorf("output %q cannot be optional", p.Name)
		}
	}
	for _, p := range t.Inputs {
		if !p.Optional {
			continue
		}
		if p.Stream {
			return fmt.Errorf("stream input %q cannot be optional", p.Name)
		}
		i := slices.IndexFunc(t.Settings, func(s Setting) bool { return s.Name == p.Name })
		if i < 0 {
			return fmt.Errorf("optional input %q has no setting of the same name", p.Name)
		}
		if kind := t.Settings[i].Kind; !slices.Contains(shadowKinds[ValueType(p.Type)], kind) {
			return fmt.Errorf("optional input %q of type %s cannot shadow a %s setting", p.Name, p.Type, kind)
		}
	}
	return nil
}
