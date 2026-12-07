package pipelines

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AndresBott/videoconv/libs/ffprobe"
	"github.com/AndresBott/videoconv/libs/flowgraph"
)

func node(id, typ string, settings, inputs map[string]any) DocNode {
	return DocNode{ID: id, Type: typ, Settings: settings, Inputs: inputs}
}

func edge(id, from, fromPort, to, toPort string) DocEdge {
	return DocEdge{ID: id, From: PortRef{from, fromPort}, To: PortRef{to, toPort}}
}

// videoDir makes a temporary folder holding an empty file per name; a name
// ending in "/" makes a folder instead.
func videoDir(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		p := filepath.Join(dir, n)
		var err error
		if strings.HasSuffix(n, "/") {
			err = os.Mkdir(p, 0o750)
		} else {
			err = os.WriteFile(p, nil, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// exampleDir is a folder for userExample: movie.mkv and show.mp4.
func exampleDir(t *testing.T) string { return videoDir(t, "movie.mkv", "show.mp4") }

// userExample loads the mkv and mp4 files of the folder in its property "in".
func userExample() Document {
	return Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("in", "property", map[string]any{"name": "in", "type": "path"}, nil),
			node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv", "mp4"}}, nil),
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
	res, err := RunDocument(context.Background(), userExample(), map[string]any{"in": exampleDir(t)}, fakeProber{})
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

// simpleChain loads the mkv files of folder, passes them through mid and
// saves them to /out.
func simpleChain(folder string, mid []DocNode, saveSettings map[string]any) Document {
	nodes := []DocNode{
		node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv"}}, map[string]any{"folder": folder}),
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
	doc := simpleChain(videoDir(t, "movie.mkv"), []DocNode{
		node("re", "mock.reencode", map[string]any{"quality": "low", "tag": "hq"}, nil),
		node("c", "mock.container", map[string]any{"container": "mp4"}, nil),
	}, map[string]any{"pattern": "{name}-{tags}.{ext}"})
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 1 || res.Outputs[0] != "/out/movie-.hq.mp4" {
		t.Errorf("outputs = %v", res.Outputs)
	}
}

func TestNoTagsNoDot(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv"), []DocNode{
		node("c", "mock.container", map[string]any{"container": "mkv"}, nil),
	}, nil)
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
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
			node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv"}},
				map[string]any{"folder": videoDir(t, "movie.mkv")}),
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
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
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
	_, err := RunDocument(context.Background(), doc, nil, fakeProber{})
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
		{name: "a list pick", doc: listDoc(nil), props: map[string]any{"exts": []any{"mp4"}}},
		{name: "a list pick overrides the default", doc: listDoc([]any{"mkv"}), props: map[string]any{"exts": []any{"mp4"}}},
		{name: "a list default", doc: listDoc([]any{"mkv"})},
		{name: "an empty list pick", doc: listDoc([]any{"mkv"}), props: map[string]any{"exts": []any{}},
			want: []FieldError{{Field: "properties/exts", Msg: "pick at least one"}}},
		{name: "a list value that is not an option", doc: listDoc(nil), props: map[string]any{"exts": []any{"mkv", "avi"}},
			want: []FieldError{{Field: "properties/exts", Msg: "must be one of the options: mkv, mp4"}}},
		{name: "an empty stored list default", doc: listDoc([]any{}),
			want: []FieldError{{Field: "properties/exts", Msg: "pick at least one"}}},
		{name: "a stored default that is not an option", doc: listDoc([]any{"avi"}),
			want: []FieldError{{Field: "properties/exts", Msg: "must be one of the options: mkv, mp4"}}},
		{name: "a wrong-typed stored default", doc: listDoc("mkv"),
			want: []FieldError{{Field: "properties/exts", Msg: "must be a list value"}}},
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

func TestFakeMedia(t *testing.T) {
	mkv := fakeMedia("movie.mkv")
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
	if !reflect.DeepEqual(fakeMedia("movie.mkv"), mkv) {
		t.Error("the media of a file must not change between calls")
	}
	mp4 := fakeMedia("show.mp4")
	if mp4.Container != "mp4" || len(mp4.Tracks) != 3 || mp4.Tracks[2].Kind != TrackAudio {
		t.Errorf("mp4 = %+v", mp4)
	}
}

func TestMediaPrediction(t *testing.T) {
	in := fakeMedia("movie.mkv")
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

// TestRemuxedUnknownMedia checks that remuxing media with no container and no
// tracks, as a file that failed the probe has, invents nothing, while media
// with either still takes the new container.
func TestRemuxedUnknownMedia(t *testing.T) {
	sub := []Track{{Kind: TrackSubtitle, Codec: "subrip"}}
	tests := []struct {
		name string
		in   Media
		want Media
	}{
		{"unknown media stays unknown", Media{}, Media{}},
		{"a container alone", Media{Container: "mkv"}, Media{Container: "mp4"}},
		{"tracks alone", Media{Tracks: sub}, Media{Container: "mp4", Tracks: []Track{{Kind: TrackSubtitle, Codec: "mov_text"}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.remuxed("mp4"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("remuxed = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPreviewDocument(t *testing.T) {
	dir := videoDir(t, "movie.mkv")
	doc := simpleChain(dir, []DocNode{
		node("re", "mock.reencode", map[string]any{"quality": "low"}, nil),
		node("c", "mock.container", map[string]any{"container": "mp4"}, nil),
	}, nil)
	res, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	src := fakeMedia("movie.mkv")
	movie := filepath.Join(dir, "movie.mkv")
	if len(res.Inputs) != 1 || !reflect.DeepEqual(res.Inputs[0], PreviewFile{Path: movie, Media: src}) {
		t.Errorf("inputs = %+v", res.Inputs)
	}
	out := PreviewFile{Path: "/out/movie.low.mp4", Source: movie, Media: src.reencoded("low").remuxed("mp4")}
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
	env := newExecEnv(true, fakeProber{})
	errs, err := runEnv(context.Background(), env, doc, map[string]any{"in": exampleDir(t)})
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
	// movie.mkv and movie.mp4 both become /out/movie.mp4.
	doc := simpleChain(videoDir(t, "movie.mkv", "movie.mp4"), []DocNode{
		node("c", "mock.container", map[string]any{"container": "mp4"}, nil),
	}, nil)
	doc.Nodes[0].Settings = map[string]any{"extensions": []any{"mkv", "mp4"}}
	res, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Inputs) != 2 || len(res.Outputs) != 1 || len(res.Errors) != 1 ||
		!strings.Contains(res.Errors[0].Msg, "already written") {
		t.Errorf("result = %+v", res)
	}
}

func TestLoadFolderListsSelectedExtensions(t *testing.T) {
	dir := videoDir(t, "Clip.MKV", "movie.mkv", "show.mp4", "trailer.avi", "notes.srt", "noext", ".hidden.mkv", "extra.mkv/")
	if err := os.Symlink(filepath.Join(dir, "movie.mkv"), filepath.Join(dir, "link.mkv")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		folder string
		exts   []string
		want   []string
		err    string // a substring of the error; empty for none
	}{
		{name: "matches any case, skips directories, symlinks and dot files", folder: dir,
			exts: []string{"mkv"}, want: []string{"Clip.MKV", "movie.mkv"}},
		{name: "several extensions in name order", folder: dir,
			exts: []string{"mp4", "mkv"}, want: []string{"Clip.MKV", "movie.mkv", "show.mp4"}},
		{name: "a path that is not clean", folder: dir + "/./", exts: []string{"avi"}, want: []string{"trailer.avi"}},
		{name: "no match is no error", folder: dir, exts: []string{"webm"}},
		{name: "no extensions select nothing", folder: dir},
		{name: "extensions are trimmed, lose a leading dot and match any case", folder: dir,
			exts: []string{" .MKV ", "Mp4"}, want: []string{"Clip.MKV", "movie.mkv", "show.mp4"}},
		{name: "a lone dot or blank selects nothing", folder: dir, exts: []string{".", " ", ""}},
		{name: "a missing folder", folder: filepath.Join(dir, "missing"), exts: []string{"mkv"}, err: "load folder: "},
		{name: "a file", folder: filepath.Join(dir, "movie.mkv"), exts: []string{"mkv"}, err: "load folder: "},
		{name: "a blank folder", folder: " \t", exts: []string{"mkv"}, err: "load folder: no folder given"},
		{name: "a relative folder", folder: "videos", exts: []string{"mkv"},
			err: `load folder: "videos" is not an absolute path`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := listVideos(tc.folder, tc.exts)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("names = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLoadFolderKeepsExtensionCase(t *testing.T) {
	dir := videoDir(t, "Clip.MKV")
	doc := simpleChain(dir, nil, nil)
	res, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "Clip.MKV")
	if len(res.Inputs) != 1 || res.Inputs[0].Path != src || len(res.Outputs) != 1 ||
		res.Outputs[0].Path != "/out/Clip.MKV" || res.Outputs[0].Source != src {
		t.Errorf("result = %+v", res)
	}
}

func TestLoadFolderFailureIsSourceError(t *testing.T) {
	doc := simpleChain(filepath.Join(t.TempDir(), "missing"), nil, nil)
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 0 || len(res.Errors) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if e := res.Errors[0]; e.Source != "load" || e.NodeID != "load" || e.Item != -1 ||
		!strings.HasPrefix(e.Msg, "load folder: ") {
		t.Errorf("error = %+v", e)
	}
}

// wiredExtensions loads folder with the extensions setting ["mp4"] and saves
// to /out; with wired, a list property "exts" with the options " .MKV ", avi
// and mp4 feeds load folder's extensions input.
func wiredExtensions(folder string, wired bool) Document {
	doc := simpleChain(folder, nil, nil)
	doc.Nodes[0].Settings["extensions"] = []any{"mp4"}
	if wired {
		doc.Nodes = append(doc.Nodes, node("exts", PropertyType,
			map[string]any{"name": "exts", "type": "list", "options": []any{" .MKV ", "avi", "mp4"}}, nil))
		doc.Edges = append(doc.Edges, edge("ex", "exts", "value", "load", "extensions"))
	}
	return doc
}

func TestLoadFolderWiredExtensions(t *testing.T) {
	dir := videoDir(t, "a.mkv", "b.MP4", "c.avi", ".d.mkv")
	tests := []struct {
		name  string
		doc   Document
		props map[string]any
		want  string // the one file loaded
	}{
		{name: "the wired pick replaces the setting", doc: wiredExtensions(dir, true),
			props: map[string]any{"exts": []any{" .MKV "}}, want: "a.mkv"},
		{name: "unwired, the setting applies", doc: wiredExtensions(dir, false), want: "b.MP4"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if ps := problems(tc.doc); len(ps) != 0 {
				t.Fatalf("problems = %v", ps)
			}
			res, err := RunDocument(context.Background(), tc.doc, tc.props, fakeProber{})
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{"/out/" + tc.want}; !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
				t.Errorf("run = %+v, want outputs %v", res, want)
			}
			pv, err := PreviewDocument(context.Background(), tc.doc, tc.props, fakeProber{})
			if err != nil {
				t.Fatal(err)
			}
			if len(pv.Inputs) != 1 || pv.Inputs[0].Path != filepath.Join(dir, tc.want) {
				t.Errorf("preview inputs = %+v, want only %s", pv.Inputs, tc.want)
			}
		})
	}
}

// TestLoadFolderInputs checks the inputs and their order: the web editor lists
// the sockets and the edit dialog's fields in it, extensions first.
func TestLoadFolderInputs(t *testing.T) {
	want := []flowgraph.Port{
		{Name: "extensions", Label: "Extensions", Type: "list", Optional: true},
		{Name: "folder", Label: "Folder", Type: "path"},
	}
	if got := loadFolder(newExecEnv(false, nil)).Inputs; !reflect.DeepEqual(got, want) {
		t.Errorf("inputs = %+v", got)
	}
}

func TestLoadFolderSettings(t *testing.T) {
	want := []flowgraph.Setting{{
		Name: "extensions", Label: "Extensions", Kind: flowgraph.KindMultiSelect, Options: videoExtensions,
		Default: []string{"mkv", "mp4"}, Required: true,
	}}
	if got := loadFolder(newExecEnv(false, nil)).Settings; !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %+v", got)
	}
}

func TestLoadFolderOptionsAreItsOwn(t *testing.T) {
	want := slices.Clone(videoExtensions)
	loadFolder(newExecEnv(false, nil)).Settings[0].Options[0] = "changed"
	if !slices.Equal(videoExtensions, want) {
		t.Errorf("videoExtensions = %v, want %v", videoExtensions, want)
	}
}

// failedChain loads the mkv and mp4 files of folder and saves them to /out;
// with wired, load folder's failed output goes to the save folder node
// "aside", which saves to /failed.
func failedChain(folder string, wired bool) Document {
	doc := simpleChain(folder, nil, nil)
	doc.Nodes[0].Settings["extensions"] = []any{"mkv", "mp4"}
	if wired {
		doc.Nodes = append(doc.Nodes, node("aside", "mock.save_folder", nil, map[string]any{"folder": "/failed"}))
		doc.Edges = append(doc.Edges, edge("ef", "load", "failed", "aside", "in"))
	}
	return doc
}

func TestLoadFolderOutputs(t *testing.T) {
	want := []flowgraph.Port{
		{Name: "files", Label: "Files", Type: "file", Stream: true},
		{Name: "failed", Label: "Failed", Type: "file", Stream: true, Error: true},
	}
	if got := loadFolder(newExecEnv(false, nil)).Outputs; !reflect.DeepEqual(got, want) {
		t.Errorf("outputs = %+v", got)
	}
}

func TestGraphWithoutFailedWireIsValid(t *testing.T) {
	for name, doc := range map[string]Document{
		"user example": userExample(), "failed chain": failedChain("/in", false),
	} {
		if ps := problems(doc); len(ps) != 0 {
			t.Errorf("%s: problems = %v", name, ps)
		}
	}
}

func TestLoadFolderFailedWired(t *testing.T) {
	dir := videoDir(t, "broken.mkv", "movie.mkv")
	res, err := RunDocument(context.Background(), failedChain(dir, true), nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/failed/broken.mkv", "/out/movie.mkv"}; !slices.Equal(res.Outputs, want) {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	e := res.Errors[0]
	if e.Source != "load" || e.Item != 0 || e.NodeID != "load" || !e.Handled ||
		e.Msg != filepath.Join(dir, "broken.mkv")+": "+errInvalidData.Error() {
		t.Errorf("error = %+v", e)
	}
}

func TestLoadFolderFailedUnwired(t *testing.T) {
	dir := videoDir(t, "broken.mkv", "movie.mkv")
	res, err := RunDocument(context.Background(), failedChain(dir, false), nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.mkv"}; !slices.Equal(res.Outputs, want) {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
	if len(res.Errors) != 1 || res.Errors[0].Handled || res.Errors[0].Item != 0 {
		t.Errorf("errors = %+v", res.Errors)
	}
}

func TestPreviewFailedFile(t *testing.T) {
	dir := videoDir(t, "broken.mkv", "movie.mkv")
	res, err := PreviewDocument(context.Background(), failedChain(dir, true), nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	broken, movie := filepath.Join(dir, "broken.mkv"), filepath.Join(dir, "movie.mkv")
	wantIn := []PreviewFile{{Path: broken}, {Path: movie, Media: fakeMedia("movie.mkv")}}
	if !reflect.DeepEqual(res.Inputs, wantIn) {
		t.Errorf("inputs = %+v, want %+v", res.Inputs, wantIn)
	}
	if len(res.Outputs) != 2 || !reflect.DeepEqual(res.Outputs[0], PreviewFile{Path: "/failed/broken.mkv", Source: broken}) {
		t.Errorf("outputs = %+v", res.Outputs)
	}
	if len(res.Errors) != 1 || !res.Errors[0].Handled {
		t.Errorf("errors = %+v", res.Errors)
	}
}

// TestPreviewFailedFileRemuxed sends a failed file, with no media, through a
// container change: its planned output keeps the unknown media, with no
// container made up for it.
func TestPreviewFailedFileRemuxed(t *testing.T) {
	dir := videoDir(t, "broken.mkv")
	doc := failedChain(dir, true)
	doc.Nodes = append(doc.Nodes, node("c", "mock.container", map[string]any{"container": "mp4"}, nil))
	doc.Edges[len(doc.Edges)-1] = edge("ef", "load", "failed", "c", "in")
	doc.Edges = append(doc.Edges, edge("ec", "c", "out", "aside", "in"))
	res, err := PreviewDocument(context.Background(), doc, nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	want := []PreviewFile{{Path: "/failed/broken.mp4", Source: filepath.Join(dir, "broken.mkv")}}
	if !reflect.DeepEqual(res.Outputs, want) {
		t.Errorf("outputs = %+v, want %+v", res.Outputs, want)
	}
	if len(res.Errors) != 1 || !res.Errors[0].Handled {
		t.Errorf("errors = %+v", res.Errors)
	}
}

// TestFailedFileThroughTransform sends a failed file, with no media, through
// a re-encode before saving it.
func TestFailedFileThroughTransform(t *testing.T) {
	doc := failedChain(videoDir(t, "broken.mkv"), true)
	doc.Nodes = append(doc.Nodes, node("re", "mock.reencode", map[string]any{"quality": "high"}, nil))
	doc.Edges[len(doc.Edges)-1] = edge("ef", "load", "failed", "re", "in")
	doc.Edges = append(doc.Edges, edge("er", "re", "out", "aside", "in"))
	res, err := RunDocument(context.Background(), doc, nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/failed/broken.high.mkv"}; !slices.Equal(res.Outputs, want) {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
	if len(res.Errors) != 1 || !res.Errors[0].Handled {
		t.Errorf("errors = %+v", res.Errors)
	}
}

// TestSinkFailureOnErrorPathIsUnhandled: a sink failing an item that arrived
// on the error path is an unhandled failure, though the first one was handled.
func TestSinkFailureOnErrorPathIsUnhandled(t *testing.T) {
	doc := failedChain(videoDir(t, "broken.mkv", "broken.mp4"), true)
	doc.Nodes[len(doc.Nodes)-1].Settings = map[string]any{"pattern": "{name}"}
	res, err := RunDocument(context.Background(), doc, nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	var handled int
	var unhandled []ItemError
	for _, e := range res.Errors {
		if e.Handled {
			handled++
		} else {
			unhandled = append(unhandled, e)
		}
	}
	if handled != 2 || len(unhandled) != 1 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	if e := unhandled[0]; e.NodeID != "aside" || !strings.Contains(e.Msg, "already written") {
		t.Errorf("unhandled error = %+v", e)
	}
}

func TestLoadFolderProbedMedia(t *testing.T) {
	dir := videoDir(t, "a.mkv")
	probed := Media{Container: "mkv", DurationSec: 12.5, SizeBytes: 4096, BitRate: 2621, Tracks: []Track{
		{Index: 0, Kind: TrackVideo, Codec: "av1", Width: 640, Height: 360, PixelFormat: "yuv420p10le", Default: true},
		{Index: 2, Kind: TrackAudio, Codec: "opus", Language: "jpn", Channels: 6, ChannelLayout: "5.1(side)"},
	}}
	pr := fakeProber{media: map[string]Media{"a.mkv": probed}}
	res, err := PreviewDocument(context.Background(), simpleChain(dir, nil, nil), nil, pr)
	if err != nil {
		t.Fatal(err)
	}
	want := []PreviewFile{{Path: filepath.Join(dir, "a.mkv"), Media: probed}}
	if !reflect.DeepEqual(res.Inputs, want) {
		t.Errorf("inputs = %+v, want %+v", res.Inputs, want)
	}
	if len(res.Outputs) != 1 || !reflect.DeepEqual(res.Outputs[0].Media, probed) {
		t.Errorf("outputs = %+v, want the probed media", res.Outputs)
	}
}

func TestLoadFolderProbeFailureGoesToFailed(t *testing.T) {
	dir := videoDir(t, "bad.mkv", "good.mkv")
	bad := filepath.Join(dir, "bad.mkv")
	pr := fakeProber{fail: map[string]error{
		"bad.mkv": &ffprobe.Error{Path: bad, Msg: "Invalid data found when processing input"},
	}}
	res, err := RunDocument(context.Background(), failedChain(dir, true), nil, pr)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/failed/bad.mkv", "/out/good.mkv"}; !slices.Equal(res.Outputs, want) {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
	want := []ItemError{{Source: "load", Item: 0, NodeID: "load", Handled: true,
		Msg: bad + ": ffprobe: Invalid data found when processing input"}}
	if !reflect.DeepEqual(res.Errors, want) {
		t.Errorf("errors = %+v, want %+v", res.Errors, want)
	}
}

// TestLoadFolderNoVideoTrack fails a file holding no video track, also one
// whose only video is cover art, with no media on its item or its input.
func TestLoadFolderNoVideoTrack(t *testing.T) {
	audio := Track{Index: 0, Kind: TrackAudio, Codec: "aac", Channels: 2}
	cover := Track{Index: 1, Kind: TrackVideo, Codec: "mjpeg", AttachedPic: true}
	tests := []struct {
		name  string
		media Media
	}{
		{"audio only", Media{Container: "mp4", Tracks: []Track{audio}}},
		{"cover art only", Media{Container: "mp4", Tracks: []Track{audio, cover}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := videoDir(t, "song.mp4")
			song := filepath.Join(dir, "song.mp4")
			pr := fakeProber{media: map[string]Media{"song.mp4": tc.media}}
			res, err := PreviewDocument(context.Background(), failedChain(dir, true), nil, pr)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Errors) != 1 || res.Errors[0].Msg != song+": no video track" || !res.Errors[0].Handled {
				t.Errorf("errors = %+v", res.Errors)
			}
			if want := []PreviewFile{{Path: song}}; !reflect.DeepEqual(res.Inputs, want) {
				t.Errorf("inputs = %+v, want %+v", res.Inputs, want)
			}
			want := []PreviewFile{{Path: "/failed/song.mp4", Source: song}}
			if !reflect.DeepEqual(res.Outputs, want) {
				t.Errorf("outputs = %+v, want %+v", res.Outputs, want)
			}
		})
	}
}

// TestLoadFolderProberUnavailableFailsSource fails load folder as a whole
// source when the prober cannot probe at all, also over a folder with no
// matching file, in a run and a preview alike. A folder that cannot be listed
// reports that first.
func TestLoadFolderProberUnavailableFailsSource(t *testing.T) {
	const unavailable = `ffprobe not available: exec: "ffprobe": executable file not found in $PATH`
	missing := filepath.Join(t.TempDir(), "missing")
	tests := []struct {
		name    string
		folder  string
		wantMsg string // prefix of the source error's message
	}{
		{"files", videoDir(t, "a.mkv", "b.mkv"), unavailable},
		{"empty folder", videoDir(t), unavailable},
		{"missing folder", missing, "load folder: open " + missing + ": "},
	}
	pr := UnavailableProber(errors.New(`exec: "ffprobe": executable file not found in $PATH`))
	checkSourceError := func(t *testing.T, errs []ItemError, wantMsg string) {
		t.Helper()
		if len(errs) != 1 {
			t.Fatalf("errors = %+v, want one", errs)
		}
		if e := errs[0]; e.Item != -1 || e.Handled || e.NodeID != "load" || !strings.HasPrefix(e.Msg, wantMsg) {
			t.Errorf("error = %+v, want an unhandled source error starting with %q", e, wantMsg)
		}
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := failedChain(tc.folder, true)
			run, err := RunDocument(context.Background(), doc, nil, pr)
			if err != nil {
				t.Fatal(err)
			}
			if len(run.Outputs) != 0 {
				t.Errorf("run outputs = %v, want none", run.Outputs)
			}
			checkSourceError(t, run.Errors, tc.wantMsg)

			pv, err := PreviewDocument(context.Background(), doc, nil, pr)
			if err != nil {
				t.Fatal(err)
			}
			if len(pv.Inputs) != 0 || len(pv.Outputs) != 0 {
				t.Errorf("inputs %+v, outputs %+v, want none", pv.Inputs, pv.Outputs)
			}
			checkSourceError(t, pv.Errors, tc.wantMsg)
		})
	}
}

// TestLoadFolderProbeTimeout fails a file whose probe outlives the per-file
// timeout, while the run goes on.
func TestLoadFolderProbeTimeout(t *testing.T) {
	dir := videoDir(t, "a.mkv")
	env := newExecEnv(false, fakeProber{block: true})
	env.probeTimeout = 20 * time.Millisecond
	errs, err := runEnv(context.Background(), env, failedChain(dir, true), nil)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(errs) != 1 || errs[0].Item != 0 || !errs[0].Handled ||
		!strings.HasPrefix(errs[0].Msg, filepath.Join(dir, "a.mkv")+": ") {
		t.Errorf("errors = %+v", errs)
	}
	if want := []string{"/failed/a.mkv"}; !slices.Equal(env.written.outputs(), want) {
		t.Errorf("outputs = %v, want %v", env.written.outputs(), want)
	}
}

func TestLoadFolderCanceledRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(20*time.Millisecond, cancel)
	doc := failedChain(videoDir(t, "a.mkv"), true)
	done := make(chan error, 1)
	go func() {
		_, err := RunDocument(ctx, doc, nil, fakeProber{block: true})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end after its context was canceled")
	}
}

func TestNewExecEnvProbeTimeout(t *testing.T) {
	if got := newExecEnv(false, nil).probeTimeout; got != probeTimeout || probeTimeout != 60*time.Second {
		t.Errorf("probe timeout = %v (default %v), want 60s", got, probeTimeout)
	}
}
