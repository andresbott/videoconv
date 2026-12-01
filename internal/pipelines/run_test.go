package pipelines

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/AndresBott/videoconv/libs/flowgraph"
)

func node(id, typ string, settings, inputs map[string]any) DocNode {
	return DocNode{ID: id, Type: typ, Settings: settings, Inputs: inputs}
}

func edge(id, from, fromPort, to, toPort string) DocEdge {
	return DocEdge{ID: id, From: PortRef{from, fromPort}, To: PortRef{to, toPort}}
}

func userExample() Document {
	return Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("in", "property", map[string]any{"name": "in", "type": "path"}, nil),
			node("load", "mock.load_folder", map[string]any{"files": []any{"movie.mkv", "show.mp4"}}, nil),
			node("hi", "mock.reencode", map[string]any{"quality": "high"}, nil),
			node("lo", "mock.reencode", map[string]any{"quality": "low"}, nil),
			node("hi4", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("hik", "mock.container", map[string]any{"container": "mkv"}, nil),
			node("lo4", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("lok", "mock.container", map[string]any{"container": "mkv"}, nil),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
		},
		Edges: []DocEdge{
			edge("e0", "in", "value", "load", "folder"),
			edge("e1", "load", "files", "hi", "in"),
			edge("e2", "load", "files", "lo", "in"),
			edge("e3", "hi", "out", "hi4", "in"),
			edge("e4", "hi", "out", "hik", "in"),
			edge("e5", "lo", "out", "lo4", "in"),
			edge("e6", "lo", "out", "lok", "in"),
			edge("e7", "hi4", "out", "save", "in"),
			edge("e8", "hik", "out", "save", "in"),
			edge("e9", "lo4", "out", "save", "in"),
			edge("e10", "lok", "out", "save", "in"),
		},
	}
}

func TestRunUserExample(t *testing.T) {
	res, err := RunDocument(context.Background(), userExample(), map[string]any{"in": "/videos"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/out/movie.high.mp4", "/out/movie.high.mkv", "/out/movie.low.mp4", "/out/movie.low.mkv",
		"/out/show.high.mp4", "/out/show.high.mkv", "/out/show.low.mp4", "/out/show.low.mkv",
	}
	if strings.Join(res.Outputs, ",") != strings.Join(want, ",") {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
	if len(res.Errors) != 0 {
		t.Errorf("errors = %v", res.Errors)
	}
}

func simpleChain(mid []DocNode, saveSettings map[string]any) Document {
	nodes := []DocNode{
		node("load", "mock.load_folder", nil, map[string]any{"folder": "/in"}),
	}
	nodes = append(nodes, mid...)
	nodes = append(nodes, node("save", "mock.save_folder", saveSettings, map[string]any{"folder": "/out"}))
	var edges []DocEdge
	prev, port := "load", "files"
	for i, n := range nodes[1:] {
		edges = append(edges, edge("e"+string(rune('0'+i)), prev, port, n.ID, "in"))
		prev, port = n.ID, "out"
	}
	return Document{Version: DocVersion, Nodes: nodes, Edges: edges}
}

func TestCustomTagAndPattern(t *testing.T) {
	doc := simpleChain([]DocNode{
		node("re", "mock.reencode", map[string]any{"quality": "low", "tag": "hq"}, nil),
		node("c", "mock.container", map[string]any{"container": "mp4"}, nil),
	}, map[string]any{"pattern": "{name}-{tags}.{ext}"})
	res, err := RunDocument(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 1 || res.Outputs[0] != "/out/movie-.hq.mp4" {
		t.Errorf("outputs = %v", res.Outputs)
	}
}

func TestNoTagsNoDot(t *testing.T) {
	doc := simpleChain([]DocNode{
		node("c", "mock.container", map[string]any{"container": "mkv"}, nil),
	}, nil)
	res, err := RunDocument(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 1 || res.Outputs[0] != "/out/movie.mkv" {
		t.Errorf("outputs = %v", res.Outputs)
	}
}

func TestDuplicateOutputIsItemError(t *testing.T) {
	doc := Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("load", "mock.load_folder", nil, map[string]any{"folder": "/in"}),
			node("a", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("b", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
		},
		Edges: []DocEdge{
			edge("e0", "load", "files", "a", "in"),
			edge("e1", "load", "files", "b", "in"),
			edge("e2", "a", "out", "save", "in"),
			edge("e3", "b", "out", "save", "in"),
		},
	}
	res, err := RunDocument(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 1 || res.Outputs[0] != "/out/movie.mp4" {
		t.Errorf("outputs = %v", res.Outputs)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v", res.Errors)
	}
	e := res.Errors[0]
	if e.NodeID != "save" || e.Source != "load" || e.Item != 0 || !strings.Contains(e.Msg, "/out/movie.mp4") {
		t.Errorf("error = %+v", e)
	}
}

func TestRunInvalidDocument(t *testing.T) {
	doc := Document{Version: DocVersion, Nodes: []DocNode{
		node("load", "mock.load_folder", nil, map[string]any{"folder": "/in"}),
	}}
	_, err := RunDocument(context.Background(), doc, nil)
	var ig *flowgraph.InvalidGraphError
	if !errors.As(err, &ig) {
		t.Fatalf("err = %v, want InvalidGraphError", err)
	}
}

func TestProblemsArePrefixed(t *testing.T) {
	doc := Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("load", "mock.load_folder", nil, map[string]any{"folder": "/in"}),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
		},
		Edges: []DocEdge{edge("e0", "save", "in", "load", "folder")},
	}
	found := false
	for _, p := range problems(doc) {
		if p.Pointer == "/graph/edges/0" {
			found = true
		}
	}
	if !found {
		t.Errorf("problems = %v", problems(doc))
	}
	ps := problems(Document{Version: DocVersion})
	if len(ps) == 0 || ps[0].Pointer != "/graph" {
		t.Errorf("empty doc problems = %v", ps)
	}
}

func TestCatalogueOrderAndIDs(t *testing.T) {
	want := []string{
		"property",
		"mock.load_folder", "mock.reencode", "mock.container", "mock.save_folder",
	}
	var got []string
	for _, nt := range Catalogue() {
		got = append(got, nt.ID)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("ids = %v", got)
	}
}

func TestCheckProperties(t *testing.T) {
	// sharedName adds a second "title" node without a default.
	sharedName := propsDoc()
	sharedName.Nodes = append(sharedName.Nodes,
		node("p5", PropertyType, map[string]any{"name": "title", "type": "text"}, nil))
	required := "a value is required: the request has none and the property no default"

	tests := []struct {
		name  string
		doc   Document
		props map[string]any
		want  []FieldError // nil: no error
	}{
		{name: "values and defaults cover every property", doc: propsDoc(),
			props: map[string]any{"count": 2, "a/b~c": "/x"}},
		{name: "a value overrides a default", doc: propsDoc(),
			props: map[string]any{"count": 2, "a/b~c": "/x", "title": "b", "flag": false}},
		{name: "no values, sorted by name and escaped", doc: propsDoc(), props: nil,
			want: []FieldError{{Field: "properties/a~1b~0c", Msg: required}, {Field: "properties/count", Msg: required}}},
		{name: "a null value does not fall back to the default", doc: propsDoc(),
			props: map[string]any{"count": 2, "a/b~c": "/x", "title": nil},
			want:  []FieldError{{Field: "properties/title", Msg: required}}},
		{name: "every node of a shared name needs a default", doc: sharedName,
			props: map[string]any{"count": 2, "a/b~c": "/x"},
			want:  []FieldError{{Field: "properties/title", Msg: required}}},
		{name: "a value covers every node of a shared name", doc: sharedName,
			props: map[string]any{"count": 2, "a/b~c": "/x", "title": "t"}},
		{name: "a wrong-typed value, sorted with the missing ones", doc: propsDoc(),
			props: map[string]any{"count": "two", "flag": "yes"},
			want: []FieldError{
				{Field: "properties/a~1b~0c", Msg: required},
				{Field: "properties/count", Msg: "must be a number value"},
				{Field: "properties/flag", Msg: "must be a bool value"},
			}},
		{name: "a wrong-typed value on any node of a shared name", doc: sharedName,
			props: map[string]any{"count": 2, "a/b~c": "/x", "title": 3},
			want:  []FieldError{{Field: "properties/title", Msg: "must be a text value"}}},
		{name: "unknown property names are ignored", doc: propsDoc(),
			props: map[string]any{"count": 2, "a/b~c": "/x", "nope": []any{1}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Pipeline{Input: Input{Graph: tc.doc}}.CheckProperties(tc.props)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("err = %v, want *ValidationError", err)
			}
			if !reflect.DeepEqual(verr.Errors, tc.want) {
				t.Errorf("errors = %v, want %v", verr.Errors, tc.want)
			}
		})
	}
}

func TestMockMedia(t *testing.T) {
	mkv := mockMedia("movie.mkv")
	if mkv.Container != "mkv" || len(mkv.Tracks) != 4 {
		t.Fatalf("mkv = %+v", mkv)
	}
	want := []Track{
		{Index: 0, Kind: TrackVideo, Codec: "h264", BitRate: 8_000_000, Width: 1920, Height: 1080, FrameRate: 23.976},
		{Index: 1, Kind: TrackAudio, Codec: "aac", Language: "eng", BitRate: 192_000, Channels: 2, SampleRate: 48_000},
		{Index: 2, Kind: TrackAudio, Codec: "ac3", Language: "spa", BitRate: 448_000, Channels: 6, SampleRate: 48_000},
		{Index: 3, Kind: TrackSubtitle, Codec: "subrip", Language: "eng"},
	}
	if !reflect.DeepEqual(mkv.Tracks, want) {
		t.Errorf("tracks = %+v", mkv.Tracks)
	}
	if mkv.BitRate != 8_640_000 || mkv.SizeBytes != int64(8_640_000*mkv.DurationSec/8) {
		t.Errorf("bit rate %d, size %d", mkv.BitRate, mkv.SizeBytes)
	}
	if mkv.DurationSec < 600 || mkv.DurationSec >= 7200 {
		t.Errorf("duration = %v", mkv.DurationSec)
	}
	if !reflect.DeepEqual(mockMedia("movie.mkv"), mkv) {
		t.Error("the media of a file must not change between calls")
	}
	mp4 := mockMedia("show.mp4")
	if mp4.Container != "mp4" || len(mp4.Tracks) != 3 || mp4.Tracks[2].Kind != TrackAudio {
		t.Errorf("mp4 = %+v", mp4)
	}
}

func TestMediaPrediction(t *testing.T) {
	in := mockMedia("movie.mkv")
	tests := []struct {
		name      string
		got       Media
		container string
		video     string
		videoRate int64
		subtitle  string
	}{
		{"reencode high", in.reencoded("high"), "mkv", "hevc", 4_800_000, "subrip"},
		{"reencode low", in.reencoded("low"), "mkv", "hevc", 2_800_000, "subrip"},
		{"to mp4", in.remuxed("mp4"), "mp4", "h264", 8_000_000, "mov_text"},
		{"to mp4 and back", in.remuxed("mp4").remuxed("mkv"), "mkv", "h264", 8_000_000, "subrip"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.got
			if m.Container != tc.container || m.Tracks[0].Codec != tc.video || m.Tracks[0].BitRate != tc.videoRate ||
				m.Tracks[3].Codec != tc.subtitle {
				t.Errorf("media = %+v", m)
			}
			if m.BitRate != tc.videoRate+640_000 || m.SizeBytes != int64(float64(m.BitRate)*m.DurationSec/8) {
				t.Errorf("bit rate %d, size %d", m.BitRate, m.SizeBytes)
			}
			if m.Tracks[1] != in.Tracks[1] || m.Tracks[2] != in.Tracks[2] {
				t.Errorf("audio changed: %+v", m.Tracks)
			}
		})
	}
	if in.Tracks[0].Codec != "h264" || in.Tracks[3].Codec != "subrip" || in.Container != "mkv" {
		t.Errorf("the input media was changed: %+v", in)
	}
}

func TestPreviewDocument(t *testing.T) {
	doc := simpleChain([]DocNode{
		node("re", "mock.reencode", map[string]any{"quality": "low"}, nil),
		node("c", "mock.container", map[string]any{"container": "mp4"}, nil),
	}, nil)
	res, err := PreviewDocument(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	src := mockMedia("movie.mkv")
	if len(res.Inputs) != 1 || !reflect.DeepEqual(res.Inputs[0], PreviewFile{Path: "/in/movie.mkv", Media: src}) {
		t.Errorf("inputs = %+v", res.Inputs)
	}
	out := PreviewFile{Path: "/out/movie.low.mp4", Source: "/in/movie.mkv", Media: src.reencoded("low").remuxed("mp4")}
	if len(res.Outputs) != 1 || !reflect.DeepEqual(res.Outputs[0], out) {
		t.Errorf("outputs = %+v, want %+v", res.Outputs, out)
	}
	if len(res.Errors) != 0 {
		t.Errorf("errors = %v", res.Errors)
	}
}

func TestPreviewWritesNothing(t *testing.T) {
	// userExample uses every node type of the catalogue.
	doc := userExample()
	used := map[string]bool{}
	for _, n := range doc.Nodes {
		used[n.Type] = true
	}
	for _, nt := range Catalogue() {
		if !used[nt.ID] {
			t.Fatalf("the example does not use %s", nt.ID)
		}
	}
	env := newExecEnv(true)
	errs, err := runEnv(context.Background(), env, doc, map[string]any{"in": "/videos"})
	if err != nil || len(errs) != 0 {
		t.Fatalf("err = %v, item errors %v", err, errs)
	}
	if w := env.written.outputs(); len(w) != 0 {
		t.Errorf("a preview recorded writes: %v", w)
	}
	if len(env.inputs.list()) != 2 || len(env.planned.list()) != 8 {
		t.Errorf("inputs %d, planned %d", len(env.inputs.list()), len(env.planned.list()))
	}
}

func TestPreviewKeepsDuplicateCheck(t *testing.T) {
	doc := simpleChain(nil, nil)
	doc.Nodes[0].Settings = map[string]any{"files": []any{"movie.mkv", "movie.mkv"}}
	res, err := PreviewDocument(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Inputs) != 2 || len(res.Outputs) != 1 || len(res.Errors) != 1 ||
		!strings.Contains(res.Errors[0].Msg, "already written") {
		t.Errorf("result = %+v", res)
	}
}
