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
	if !slices.ContainsFunc(problems(doc), func(p Problem) bool { return p.Pointer == "/graph/nodes/1" }) {
		t.Errorf("problems = %v, want one on the If node", problems(doc))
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
