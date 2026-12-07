package flowgraph

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Registry holds the node types a graph may use.
type Registry[T any] struct {
	types []NodeType[T]
	byID  map[string]int
}

// PropertyTypeSetting is the setting of a property node that chooses the type
// of its value.
const PropertyTypeSetting = "type"

// PropertyOptionsSetting is the setting of a property node that holds the
// choices of a list property; other types ignore it.
const PropertyOptionsSetting = "options"

// The reasons a list property's value is refused, beside a wrong type; see
// Registry.CheckPropertyValue.
var (
	// ErrEmptyPick is an empty list: a list property needs at least one pick.
	ErrEmptyPick = errors.New("pick at least one")
	// ErrNotAnOption is an item that is not one of the property's options.
	ErrNotAnOption = errors.New("not one of the options")
)

// PropertyNodeType returns a property node type: a named, user-set value that
// can be wired into value inputs. It has the settings "name" (required),
// "type" (one of the ValueTypes, vt when unset), "options" (the choices of a
// list property, ignored by other types) and "default" (a value of the node's
// type), and one value output "value" whose type is the node's type.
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
			{Name: PropertyOptionsSetting, Label: "Options", Kind: KindTextList},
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

// checkPropertyValue returns why val cannot be the value of the property node
// n of type t, or nil when it can: it must be of n's value type, and for a
// list a non-empty pick of n's non-blank options (ErrEmptyPick, ErrNotAnOption).
func checkPropertyValue[T any](t NodeType[T], n Node, val any) error {
	vt := propertyType(t, n)
	if !vt.Accepts(val) {
		return fmt.Errorf("expected %s, got %T", vt, val)
	}
	if vt != List {
		return nil
	}
	items, _ := textItems(val)
	if len(items) == 0 {
		return ErrEmptyPick
	}
	options, _ := textItems(n.Settings[PropertyOptionsSetting])
	for _, item := range items {
		// A blank option is no option, so a blank item matches none.
		if strings.TrimSpace(item) == "" || !slices.Contains(options, item) {
			return fmt.Errorf("%q is %w", item, ErrNotAnOption)
		}
	}
	return nil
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

// CheckPropertyValue returns why val cannot be the value (a default or a
// run's value) of the property node n, or nil when it can. A value must be of
// n's value type; a list value must also hold at least one item
// (ErrEmptyPick) and only items of n's options setting, where a blank option
// counts as none (ErrNotAnOption). An
// unknown or non-property n.Type is an error too.
func (r *Registry[T]) CheckPropertyValue(n Node, val any) error {
	t, ok := r.Type(n.Type)
	if !ok || t.Role != RoleProperty {
		return fmt.Errorf("node type %q is not a property type", n.Type)
	}
	return checkPropertyValue(t, n, val)
}

func checkType[T any](t NodeType[T]) error {
	if t.ID == "" {
		return errors.New("empty id")
	}
	if err := checkPortNames(t); err != nil {
		return err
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
	if err := checkErrorPorts(t); err != nil {
		return err
	}
	if err := checkOptional(t); err != nil {
		return err
	}
	if err := checkTypeFrom(t); err != nil {
		return err
	}
	return checkSettings(t)
}

// PortType returns the type of port p on node n of type t: p.Type, or, when p
// takes its type from a setting (Port.TypeFrom), n's stored value of that
// setting when it is one of the setting's options, else the setting's default.
func PortType[T any](t NodeType[T], n Node, p Port) string {
	if p.TypeFrom == "" {
		return p.Type
	}
	i := slices.IndexFunc(t.Settings, func(s Setting) bool { return s.Name == p.TypeFrom })
	if i < 0 {
		return p.Type
	}
	s := t.Settings[i]
	if v, ok := n.Settings[s.Name].(string); ok && slices.Contains(s.Options, v) {
		return v
	}
	if d, ok := s.Default.(string); ok {
		return d
	}
	return p.Type
}

// checkTypeFrom checks the ports of t that take their type from a setting:
// only stream ports may, and the setting must be a select of t with a default
// equal to the port's Type, no show-when rule and no optional input shadowing
// it. It runs after checkOptional.
func checkTypeFrom[T any](t NodeType[T]) error {
	for _, p := range append(append([]Port(nil), t.Inputs...), t.Outputs...) {
		if p.TypeFrom == "" {
			continue
		}
		if !p.Stream {
			return fmt.Errorf("typeFrom on value port %q: only stream ports may take their type from a setting", p.Name)
		}
		if err := checkTypeFromSetting(t, p); err != nil {
			return err
		}
	}
	return nil
}

// checkTypeFromSetting checks the setting the stream port p of t names in
// TypeFrom.
func checkTypeFromSetting[T any](t NodeType[T], p Port) error {
	i := slices.IndexFunc(t.Settings, func(s Setting) bool { return s.Name == p.TypeFrom })
	if i < 0 {
		return fmt.Errorf("typeFrom names %q, which is not a setting of the type", p.TypeFrom)
	}
	s := t.Settings[i]
	def, hasDefault := s.Default.(string)
	switch {
	case s.Kind != KindSelect:
		return fmt.Errorf("typeFrom names %q, a %s setting, not a select", s.Name, s.Kind)
	case !hasDefault:
		return fmt.Errorf("typeFrom names %q, which has no default", s.Name)
	case s.ShowWhen != nil:
		return fmt.Errorf("typeFrom names %q, which has a show-when rule", s.Name)
	case shadowed(t, s.Name):
		return fmt.Errorf("typeFrom names %q, which an optional input shadows", s.Name)
	case p.Type != def:
		return fmt.Errorf("port %q has type %q, but its typeFrom default is %q", p.Name, p.Type, def)
	}
	return nil
}

// checkPortNames refuses a name that two inputs of t share, or two outputs:
// a port is found by its name. An input and an output may share a name, as an
// edge names the side of each of its ends.
func checkPortNames[T any](t NodeType[T]) error {
	for _, side := range []struct {
		what  string
		ports []Port
	}{{"input", t.Inputs}, {"output", t.Outputs}} {
		seen := make(map[string]bool, len(side.ports))
		for _, p := range side.ports {
			if seen[p.Name] {
				return fmt.Errorf("%s %q is repeated", side.what, p.Name)
			}
			seen[p.Name] = true
		}
	}
	return nil
}

// SettingActive reports whether the setting s of type t is active for a node
// with the given stored settings: s has no ShowWhen, or the setting it names
// holds one of its values (its stored value, else its default) and that value
// is one of the controlling setting's options.
func SettingActive[T any](t NodeType[T], settings map[string]any, s Setting) bool {
	if s.ShowWhen == nil {
		return true
	}
	i := slices.IndexFunc(t.Settings, func(c Setting) bool { return c.Name == s.ShowWhen.Setting })
	if i < 0 {
		return false
	}
	c := t.Settings[i]
	val := settings[c.Name]
	if val == nil {
		val = c.Default
	}
	str, ok := val.(string)
	return ok && slices.Contains(s.ShowWhen.Values, str) && slices.Contains(c.Options, str)
}

// checkSettings checks the rules of t's settings: range and whole-number
// rules only on a number, with a default that keeps them, and a ShowWhen that
// names a usable select setting. It runs after checkOptional.
func checkSettings[T any](t NodeType[T]) error {
	for _, s := range t.Settings {
		if err := checkNumberRules(s); err != nil {
			return fmt.Errorf("setting %q: %w", s.Name, err)
		}
		if err := checkShowWhen(t, s); err != nil {
			return fmt.Errorf("setting %q: %w", s.Name, err)
		}
		if err := checkOptions(s); err != nil {
			return fmt.Errorf("setting %q: %w", s.Name, err)
		}
		if err := checkOptionLabels(s); err != nil {
			return fmt.Errorf("setting %q: %w", s.Name, err)
		}
	}
	return nil
}

// checkOptions refuses an option that a select or multiSelect setting lists
// twice.
func checkOptions(s Setting) error {
	if s.Kind != KindSelect && s.Kind != KindMultiSelect {
		return nil
	}
	seen := make(map[string]bool, len(s.Options))
	for _, o := range s.Options {
		if seen[o] {
			return fmt.Errorf("option %q is repeated", o)
		}
		seen[o] = true
	}
	return nil
}

// checkOptionLabels refuses labels on a setting that is not a select, a label
// for a value that is not an option, a blank label, and two options of a
// select, labelled or not, that would show the same text (an option without a
// label shows as itself; text that differs only in surrounding spaces looks
// the same in a dropdown).
func checkOptionLabels(s Setting) error {
	if len(s.OptionLabels) > 0 && s.Kind != KindSelect {
		return fmt.Errorf("option labels apply only to a select setting, not %s", s.Kind)
	}
	if s.Kind != KindSelect {
		return nil
	}
	for _, o := range slices.Sorted(maps.Keys(s.OptionLabels)) {
		if !slices.Contains(s.Options, o) {
			return fmt.Errorf("option label for %q, which is not an option", o)
		}
		if strings.TrimSpace(s.OptionLabels[o]) == "" {
			return fmt.Errorf("option %q has a blank label", o)
		}
	}
	shownBy := make(map[string]string, len(s.Options))
	for _, o := range s.Options {
		shown := o
		if l, ok := s.OptionLabels[o]; ok {
			shown = l
		}
		shown = strings.TrimSpace(shown)
		if prev, ok := shownBy[shown]; ok {
			return fmt.Errorf("options %q and %q both show as %q", prev, o, shown)
		}
		shownBy[shown] = o
	}
	return nil
}

func checkNumberRules(s Setting) error {
	if s.Kind != KindNumber {
		if s.Min != nil || s.Max != nil || s.Integer {
			return fmt.Errorf("min, max and integer apply only to a number setting, not %s", s.Kind)
		}
		return nil
	}
	if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
		return fmt.Errorf("min %v is above max %v", *s.Min, *s.Max)
	}
	if s.Default == nil {
		return nil
	}
	if err := checkSettingValue(s, s.Default); err != nil {
		return fmt.Errorf("default: %w", err)
	}
	return nil
}

func checkShowWhen[T any](t NodeType[T], s Setting) error {
	w := s.ShowWhen
	if w == nil {
		return nil
	}
	if shadowed(t, s.Name) {
		return errors.New("an optional input shadows it, so it cannot have a show-when rule")
	}
	if w.Setting == s.Name {
		return errors.New("show-when names the setting itself")
	}
	i := slices.IndexFunc(t.Settings, func(c Setting) bool { return c.Name == w.Setting })
	if i < 0 {
		return fmt.Errorf("show-when names %q, which is not a setting of the type", w.Setting)
	}
	c := t.Settings[i]
	switch {
	case c.Kind != KindSelect:
		return fmt.Errorf("show-when names %q, a %s setting, not a select", c.Name, c.Kind)
	case c.ShowWhen != nil:
		return fmt.Errorf("show-when names %q, which has a show-when rule of its own", c.Name)
	case shadowed(t, c.Name):
		return fmt.Errorf("show-when names %q, which an optional input shadows", c.Name)
	case len(w.Values) == 0:
		return errors.New("show-when lists no value")
	}
	for _, v := range w.Values {
		if !slices.Contains(c.Options, v) {
			return fmt.Errorf("show-when value %q is not an option of %q", v, c.Name)
		}
	}
	return nil
}

// shadowed reports whether t has an optional value input named name, which
// shadows the setting of that name.
func shadowed[T any](t NodeType[T], name string) bool {
	p, ok := findPort(t.Inputs, name)
	return ok && p.Optional && !p.Stream
}

// checkRole checks that t sets the function of its role: Emit for a source,
// Process for a transform, Combine for a join (see IsJoin), Consume for a sink
// and none for a property.
func checkRole[T any](t NodeType[T]) error {
	var want [4]bool // emit, process, combine, consume
	switch t.Role {
	case RoleSource:
		want[0] = true
	case RoleTransform:
		want[1], want[2] = !IsJoin(t), IsJoin(t)
	case RoleSink:
		want[3] = true
	case RoleProperty:
	default:
		return fmt.Errorf("unknown role %q", t.Role)
	}
	got := [4]bool{t.Emit != nil, t.Process != nil, t.Combine != nil, t.Consume != nil}
	switch {
	case got == want:
		return nil
	case got[1] && got[2]:
		// Both set: the generic message below.
	case want[2] && !got[2]:
		return errors.New("a transform with a repeatable input or several stream inputs is a join and needs Combine")
	case got[2] && !want[2]:
		return fmt.Errorf("role %q: Combine is only for a join, a transform with a repeatable input or several stream inputs",
			t.Role)
	}
	return fmt.Errorf("functions set (emit=%t process=%t combine=%t consume=%t) do not match role %q",
		got[0], got[1], got[2], got[3], t.Role)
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

// checkStreams checks t's stream inputs: only a transform's stream input may
// repeat, only a repeatable stream input may be a fan-in and then as the
// node's only stream input, no input may be named like an instance of a
// repeatable one, and only a join may have more than one stream input.
func checkStreams[T any](t NodeType[T]) error {
	for _, p := range t.Outputs {
		switch {
		case p.Repeat:
			return fmt.Errorf("output %q: only a stream input can repeat", p.Name)
		case p.FanIn:
			return fmt.Errorf("output %q: only a repeatable stream input can be a fan-in", p.Name)
		}
	}
	for _, p := range t.Inputs {
		if err := checkRepeatFlags(t, p); err != nil {
			return err
		}
		if group, ok := repeatGroupOf(t.Inputs, p.Name); ok {
			return fmt.Errorf("input %q shadows an instance of %q", p.Name, group)
		}
	}
	if countStreams(t.Inputs) > 1 && !IsJoin(t) {
		return errors.New("more than one stream input")
	}
	return nil
}

// checkRepeatFlags checks the Repeat and FanIn flags of t's input p: only a
// transform's stream input can repeat, and only a repeatable stream input can
// be a fan-in, as the node's only stream input.
func checkRepeatFlags[T any](t NodeType[T], p Port) error {
	switch {
	case p.Repeat && !p.Stream:
		return fmt.Errorf("input %q: only a stream input can repeat", p.Name)
	case p.Repeat && t.Role != RoleTransform:
		return fmt.Errorf("input %q: only a transform's stream input can repeat", p.Name)
	case p.FanIn && !p.Repeat:
		return fmt.Errorf("input %q: only a repeatable stream input can be a fan-in", p.Name)
	case p.FanIn && countStreams(t.Inputs) > 1:
		return fmt.Errorf("input %q: a fan-in group must be the node's only stream input", p.Name)
	}
	return nil
}

// checkErrorPorts checks the error flags of t: only a stream output may be an
// error output, and a source or a transform needs a default output, a stream
// output that is not an error output.
func checkErrorPorts[T any](t NodeType[T]) error {
	for _, p := range t.Inputs {
		if p.Error {
			return fmt.Errorf("input %q: only a stream output can be an error output", p.Name)
		}
	}
	for _, p := range t.Outputs {
		if p.Error && !p.Stream {
			return fmt.Errorf("value output %q: only a stream output can be an error output", p.Name)
		}
	}
	if t.Role != RoleSource && t.Role != RoleTransform {
		return nil
	}
	if _, ok := defaultOutput(t.Outputs); !ok {
		return errors.New("no stream output that is not an error output")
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

// checkOptional checks the optional ports of t: only inputs may be optional,
// a stream input only when it repeats, a value input only over a setting of
// the same name whose kind holds the port's type. It runs after
// checkValuePorts, so the port types are valid.
func checkOptional[T any](t NodeType[T]) error {
	for _, p := range t.Outputs {
		if p.Optional {
			return fmt.Errorf("output %q cannot be optional", p.Name)
		}
	}
	for _, p := range t.Inputs {
		if !p.Optional || p.Stream && p.Repeat {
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
