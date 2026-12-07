package flowgraph

import (
	"strconv"
	"strings"
)

// InstanceGroup parses name as an instance of a repeatable input: a group
// name, an underscore, then a whole number ≥ 1 without a leading zero
// ("p_1", "my_p_12"). The group is everything before the last underscore and
// must not be empty. ok is false for any other name ("p_0", "p_01", "p_x").
func InstanceGroup(name string) (group string, n int, ok bool) {
	i := strings.LastIndexByte(name, '_')
	if i <= 0 {
		return "", 0, false
	}
	digits := name[i+1:]
	if digits == "" || digits[0] == '0' || strings.TrimLeft(digits, "0123456789") != "" {
		return "", 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil {
		return "", 0, false
	}
	return name[:i], n, true
}

// InputPort resolves name among a node type's input ports: a plain port by
// its exact name, an instance "p_N" of a repeatable port "p" as that port
// with Name set to the instance name. The name of a repeatable port itself is
// no input.
func InputPort(ports []Port, name string) (Port, bool) {
	if p, ok := findPort(ports, name); ok && !p.Repeat {
		return p, true
	}
	group, _, ok := InstanceGroup(name)
	if !ok {
		return Port{}, false
	}
	p, ok := findPort(ports, group)
	if !ok || !p.Repeat {
		return Port{}, false
	}
	p.Name = name
	return p, true
}

// IsJoin reports whether t is a join: a transform with a repeatable stream
// input that is not a fan-in (Port.FanIn), or more than one stream input. A
// join sets Combine instead of Process.
func IsJoin[T any](t NodeType[T]) bool {
	if t.Role != RoleTransform {
		return false
	}
	for _, p := range t.Inputs {
		if p.Stream && p.Repeat && !p.FanIn {
			return true
		}
	}
	return countStreams(t.Inputs) > 1
}

// repeatGroupOf returns the repeatable input of ports that name would be an
// instance of, if any.
func repeatGroupOf(ports []Port, name string) (string, bool) {
	group, _, ok := InstanceGroup(name)
	if !ok {
		return "", false
	}
	p, ok := findPort(ports, group)
	return group, ok && p.Repeat
}
