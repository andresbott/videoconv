package pipelines

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sizedProber is a fakeProber giving big.mkv a 3840×2160 video track and
// small.mkv a 1280×720 one, the rest as fakeMedia.
func sizedProber() fakeProber {
	sized := func(name string, w, h int) Media {
		m := fakeMedia(name)
		m.Tracks[0].Width, m.Tracks[0].Height = w, h
		return m
	}
	return fakeProber{media: map[string]Media{
		"big.mkv": sized("big.mkv", 3840, 2160), "small.mkv": sized("small.mkv", 1280, 720),
	}}
}

// ifDoc loads the mkv files of folder, from the load folder output from, into
// an If (height greater than 1080): Then goes through a Re-encode H.265 tagged
// down and an mp4 Container, Else through one tagged keep and another mp4
// Container, both saved to /out. A load folder output that is not from goes
// straight to the save node.
func ifDoc(folder, from string) Document {
	doc := Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv"}}, map[string]any{"folder": folder}),
			node("if", "mock.if", map[string]any{"measure": "height", "operator": "gt", "value": float64(1080)}, nil),
			node("down", "mock.reencode", fixedBitrate(3000, "down"), nil),
			node("keep", "mock.reencode", fixedBitrate(3000, "keep"), nil),
			node("cd", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("ck", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
		},
		Edges: []DocEdge{
			edge("e0", "load", from, "if", "in"),
			edge("e1", "if", "then", "down", "in"),
			edge("e2", "if", "else", "keep", "in"),
			edge("e3", "down", "out", "cd", "video_1"),
			edge("e4", "keep", "out", "ck", "video_1"),
			edge("e5", "cd", "out", "save", "in"),
			edge("e6", "ck", "out", "save", "in"),
		},
	}
	if from != "files" {
		doc.Edges = append(doc.Edges, edge("e7", "load", "files", "save", "in"))
	}
	return doc
}

// assertRoutes runs and previews doc on a folder of big.mkv and small.mkv and
// checks both write exactly want, with no errors.
func assertRoutes(t *testing.T, doc Document, want []string) {
	t.Helper()
	res, err := RunDocument(context.Background(), doc, nil, sizedProber())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
		t.Errorf("run outputs = %v, errors = %+v, want %v", res.Outputs, res.Errors, want)
	}
	pv, err := PreviewDocument(context.Background(), doc, nil, sizedProber())
	if err != nil {
		t.Fatal(err)
	}
	var planned []string
	for _, f := range pv.Outputs {
		planned = append(planned, f.Path)
	}
	if !slices.Equal(planned, want) || len(pv.Errors) != 0 {
		t.Errorf("preview outputs = %v, errors = %+v, want %v", planned, pv.Errors, want)
	}
}

func TestIfRoutesByHeight(t *testing.T) {
	doc := ifDoc(videoDir(t, "big.mkv", "small.mkv"), "files")
	assertRoutes(t, doc, []string{"/out/big.down.mp4", "/out/small.keep.mp4"})
}

// TestIfFailsFileWithoutMedia wires load folder's Failed into an If: the
// broken file, with no media, fails at the If; it does not go on to Else.
func TestIfFailsFileWithoutMedia(t *testing.T) {
	dir := videoDir(t, "broken.mkv")
	res, err := RunDocument(context.Background(), ifDoc(dir, "failed"), nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 0 {
		t.Errorf("outputs = %v, want none", res.Outputs)
	}
	var unhandled []ItemError
	for _, e := range res.Errors {
		if !e.Handled {
			unhandled = append(unhandled, e)
		}
	}
	path := filepath.Join(dir, "broken.mkv")
	if len(unhandled) != 1 || unhandled[0].NodeID != "if" || !strings.HasPrefix(unhandled[0].Msg, path+": ") ||
		!strings.Contains(unhandled[0].Msg, "no video track to test") {
		t.Errorf("errors = %+v, want one unhandled failure at the If naming %s", res.Errors, path)
	}
}

func TestIfUnwiredElseIsAProblem(t *testing.T) {
	doc := ifDoc("/in", "files")
	doc.Edges = slices.DeleteFunc(doc.Edges, func(e DocEdge) bool { return e.From.Port == "else" })
	want := Problem{Pointer: "/graph/nodes/1", Msg: `stream output "else" is not connected`}
	if !slices.Contains(problems(doc), want) {
		t.Errorf("problems = %v, want %v", problems(doc), want)
	}
}

// The If node's measures.
var measures = []string{measureVideoBitrate, measureFileBitrate, measureHeight, measureWidth}

func TestMediaMeasure(t *testing.T) {
	movie := fakeMedia("a.mkv")
	coverFirst := Media{Tracks: []Track{
		{Kind: TrackVideo, Codec: "mjpeg", Width: 300, Height: 300, AttachedPic: true},
		{Kind: TrackVideo, Codec: "hevc", Width: 3840, Height: 2160, BitRate: 20_000_000},
	}}
	estimated := Media{BitRate: 10_000_000, DurationSec: 60, Tracks: []Track{
		{Kind: TrackVideo, Codec: "hevc", Width: 1920, Height: 1080},
		{Kind: TrackAudio, Codec: "aac", BitRate: 2_000_000},
	}}
	unknown := estimated
	unknown.BitRate = 0
	// unsized has a video track ffprobe could not size.
	unsized := Media{Tracks: []Track{{Kind: TrackVideo, Codec: "hevc", BitRate: 8_000_000}}}
	cases := []struct {
		name    string
		m       Media
		measure string
		want    float64
		err     string
	}{
		{"height", movie, measureHeight, 1080, ""},
		{"width", movie, measureWidth, 1920, ""},
		{"video bitrate", movie, measureVideoBitrate, 8000, ""},
		{"file bitrate", movie, measureFileBitrate, float64(movie.BitRate) / 1000, ""},
		{"cover art first", coverFirst, measureHeight, 2160, ""},
		{"estimated video bitrate", estimated, measureVideoBitrate, 8000, ""},
		{"unknown video bitrate", unknown, measureVideoBitrate, 0, "bit rate unknown"},
		{"unknown file bitrate", unknown, measureFileBitrate, 0, "bit rate unknown"},
		{"file bitrate from size", Media{SizeBytes: 75_000_000, DurationSec: 60, Tracks: unknown.Tracks},
			measureFileBitrate, 10_000, ""},
		{"unknown height", unsized, measureHeight, 0, "size unknown"},
		{"unknown width", unsized, measureWidth, 0, "size unknown"},
	}
	for _, ms := range measures {
		cases = append(cases, struct {
			name    string
			m       Media
			measure string
			want    float64
			err     string
		}{"no media " + ms, Media{}, ms, 0, "no video track to test"})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.m.measure(tc.measure)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("measure = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestMediaMeasureUnknown(t *testing.T) {
	if _, err := fakeMedia("a.mkv").measure("loudness"); err == nil {
		t.Fatal("expected an error for an unknown measure")
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		op   string
		a, b float64
		want bool
	}{
		{opGreater, 1, 1, false}, {opLess, 1, 1, false}, {opAtLeast, 1, 1, true}, {opAtMost, 1, 1, true},
		{opGreater, 2, 1, true}, {opLess, 1, 2, true}, {opGreater, 1, 2, false}, {opLess, 2, 1, false},
		{opAtLeast, 2, 1, true}, {opAtMost, 2, 1, false}, {"eq", 1, 1, false},
	}
	for _, tc := range cases {
		if got := compare(tc.op, tc.a, tc.b); got != tc.want {
			t.Errorf("compare(%s, %v, %v) = %t, want %t", tc.op, tc.a, tc.b, got, tc.want)
		}
	}
}

// mergeDoc is ifDoc(folder, "files") with both Re-encodes feeding one video
// Merge whose output goes into one mp4 Container.
func mergeDoc(folder string) Document {
	doc := ifDoc(folder, "files")
	doc.Nodes = slices.DeleteFunc(doc.Nodes, func(n DocNode) bool { return n.ID == "cd" || n.ID == "ck" })
	doc.Nodes = append(doc.Nodes, videoMerge(), containerNode("mp4"))
	doc.Edges = append(doc.Edges[:3],
		edge("e3", "down", "out", "m", "in_1"), edge("e4", "keep", "out", "m", "in_2"),
		edge("e5", "m", "out", "c", "video_1"), edge("e6", "c", "out", "save", "in"))
	return doc
}

// videoMerge is a Merge node "m" of type video, the default, which a new node
// stores as the setting is required.
func videoMerge() DocNode { return node("m", "mock.merge", map[string]any{"type": "video"}, nil) }

func TestMergeJoinsIfBranches(t *testing.T) {
	doc := mergeDoc(videoDir(t, "big.mkv", "small.mkv"))
	if ps := problems(doc); len(ps) != 0 {
		t.Fatalf("problems = %v", ps)
	}
	assertRoutes(t, doc, []string{"/out/big.down.mp4", "/out/small.keep.mp4"})
}

// TestMergeInputIsNumbered: like a Container's inputs, the Merge's input is a
// group of numbered instances, one wire each; its bare name is no input.
func TestMergeInputIsNumbered(t *testing.T) {
	cases := map[string]struct {
		in1, in2 string
		want     string
	}{
		"two wires into one instance": {"in_1", "in_1", `input "in_1" has more than one wire`},
		"the bare group name":         {"in", "in_2", `"in" is not an input port of node "m"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			doc := mergeDoc("/in")
			for i, e := range doc.Edges {
				switch e.ID {
				case "e3":
					doc.Edges[i].To.Port = tc.in1
				case "e4":
					doc.Edges[i].To.Port = tc.in2
				}
			}
			if ps := problems(doc); !slices.ContainsFunc(ps, func(p Problem) bool { return p.Msg == tc.want }) {
				t.Errorf("problems = %v, want %q", ps, tc.want)
			}
		})
	}
}

// TestMergeTwoItemsFailAtContainer: a file that reaches a Merge on two wires
// gives it two items, which fails the file at the Container after it.
func TestMergeTwoItemsFailAtContainer(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv", "show.mkv"), nil, nil)
	doc.Nodes = append(doc.Nodes, node("a", "mock.reencode", fixedBitrate(3000, "a"), nil),
		node("b", "mock.reencode", fixedBitrate(3000, "b"), nil), videoMerge(), containerNode("mp4"))
	doc.Edges = []DocEdge{
		edge("e0", "load", "files", "a", "in"), edge("e1", "load", "files", "b", "in"),
		edge("e2", "a", "out", "m", "in_1"), edge("e3", "b", "out", "m", "in_2"),
		edge("e4", "m", "out", "c", "video_1"), edge("e5", "c", "out", "save", "in"),
	}
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 0 {
		t.Errorf("outputs = %v, want none", res.Outputs)
	}
	if len(res.Errors) != 2 {
		t.Fatalf("errors = %+v, want one per file", res.Errors)
	}
	for _, e := range res.Errors {
		if e.Handled || e.NodeID != "c" || !strings.Contains(e.Msg, "got 2 items for one source item") {
			t.Errorf("error = %+v", e)
		}
	}
}

func TestMergeTypeSetsPorts(t *testing.T) {
	audio := mergeDoc("/in")
	for i, n := range audio.Nodes {
		if n.ID == "m" {
			audio.Nodes[i].Settings = map[string]any{"type": "audio"}
		}
	}
	intoAudio := mergeDoc("/in")
	for i, e := range intoAudio.Edges {
		if e.From.Node == "m" {
			intoAudio.Edges[i].To.Port = "audio_1"
		}
	}
	for name, doc := range map[string]Document{"audio merge fed by video": audio, "video merge into audio": intoAudio} {
		t.Run(name, func(t *testing.T) {
			ps := problems(doc)
			if !slices.ContainsFunc(ps, func(p Problem) bool { return p.Msg == "cannot connect video to audio" }) {
				t.Errorf("problems = %v, want cannot connect video to audio", ps)
			}
		})
	}
}

// TestMergeStoredFileTypeUsesVideo: a Merge saved with a Type that is not an
// option has the select's setting problem, and its ports take the default
// type, video, so its wires still fit.
func TestMergeStoredFileTypeUsesVideo(t *testing.T) {
	doc := mergeDoc("/in")
	for i, n := range doc.Nodes {
		if n.ID == "m" {
			doc.Nodes[i].Settings = map[string]any{"type": "file"}
		}
	}
	ps := problems(doc)
	if len(ps) != 1 || !strings.HasSuffix(ps[0].Pointer, "/settings/type") {
		t.Errorf("problems = %v, want only the Type setting's", ps)
	}
}
