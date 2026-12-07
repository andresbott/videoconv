package flowgraph

import "testing"

func TestInstanceGroup(t *testing.T) {
	cases := map[string]struct {
		group string
		n     int
		ok    bool
	}{
		"part_1":                    {"part", 1, true},
		"my_part_12":                {"my_part", 12, true},
		"part_10":                   {"part", 10, true},
		"part_0":                    {},
		"part_01":                   {},
		"part_x":                    {},
		"part_1x":                   {},
		"part_-1":                   {},
		"part_+1":                   {},
		"part":                      {},
		"part_":                     {},
		"_1":                        {},
		"":                          {},
		"part_999999":               {"part", 999999, true},
		"part_99999999999999999999": {},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			group, n, ok := InstanceGroup(name)
			if group != tc.group || n != tc.n || ok != tc.ok {
				t.Fatalf("got (%q, %d, %t), want (%q, %d, %t)", group, n, ok, tc.group, tc.n, tc.ok)
			}
		})
	}
}

func TestInputPort(t *testing.T) {
	ports := []Port{stream("in", "x"), {Name: "part", Label: "Part", Type: "y", Stream: true, Repeat: true}}
	if p, ok := InputPort(ports, "in"); !ok || p != ports[0] {
		t.Fatalf("in: got %+v %t", p, ok)
	}
	want := ports[1]
	want.Name = "part_3"
	if p, ok := InputPort(ports, "part_3"); !ok || p != want {
		t.Fatalf("part_3: got %+v %t, want %+v", p, ok, want)
	}
	for _, name := range []string{"part", "part_0", "part_01", "in_1", "nope", "nope_1"} {
		if p, ok := InputPort(ports, name); ok {
			t.Errorf("%s: resolved to %+v", name, p)
		}
	}
}

func TestIsJoin(t *testing.T) {
	rep := Port{Name: "r", Type: "x", Stream: true, Repeat: true}
	cases := map[string]struct {
		typ  NodeType[items]
		want bool
	}{
		"one stream input":         {NodeType[items]{Role: RoleTransform, Inputs: []Port{stream("a", "x")}}, false},
		"stream and value input":   {NodeType[items]{Role: RoleTransform, Inputs: []Port{stream("a", "x"), {Name: "v", Type: "text"}}}, false},
		"two stream inputs":        {NodeType[items]{Role: RoleTransform, Inputs: []Port{stream("a", "x"), stream("b", "x")}}, true},
		"repeatable input":         {NodeType[items]{Role: RoleTransform, Inputs: []Port{rep}}, true},
		"repeatable value input":   {NodeType[items]{Role: RoleTransform, Inputs: []Port{stream("a", "x"), {Name: "v", Type: "text", Repeat: true}}}, false},
		"sink with repeatable":     {NodeType[items]{Role: RoleSink, Inputs: []Port{rep}}, false},
		"sink with two streams":    {NodeType[items]{Role: RoleSink, Inputs: []Port{stream("a", "x"), stream("b", "x")}}, false},
		"source with two streams":  {NodeType[items]{Role: RoleSource, Inputs: []Port{stream("a", "x"), stream("b", "x")}}, false},
		"repeatable stream output": {NodeType[items]{Role: RoleTransform, Inputs: []Port{stream("a", "x")}, Outputs: []Port{{Name: "o", Type: "x", Stream: true, Repeat: true}}}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := IsJoin(tc.typ); got != tc.want {
				t.Fatalf("IsJoin = %t, want %t", got, tc.want)
			}
		})
	}
}
