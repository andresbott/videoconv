package pipelines

import (
	"context"
	"errors"
	"fmt"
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

// userExample loads the mkv and mp4 files of the folder in its property "in",
// re-encodes each to H.265 at 5 000 kbps tagged high and to H.264 at 3 000
// kbps tagged low, puts each video into an mp4 and an mkv Container, also
// re-encodes each to AV1 at 1 400 kbps tagged av1 into an mkv Container, and
// saves all five files into /out. The AV1 branch starts at an If (height at
// least 0) whose Then every file takes; its Else goes straight to the save.
// The AV1 video passes a Merge before its Container. Each Container also
// takes the audio of one audio node: AAC into the high mp4, Opus and Copy
// audio into the high mkv, AC3 into the low mp4, MP3 into the low mkv, and
// FLAC, fed by the If's Then, into the AV1 mkv.
func userExample() Document {
	return Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("in", "property", map[string]any{"name": "in", "type": "path"}, nil),
			node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv", "mp4"}}, nil),
			node("hi", "mock.reencode", fixedBitrate(5000, "high"), nil),
			node("lo", "mock.reencode_h264", fixedBitrate(3000, "low"), nil),
			node("hi4", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("hik", "mock.container", map[string]any{"container": "mkv"}, nil),
			node("lo4", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("lok", "mock.container", map[string]any{"container": "mkv"}, nil),
			node("av", "mock.reencode_av1", fixedBitrate(1400, "av1"), nil),
			node("avk", "mock.container", map[string]any{"container": "mkv"}, nil),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
			node("if", "mock.if", map[string]any{"measure": "height", "operator": "ge", "value": float64(0)}, nil),
			node("merge", "mock.merge", map[string]any{"type": "video"}, nil),
			node("aac", "mock.audio_aac", audioDefaults(96, 160, 384), nil),
			node("opus", "mock.audio_opus", audioDefaults(64, 128, 256), nil),
			node("ac3", "mock.audio_ac3", audioDefaults(96, 192, 448), nil),
			node("mp3", "mock.audio_mp3", map[string]any{"channels": "keep", "bitrateMono": float64(96), "bitrateStereo": float64(192)}, nil),
			node("flac", "mock.audio_flac", map[string]any{"channels": "keep"}, nil),
			node("copy", "mock.audio_copy", nil, nil),
		},
		Edges: []DocEdge{
			edge("e0", "in", "value", "load", "folder"),
			edge("e1", "load", "files", "hi", "in"),
			edge("e2", "load", "files", "lo", "in"),
			edge("e3", "hi", "out", "hi4", "video_1"),
			edge("e4", "hi", "out", "hik", "video_1"),
			edge("e5", "lo", "out", "lo4", "video_1"),
			edge("e6", "lo", "out", "lok", "video_1"),
			edge("e7", "hi4", "out", "save", "in"),
			edge("e8", "hik", "out", "save", "in"),
			edge("e9", "lo4", "out", "save", "in"),
			edge("e10", "lok", "out", "save", "in"),
			edge("e11", "load", "files", "if", "in"),
			edge("e12", "av", "out", "merge", "in_1"),
			edge("e13", "avk", "out", "save", "in"),
			edge("e14", "if", "then", "av", "in"),
			edge("e15", "if", "else", "save", "in"),
			edge("e16", "merge", "out", "avk", "video_1"),
			edge("e17", "load", "files", "aac", "in"),
			edge("e18", "aac", "out", "hi4", "audio_1"),
			edge("e19", "load", "files", "opus", "in"),
			edge("e20", "opus", "out", "hik", "audio_1"),
			edge("e21", "load", "files", "copy", "in"),
			edge("e22", "copy", "out", "hik", "audio_2"),
			edge("e23", "load", "files", "ac3", "in"),
			edge("e24", "ac3", "out", "lo4", "audio_1"),
			edge("e25", "load", "files", "mp3", "in"),
			edge("e26", "mp3", "out", "lok", "audio_1"),
			edge("e27", "if", "then", "flac", "in"),
			edge("e28", "flac", "out", "avk", "audio_1"),
		},
	}
}

// fixedBitrate is the settings of a Re-encode node at a fixed bit rate of
// kbps, as JSON numbers, with tag.
func fixedBitrate(kbps float64, tag string) map[string]any {
	return map[string]any{"qualityMode": "fixed_bitrate", "bitrate": kbps, "tag": tag}
}

// audioDefaults is the settings of an audio encoder node keeping the
// channels, with the bitrates mono, stereo and surround in kbps, as JSON
// numbers.
func audioDefaults(mono, stereo, surround float64) map[string]any {
	return map[string]any{"channels": "keep", "bitrateMono": mono, "bitrateStereo": stereo, "bitrateSurround": surround}
}

// byHeight is the settings of a Re-encode node in bitrate_by_height mode
// with the default bitrates, as JSON numbers, and tag.
func byHeight(tag string) map[string]any {
	return map[string]any{"bitrateSmall": float64(1500), "bitrateMedium": float64(1900), "bitrateHigh": float64(2200), "tag": tag}
}

// mustReencode returns m.reencoded(c, e), failing the test on an error.
func mustReencode(t *testing.T, m Media, c videoCodec, e encodeSettings) Media {
	t.Helper()
	got, err := m.reencoded(c, e)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRunUserExample(t *testing.T) {
	res, err := RunDocument(context.Background(), userExample(), map[string]any{"in": exampleDir(t)}, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/out/movie.high.mp4", "/out/movie.high.mkv", "/out/movie.low.mp4", "/out/movie.low.mkv", "/out/movie.av1.mkv",
		"/out/show.high.mp4", "/out/show.high.mkv", "/out/show.low.mp4", "/out/show.low.mkv", "/out/show.av1.mkv",
	}
	if strings.Join(res.Outputs, ",") != strings.Join(want, ",") {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
	if len(res.Errors) != 0 {
		t.Errorf("errors = %v", res.Errors)
	}
}

// simpleChain loads the mkv files of folder, passes them through mid and
// saves them to /out. A Container in mid takes the item on its video_1 input.
func simpleChain(folder string, mid []DocNode, saveSettings map[string]any) Document {
	nodes := []DocNode{
		node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv"}}, map[string]any{"folder": folder}),
	}
	nodes = append(nodes, mid...)
	nodes = append(nodes, node("save", "mock.save_folder", saveSettings, map[string]any{"folder": "/out"}))
	var edges []DocEdge
	prev, port := "load", "files"
	for i, n := range nodes[1:] {
		in := "in"
		if n.Type == "mock.container" {
			in = "video_1"
		}
		edges = append(edges, edge("e"+string(rune('0'+i)), prev, port, n.ID, in))
		prev, port = n.ID, "out"
	}
	return Document{Version: DocVersion, Nodes: nodes, Edges: edges}
}

// containerNode is a Container node "c" in container c.
func containerNode(c string) DocNode {
	return node("c", "mock.container", map[string]any{"container": c}, nil)
}

// reencodeIntoContainer is a Re-encode node with tag at a fixed 3 000 kbps
// and a Container node in container c, for simpleChain.
func reencodeIntoContainer(tag, c string) []DocNode {
	return []DocNode{node("re", "mock.reencode", fixedBitrate(3000, tag), nil), containerNode(c)}
}

func TestReencodeAndContainerPorts(t *testing.T) {
	for _, re := range []NodeType{reencode(reencodeH265()), reencode(reencodeH264()), reencode(reencodeAV1())} {
		wantRe := []flowgraph.Port{{Name: "out", Label: "Video", Type: "video", Stream: true}}
		if !reflect.DeepEqual(re.Outputs, wantRe) || !reflect.DeepEqual(re.Inputs, []flowgraph.Port{fileIn}) {
			t.Errorf("%s ports: inputs %+v, outputs %+v", re.ID, re.Inputs, re.Outputs)
		}
	}
	c := container()
	wantIn := []flowgraph.Port{
		{Name: "video", Label: "Video", Type: "video", Stream: true, Repeat: true},
		{Name: "audio", Label: "Audio", Type: "audio", Stream: true, Repeat: true, Optional: true},
		{Name: "subtitle", Label: "Subtitle", Type: "subtitle", Stream: true, Repeat: true, Optional: true},
	}
	if !reflect.DeepEqual(c.Inputs, wantIn) || !reflect.DeepEqual(c.Outputs, []flowgraph.Port{fileOut}) {
		t.Errorf("container ports: inputs %+v, outputs %+v", c.Inputs, c.Outputs)
	}
	if !flowgraph.IsJoin(c) || c.Process != nil || c.Combine == nil {
		t.Error("the container must be a join with Combine and no Process")
	}
}

// TestReencodeOutputsOnlyVideo re-encodes an item holding video, audio,
// subtitle and cover art: its video stream keeps the re-encoded video and the
// cover art only, with their ffprobe indexes, its bit rate theirs.
func TestReencodeOutputsOnlyVideo(t *testing.T) {
	in := fakeMedia("movie.mkv")
	cover := Track{Index: 4, Kind: TrackVideo, Codec: "mjpeg", Width: 600, Height: 900, AttachedPic: true}
	in.Tracks = append(in.Tracks, cover)
	got, out, err := reencode(reencodeH265()).Process(context.Background(),
		flowgraph.NodeContext{Settings: fixedBitrate(3000, "")}, video{Name: "movie", Media: in})
	if err != nil || out != "" {
		t.Fatalf("out %q, err %v", out, err)
	}
	wantTracks := []Track{mustReencode(t, in, codecHEVC, encodeSettings{Mode: modeFixedBitrate, Bitrate: 3000}).Tracks[0], cover}
	m := got.Media
	if !reflect.DeepEqual(m.Tracks, wantTracks) || wantTracks[0].Codec != "hevc" {
		t.Errorf("tracks = %+v, want %+v", m.Tracks, wantTracks)
	}
	if m.DurationSec != in.DurationSec || m.BitRate != 3_000_000 || m.SizeBytes != int64(3_000_000*in.DurationSec/8) {
		t.Errorf("duration %v, bit rate %d, size %d", m.DurationSec, m.BitRate, m.SizeBytes)
	}
	if len(in.Tracks) != 5 || in.Tracks[1].Kind != TrackAudio {
		t.Errorf("the input media was changed: %+v", in.Tracks)
	}
}

// TestContainerComposes joins two video inputs, an audio and a subtitle one
// into one file: name, tags and source from video_2, the lowest instance
// (video_10 sorts before it as text), tracks of each input's kind only, video,
// then audio, then subtitle, in instance order, renumbered from 0.
func TestContainerComposes(t *testing.T) {
	hevc := func(index int, rate int64) Track {
		return Track{Index: index, Kind: TrackVideo, Codec: "hevc", BitRate: rate, Width: 1920, Height: 1080}
	}
	aac := Track{Index: 1, Kind: TrackAudio, Codec: "aac", Language: "eng", BitRate: 192_000}
	sub := Track{Index: 3, Kind: TrackSubtitle, Codec: "mov_text", Language: "eng"}
	low := video{Name: "a", Tags: []string{"lo"}, Ext: ".mkv", Source: "/in/a.mkv",
		Media: Media{Container: "mkv", DurationSec: 100, Tracks: []Track{hevc(0, 2_000_000)}}}
	high := video{Name: "b", Tags: []string{"hq"}, Ext: ".mp4", Source: "/in/b.mp4",
		Media: Media{Container: "mp4", DurationSec: 90, Tracks: []Track{hevc(2, 5_000_000)}}}
	in := map[string]video{
		"video_10":   high,
		"video_2":    low,
		"audio_1":    {Name: "c", Media: Media{DurationSec: 80, Tracks: []Track{hevc(0, 8_000_000), aac}}},
		"subtitle_1": {Name: "d", Media: Media{DurationSec: 120, Tracks: []Track{aac, sub}}},
	}
	got, out, err := container().Combine(context.Background(),
		flowgraph.NodeContext{Settings: map[string]any{"container": "mkv"}}, in)
	if err != nil || out != "" {
		t.Fatalf("out %q, err %v", out, err)
	}
	const rate = 2_000_000 + 5_000_000 + 192_000
	want := video{Name: "a", Tags: []string{"lo"}, Ext: ".mkv", Source: "/in/a.mkv", Media: Media{
		Container: "mkv", DurationSec: 120, BitRate: rate, SizeBytes: rate * 120 / 8,
		Tracks: []Track{hevc(0, 2_000_000), hevc(1, 5_000_000),
			{Index: 2, Kind: TrackAudio, Codec: "aac", Language: "eng", BitRate: 192_000},
			{Index: 3, Kind: TrackSubtitle, Codec: "subrip", Language: "eng"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if high.Media.Tracks[0].Index != 2 || in["subtitle_1"].Media.Tracks[1].Codec != "mov_text" {
		t.Error("the input media was changed")
	}
}

// TestContainerEdgeCases: a failed file's unknown media stays unknown, and a
// call without a video input, or with an input that is none of the
// Container's, fails instead of making a file up.
func TestContainerEdgeCases(t *testing.T) {
	nc := flowgraph.NodeContext{Settings: map[string]any{"container": "mp4"}}
	got, _, err := container().Combine(context.Background(), nc,
		map[string]video{"video_1": {Name: "broken", Ext: ".mkv", Source: "/in/broken.mkv", Err: "boom"}})
	if want := (video{Name: "broken", Ext: ".mp4", Source: "/in/broken.mkv", Err: "boom"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("unknown media: got %+v, %v; want %+v", got, err, want)
	}
	for name, in := range map[string]map[string]video{
		"no input":         {},
		"no video input":   {"audio_1": {}},
		"an unknown input": {"video_1": {}, "extra_1": {}},
	} {
		if _, _, err := container().Combine(context.Background(), nc, in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// TestReencodeToSaveIsInvalid: a video stream is not a file, so Re-encode
// cannot feed Save to folder.
func TestReencodeToSaveIsInvalid(t *testing.T) {
	doc := simpleChain("/in", []DocNode{node("re", "mock.reencode", byHeight(""), nil)}, nil)
	var got []string
	for _, p := range problems(doc) {
		got = append(got, p.Pointer+" "+p.Msg)
	}
	if want := "/graph/edges/1 cannot connect video to file"; !slices.Contains(got, want) {
		t.Errorf("problems = %v, want %q among them", got, want)
	}
}

// TestLoadFolderToContainerIsInvalid: a file is not a video stream, so Load
// folder cannot feed a Container without a Re-encode between them.
func TestLoadFolderToContainerIsInvalid(t *testing.T) {
	doc := simpleChain("/in", []DocNode{containerNode("mp4")}, nil)
	var got []string
	for _, p := range problems(doc) {
		got = append(got, p.Pointer+" "+p.Msg)
	}
	if want := "/graph/edges/0 cannot connect file to video"; !slices.Contains(got, want) {
		t.Errorf("problems = %v, want %q among them", got, want)
	}
}

// TestRunThroughContainer runs and previews Load folder → Re-encode →
// Container → Save to folder: the file takes the Container's extension, and
// its planned media holds only the video, as nothing feeds audio.
func TestRunThroughContainer(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv"), reencodeIntoContainer("hq", "mp4"), nil)
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.hq.mp4"}; !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
		t.Errorf("outputs = %v, errors = %v, want %v", res.Outputs, res.Errors, want)
	}
	pv, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Outputs) != 1 || pv.Outputs[0].Media.Container != "mp4" || len(pv.Outputs[0].Media.Tracks) != 1 ||
		pv.Outputs[0].Media.Tracks[0].Kind != TrackVideo {
		t.Errorf("preview outputs = %+v, want one mp4 holding one video track", pv.Outputs)
	}
}

// TestPreviewThroughReencodeAV1 previews Load folder → Re-encode AV1 at 10-bit
// (a fixed bitrate, as the bitrate settings are required) → mkv Container →
// Save to folder: the output's video track is AV1 Main in 10-bit 4:2:0.
func TestPreviewThroughReencodeAV1(t *testing.T) {
	settings := fixedBitrate(1400, "")
	settings["bitDepth"] = "10bit"
	doc := simpleChain(videoDir(t, "movie.mkv"), []DocNode{
		node("re", "mock.reencode_av1", settings, nil), containerNode("mkv"),
	}, nil)
	pv, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Outputs) != 1 || len(pv.Outputs[0].Media.Tracks) == 0 {
		t.Fatalf("preview outputs = %+v, want one file with a track", pv.Outputs)
	}
	got := pv.Outputs[0].Media.Tracks[0]
	if got.Codec != "av1" || got.Profile != "Main" || got.PixelFormat != "yuv420p10le" {
		t.Errorf("track 0 = %s %s %s, want av1 Main yuv420p10le", got.Codec, got.Profile, got.PixelFormat)
	}
}

// TestFailedFileBesideContainer loads a broken and a good file into
// Re-encode → Container → Save, the broken one going to its wired Failed
// output: it is a handled failure only, the Container adds none, and the good
// file is saved.
func TestFailedFileBesideContainer(t *testing.T) {
	doc := simpleChain(videoDir(t, "broken.mkv", "movie.mkv"), reencodeIntoContainer("", "mp4"), nil)
	doc.Nodes = append(doc.Nodes, node("aside", "mock.save_folder", nil, map[string]any{"folder": "/failed"}))
	doc.Edges = append(doc.Edges, edge("ef", "load", "failed", "aside", "in"))
	for name, preview := range map[string]bool{"run": false, "preview": true} {
		t.Run(name, func(t *testing.T) {
			errs, err := runEnv(context.Background(), newExecEnv(preview, brokenProber()), doc, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(errs) != 1 || errs[0].NodeID != "load" || !errs[0].Handled {
				t.Errorf("errors = %+v, want the one handled failure of load", errs)
			}
		})
	}
	res, err := RunDocument(context.Background(), doc, nil, brokenProber())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/failed/broken.mkv", "/out/movie.mp4"}; !slices.Equal(res.Outputs, want) {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
	}
}

func TestCustomTagAndPattern(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv"), reencodeIntoContainer("hq", "mp4"),
		map[string]any{"pattern": "{name}-{tags}.{ext}"})
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 1 || res.Outputs[0] != "/out/movie-.hq.mp4" {
		t.Errorf("outputs = %v", res.Outputs)
	}
}

func TestNoTagsNoDot(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv"), nil, nil)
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
			node("re", "mock.reencode", byHeight(""), nil),
			node("a", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("b", "mock.container", map[string]any{"container": "mp4"}, nil),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
		},
		Edges: []DocEdge{
			edge("e0", "load", "files", "re", "in"),
			edge("e1", "re", "out", "a", "video_1"),
			edge("e2", "re", "out", "b", "video_1"),
			edge("e3", "a", "out", "save", "in"),
			edge("e4", "b", "out", "save", "in"),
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
		"mock.load_folder", "mock.reencode", "mock.reencode_h264", "mock.reencode_av1", "mock.audio_aac", "mock.audio_opus",
		"mock.audio_ac3", "mock.audio_mp3", "mock.audio_flac", "mock.audio_copy", "mock.container", "mock.if",
		"mock.merge", "mock.save_folder",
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

// defaultEncodeSettings is the encodeSettings of a Re-encode node of r holding
// its type's defaults, as Go numbers, as the runner passes them.
func defaultEncodeSettings(r reencoder) encodeSettings {
	return encodeSettingsOf(settingsWithDefaults(reencode(r)), r.profile.Name)
}

// withCodec is m with its first track, the fake movie's video, in codec.
func withCodec(m Media, codec string) Media {
	m.Tracks = slices.Clone(m.Tracks)
	m.Tracks[0].Codec = codec
	return m
}

// TestReencodedPrediction predicts the video track of the fake 1920×1080,
// 8 000 kbps movie, in hevc, after a Re-encode H.265.
func TestReencodedPrediction(t *testing.T) {
	in := withCodec(fakeMedia("movie.mkv"), "hevc")
	withMax := func(e encodeSettings, h int) encodeSettings { e.MaxHeight = h; return e }
	// high is the fake movie with its video track h px high, still 8 000 kbps,
	// above every default target.
	high := func(h int) Media {
		m := in
		m.Tracks = slices.Clone(in.Tracks)
		m.Tracks[0].Height = h
		return m
	}
	// cover adds a cover art taller than 720 px with an unknown bit rate.
	cover := in
	cover.Tracks = append(slices.Clone(in.Tracks), Track{Index: 4, Kind: TrackVideo, Codec: "mjpeg", Width: 600, Height: 900, AttachedPic: true})
	// unknown is a 720p hevc movie whose video track has no bit rate, as in an
	// ffmpeg-made mkv without BPS tags, in a file of bit rate f whose size is
	// f times the duration.
	unknown := func(f, audio int64) Media {
		m := Media{Container: "mkv", DurationSec: 600, BitRate: f, Tracks: []Track{
			{Index: 0, Kind: TrackVideo, Codec: "hevc", Width: 1280, Height: 720},
			{Index: 1, Kind: TrackAudio, Codec: "aac", BitRate: audio},
		}}
		m.SizeBytes = int64(float64(f) * m.DurationSec / 8)
		return m
	}
	// sizeOnly is unknown(4 000 kbps) with no file bit rate, as when ffprobe
	// reports none: only its size and duration tell the rate.
	sizeOnly := unknown(4_000_000, 0)
	sizeOnly.BitRate = 0
	tests := []struct {
		name    string
		in      Media
		e       encodeSettings
		codec   string
		rate    int64
		w, h    int
		total   int64 // the media's bit rate; 0 is rate plus fakeMedia's 640 kbps of audio
		wantErr []string
	}{
		{name: "by height, 1080 tier", in: in, e: defaultEncodeSettings(reencodeH265()), codec: "hevc", rate: 2_200_000, w: 1920, h: 1080},
		{name: "by height, 1079 is the 720 tier", in: high(1079), e: defaultEncodeSettings(reencodeH265()), codec: "hevc", rate: 1_900_000, w: 1920, h: 1079},
		{name: "by height, 720 is the 720 tier", in: high(720), e: defaultEncodeSettings(reencodeH265()), codec: "hevc", rate: 1_900_000, w: 1920, h: 720},
		{name: "by height, 719 is below 720", in: high(719), e: defaultEncodeSettings(reencodeH265()), codec: "hevc", rate: 1_500_000, w: 1920, h: 719},
		{name: "by height, below 720 tier", in: high(480), e: defaultEncodeSettings(reencodeH265()), codec: "hevc", rate: 1_500_000, w: 1920, h: 480},
		{name: "fixed", in: in, e: encodeSettings{Mode: modeFixedBitrate, Bitrate: 3000}, codec: "hevc", rate: 3_000_000, w: 1920, h: 1080},
		{name: "quality 28", in: in, e: encodeSettings{Mode: modeQualityLevel, QualityLevel: 28}, codec: "hevc", rate: 4_000_000, w: 1920, h: 1080},
		{name: "scaled", in: in, e: withMax(defaultEncodeSettings(reencodeH265()), 720), codec: "hevc", rate: 2_200_000, w: 1280, h: 720},
		{name: "already small", in: in, e: encodeSettings{Mode: modeFixedBitrate, Bitrate: 9000}, codec: "hevc", rate: 8_000_000, w: 1920, h: 1080},
		{name: "conflict", in: in, e: encodeSettings{Mode: modeFixedBitrate, Bitrate: 9000, MaxHeight: 720},
			wantErr: []string{"above the max height of 720", "8000 kbps", "9000 kbps"}},
		{name: "cover art kept", in: cover, e: withMax(defaultEncodeSettings(reencodeH265()), 720), codec: "hevc", rate: 2_200_000, w: 1280, h: 720},
		{name: "unknown rates, estimated from the file", in: unknown(4_000_000, 0), e: defaultEncodeSettings(reencodeH265()),
			codec: "hevc", rate: 1_900_000, w: 1280, h: 720, total: 1_900_000},
		{name: "unknown video rate, estimate already small", in: unknown(2_000_000, 128_000), e: defaultEncodeSettings(reencodeH265()),
			codec: "hevc", rate: 1_872_000, w: 1280, h: 720, total: 2_000_000},
		{name: "unknown video rate, conflict names the estimate", in: unknown(2_000_000, 128_000), e: withMax(defaultEncodeSettings(reencodeH265()), 480),
			wantErr: []string{"its estimated bit rate of 1872 kbps", "target of 1900 kbps"}},
		{name: "unknown rates, no file rate or size", in: unknown(0, 0), e: withMax(defaultEncodeSettings(reencodeH265()), 480),
			codec: "hevc", rate: 1_900_000, w: 854, h: 480, total: 1_900_000},
		{name: "quality level, unknown rate", in: unknown(4_000_000, 0), e: encodeSettings{Mode: modeQualityLevel, QualityLevel: 28},
			codec: "hevc", rate: 2_000_000, w: 1280, h: 720, total: 2_000_000},
		{name: "quality level, file rate from its size", in: sizeOnly, e: encodeSettings{Mode: modeQualityLevel, QualityLevel: 28},
			codec: "hevc", rate: 2_000_000, w: 1280, h: 720, total: 2_000_000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, err := tc.in.reencoded(codecHEVC, tc.e)
			if tc.wantErr != nil {
				if err == nil {
					t.Fatalf("got %+v, want an error", m)
				}
				for _, w := range tc.wantErr {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("error %q does not contain %q", err, w)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			v := m.Tracks[0]
			if v.Codec != tc.codec || v.BitRate != tc.rate || v.Width != tc.w || v.Height != tc.h {
				t.Errorf("video = %+v, want %s %d %dx%d", v, tc.codec, tc.rate, tc.w, tc.h)
			}
			for i := 1; i < len(m.Tracks); i++ {
				if m.Tracks[i] != tc.in.Tracks[i] {
					t.Errorf("track %d changed: %+v", i, m.Tracks[i])
				}
			}
			total := tc.total
			if total == 0 {
				total = tc.rate + 640_000
			}
			if m.BitRate != total || m.SizeBytes != int64(float64(total)*m.DurationSec/8) {
				t.Errorf("bit rate %d, size %d, want %d, %d", m.BitRate, m.SizeBytes, total, int64(float64(total)*m.DurationSec/8))
			}
		})
	}
	if in.Tracks[0].Codec != "hevc" || in.Tracks[0].BitRate != 8_000_000 || in.Tracks[0].Height != 1080 {
		t.Errorf("the input media was changed: %+v", in)
	}
}

// TestReencodedProfile predicts the H.265 profile and pixel format of the fake
// movie's video track, an hevc Main 10 one in pixFmt, after a Re-encode H.265
// with each H.265 profile setting; a copied track keeps its own.
func TestReencodedProfile(t *testing.T) {
	source := func(pixFmt string) Media {
		m := withCodec(fakeMedia("movie.mkv"), "hevc")
		m.Tracks[0].Profile, m.Tracks[0].PixelFormat = "Main 10", pixFmt
		return m
	}
	withProfile := func(e encodeSettings, p string) encodeSettings { e.Profile = p; return e }
	tests := []struct {
		name            string
		pixFmt          string
		e               encodeSettings
		codec           string
		profile, format string
	}{
		{"main from 10-bit", "yuv420p10le", withProfile(defaultEncodeSettings(reencodeH265()), "main"), "hevc", "Main", "yuv420p"},
		{"main10 from 8-bit", "yuv420p", withProfile(defaultEncodeSettings(reencodeH265()), "main10"), "hevc", "Main 10", "yuv420p10le"},
		{"auto from 8-bit", "yuv420p", defaultEncodeSettings(reencodeH265()), "hevc", "Main", "yuv420p"},
		{"auto from 10-bit", "yuv420p10le", defaultEncodeSettings(reencodeH265()), "hevc", "Main 10", "yuv420p10le"},
		{"auto from 10-bit p010", "p010le", defaultEncodeSettings(reencodeH265()), "hevc", "Main 10", "p010le"},
		{"auto from 8-bit with 10 in its name", "yuv410p", defaultEncodeSettings(reencodeH265()), "hevc", "Main", "yuv410p"},
		{"copied keeps its own", "yuv420p10le", encodeSettings{Mode: modeFixedBitrate, Bitrate: 9000, Profile: "main"},
			"hevc", "Main 10", "yuv420p10le"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := mustReencode(t, source(tc.pixFmt), codecHEVC, tc.e).Tracks[0]
			if v.Codec != tc.codec || v.Profile != tc.profile || v.PixelFormat != tc.format {
				t.Errorf("video = %s %q %s, want %s %q %s", v.Codec, v.Profile, v.PixelFormat, tc.codec, tc.profile, tc.format)
			}
		})
	}
}

// TestReencodedH264 predicts the fake 1920×1080, 8 000 kbps movie through a
// Re-encode H.264 node: h264 at the node's bitrates, or a share of the source
// rate by quality level, in yuv420p with the profile of the H.264 profile
// setting, auto being High for any source, a 10-bit one too, and any encoder;
// an h264 source at or below the target is copied, keeping its own.
func TestReencodedH264(t *testing.T) {
	// with is the settings of a node by height, at its defaults, holding
	// setting k at v when k is not empty.
	with := func(k string, v any) map[string]any {
		s := map[string]any{"bitrateSmall": 2200, "bitrateMedium": 2800, "bitrateHigh": 3300}
		if k != "" {
			s[k] = v
		}
		return s
	}
	tests := []struct {
		name                         string
		settings                     map[string]any
		codec, profile, pixFmt       string // the source's
		height                       int    // the source's; 0 is 1080
		wantCodec, wantProfile, want string // want is the pixel format
		rate                         int64
	}{
		{"baseline", with("h264Profile", "baseline"), "h264", "High", "yuv420p", 0, "h264", "Constrained Baseline", "yuv420p", 3_300_000},
		{"main", with("h264Profile", "main"), "h264", "High", "yuv420p", 0, "h264", "Main", "yuv420p", 3_300_000},
		{"high", with("h264Profile", "high"), "h264", "Main", "yuv420p", 0, "h264", "High", "yuv420p", 3_300_000},
		{"auto from 8-bit", with("h264Profile", "auto"), "h264", "Main", "yuv420p", 0, "h264", "High", "yuv420p", 3_300_000},
		{"auto from 10-bit hevc", with("", nil), "hevc", "Main 10", "yuv420p10le", 0, "h264", "High", "yuv420p", 3_300_000},
		{"auto from 10-bit h264", with("", nil), "h264", "High 10", "yuv420p10le", 0, "h264", "High", "yuv420p", 3_300_000},
		{"auto, software encoder", with("encoder", "software"), "hevc", "Main 10", "p010le", 0, "h264", "High", "yuv420p", 3_300_000},
		{"auto, vaapi encoder", with("encoder", "vaapi"), "hevc", "Main 10", "p010le", 0, "h264", "High", "yuv420p", 3_300_000},
		{"auto, nvenc encoder", with("encoder", "nvenc"), "hevc", "Main 10", "p010le", 0, "h264", "High", "yuv420p", 3_300_000},
		{"by height, 720 tier", with("", nil), "h264", "High", "yuv420p", 720, "h264", "High", "yuv420p", 2_800_000},
		{"by height, below 720", with("", nil), "h264", "High", "yuv420p", 480, "h264", "High", "yuv420p", 2_200_000},
		{"fixed", map[string]any{"qualityMode": "fixed_bitrate", "bitrate": 3000}, "h264", "High", "yuv420p", 0,
			"h264", "High", "yuv420p", 3_000_000},
		{"quality 23", map[string]any{"qualityMode": "quality_level", "qualityLevel": 23}, "h264", "High", "yuv420p", 0,
			"h264", "High", "yuv420p", 4_714_285}, // 8 000 kbps × (1 − 23/56)
		{"copied keeps its own", map[string]any{"qualityMode": "fixed_bitrate", "bitrate": 9000, "h264Profile": "baseline"},
			"h264", "High 10", "yuv420p10le", 0, "h264", "High 10", "yuv420p10le", 8_000_000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := withCodec(fakeMedia("movie.mkv"), tc.codec)
			m.Tracks[0].Profile, m.Tracks[0].PixelFormat = tc.profile, tc.pixFmt
			if tc.height != 0 {
				m.Tracks[0].Height = tc.height
			}
			got, _, err := reencode(reencodeH264()).Process(context.Background(),
				flowgraph.NodeContext{Settings: tc.settings}, video{Name: "movie", Media: m})
			if err != nil {
				t.Fatal(err)
			}
			v := got.Media.Tracks[0]
			if v.Codec != tc.wantCodec || v.Profile != tc.wantProfile || v.PixelFormat != tc.want || v.BitRate != tc.rate {
				t.Errorf("video = %s %q %s %d, want %s %q %s %d", v.Codec, v.Profile, v.PixelFormat, v.BitRate,
					tc.wantCodec, tc.wantProfile, tc.want, tc.rate)
			}
		})
	}
}

// TestReencodedAV1 predicts the fake 1920×1080, 8 000 kbps movie through a
// Re-encode AV1 node: av1 Main at the node's bitrates, or a share of the
// source rate by quality level, 0–63, in the 4:2:0 pixel format of the bit
// depth setting, auto being 10-bit for a 10-bit source, 8-bit else, a 4:2:2
// one too, on any encoder; an HEVC source under the target is re-encoded, an
// AV1 one is copied, keeping its own.
func TestReencodedAV1(t *testing.T) {
	// with is the settings of a node by height, at its defaults, holding
	// setting k at v when k is not empty.
	with := func(k string, v any) map[string]any {
		s := map[string]any{"bitrateSmall": 1000, "bitrateMedium": 1300, "bitrateHigh": 1500}
		if k != "" {
			s[k] = v
		}
		return s
	}
	tests := []struct {
		name                         string
		settings                     map[string]any
		codec, profile, pixFmt       string // the source's
		height                       int    // the source's; 0 is 1080
		srcRate                      int64  // the source's; 0 is 8 000 kbps
		wantCodec, wantProfile, want string // want is the pixel format
		rate                         int64
	}{
		{"8-bit from 10-bit", with("bitDepth", "8bit"), "hevc", "Main 10", "yuv420p10le", 0, 0, "av1", "Main", "yuv420p", 1_500_000},
		{"10-bit from 8-bit", with("bitDepth", "10bit"), "h264", "High", "yuv420p", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"auto from 8-bit", with("bitDepth", "auto"), "h264", "High", "yuv420p", 0, 0, "av1", "Main", "yuv420p", 1_500_000},
		{"auto from 10-bit", with("", nil), "hevc", "Main 10", "yuv420p10le", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"auto from 10-bit p010", with("", nil), "hevc", "Main 10", "p010le", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"auto from 10-bit 4:2:2", with("", nil), "h264", "High 4:2:2", "yuv422p10le", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"auto from 8-bit 4:2:2", with("", nil), "h264", "High 4:2:2", "yuv422p", 0, 0, "av1", "Main", "yuv420p", 1_500_000},
		{"10-bit, software encoder", with("encoder", "software"), "hevc", "Main 10", "yuv420p10le", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"10-bit, vaapi encoder", with("encoder", "vaapi"), "hevc", "Main 10", "yuv420p10le", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"10-bit, nvenc encoder", with("encoder", "nvenc"), "hevc", "Main 10", "yuv420p10le", 0, 0, "av1", "Main", "yuv420p10le", 1_500_000},
		{"by height, 720 tier", with("", nil), "hevc", "Main", "yuv420p", 720, 0, "av1", "Main", "yuv420p", 1_300_000},
		{"by height, below 720", with("", nil), "hevc", "Main", "yuv420p", 480, 0, "av1", "Main", "yuv420p", 1_000_000},
		{"fixed", map[string]any{"qualityMode": "fixed_bitrate", "bitrate": 1400}, "hevc", "Main", "yuv420p", 0, 0,
			"av1", "Main", "yuv420p", 1_400_000},
		{"quality 35", map[string]any{"qualityMode": "quality_level", "qualityLevel": 35}, "hevc", "Main", "yuv420p", 0, 0,
			"av1", "Main", "yuv420p", 3_882_352}, // 8 000 kbps × (1 − 35/68)
		{"quality 63", map[string]any{"qualityMode": "quality_level", "qualityLevel": 63}, "hevc", "Main", "yuv420p", 0, 0,
			"av1", "Main", "yuv420p", 588_235}, // 8 000 kbps × (1 − 63/68)
		{"hevc under the target is re-encoded", with("", nil), "hevc", "Main", "yuv420p", 0, 1_200_000,
			"av1", "Main", "yuv420p", 1_500_000},
		{"av1 under the target is copied, keeping its own", with("bitDepth", "8bit"), "av1", "Main", "yuv420p10le", 0, 1_200_000,
			"av1", "Main", "yuv420p10le", 1_200_000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := withCodec(fakeMedia("movie.mkv"), tc.codec)
			m.Tracks[0].Profile, m.Tracks[0].PixelFormat = tc.profile, tc.pixFmt
			if tc.height != 0 {
				m.Tracks[0].Height = tc.height
			}
			if tc.srcRate != 0 {
				m.Tracks[0].BitRate = tc.srcRate
			}
			got, _, err := reencode(reencodeAV1()).Process(context.Background(),
				flowgraph.NodeContext{Settings: tc.settings}, video{Name: "movie", Media: m})
			if err != nil {
				t.Fatal(err)
			}
			v := got.Media.Tracks[0]
			if v.Codec != tc.wantCodec || v.Profile != tc.wantProfile || v.PixelFormat != tc.want || v.BitRate != tc.rate {
				t.Errorf("video = %s %q %s %d, want %s %q %s %d", v.Codec, v.Profile, v.PixelFormat, v.BitRate,
					tc.wantCodec, tc.wantProfile, tc.want, tc.rate)
			}
		})
	}
}

// TestReencodeCopiesOnlyItsCodec: in a bitrate mode, a track at or below the
// target is copied only when it already has the node's codec; any other is
// re-encoded at the target, and scaled to the max height rather than failing.
func TestReencodeCopiesOnlyItsCodec(t *testing.T) {
	fixed := encodeSettings{Mode: modeFixedBitrate, Bitrate: 9000}
	capped := encodeSettings{Mode: modeFixedBitrate, Bitrate: 9000, MaxHeight: 720}
	tests := []struct {
		name    string
		c       videoCodec
		e       encodeSettings
		source  string // the codec of the 8 000 kbps, 1080p source
		codec   string // the codec predicted, at 8 000 kbps when copied
		copied  bool
		h       int
		wantErr bool
	}{
		{name: "hevc through H.265 is copied", c: codecHEVC, e: fixed, source: "hevc", codec: "hevc", copied: true, h: 1080},
		{name: "h264 through H.265 is re-encoded", c: codecHEVC, e: fixed, source: "h264", codec: "hevc", h: 1080},
		{name: "av1 through H.265 is re-encoded", c: codecHEVC, e: fixed, source: "av1", codec: "hevc", h: 1080},
		{name: "h264 through H.264 is copied", c: codecH264, e: fixed, source: "h264", codec: "h264", copied: true, h: 1080},
		{name: "hevc through H.264 is re-encoded", c: codecH264, e: fixed, source: "hevc", codec: "h264", h: 1080},
		{name: "h264 through H.265 is scaled, no conflict", c: codecHEVC, e: capped, source: "h264", codec: "hevc", h: 720},
		{name: "hevc through H.264 is scaled, no conflict", c: codecH264, e: capped, source: "hevc", codec: "h264", h: 720},
		{name: "hevc through H.265 above the max height fails", c: codecHEVC, e: capped, source: "hevc", wantErr: true},
		{name: "h264 through H.264 above the max height fails", c: codecH264, e: capped, source: "h264", wantErr: true},
		{name: "av1 through AV1 is copied", c: codecAV1, e: fixed, source: "av1", codec: "av1", copied: true, h: 1080},
		{name: "hevc through AV1 is re-encoded", c: codecAV1, e: fixed, source: "hevc", codec: "av1", h: 1080},
		{name: "h264 through AV1 is re-encoded", c: codecAV1, e: fixed, source: "h264", codec: "av1", h: 1080},
		{name: "hevc through AV1 is scaled, no conflict", c: codecAV1, e: capped, source: "hevc", codec: "av1", h: 720},
		{name: "av1 through AV1 above the max height fails", c: codecAV1, e: capped, source: "av1", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := withCodec(fakeMedia("movie.mkv"), tc.source)
			m, err := in.reencoded(tc.c, tc.e)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "so it would be copied and cannot be scaled") {
					t.Fatalf("err = %v, want the copy and scale conflict", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			v := m.Tracks[0]
			if tc.copied {
				if v != in.Tracks[0] {
					t.Errorf("video = %+v, want it copied: %+v", v, in.Tracks[0])
				}
				return
			}
			if v.Codec != tc.codec || v.BitRate != 9_000_000 || v.Height != tc.h {
				t.Errorf("video = %+v, want %s at 9000 kbps, %d px high", v, tc.codec, tc.h)
			}
		})
	}
}

// TestReencodeOtherCodecUnderTheTarget runs a 2 000 kbps HEVC source, under
// the default by-height target, through Re-encode H.264 and an H.264 one
// through Re-encode H.265: each is re-encoded at the target; a source in the
// node's own codec is copied.
func TestReencodeOtherCodecUnderTheTarget(t *testing.T) {
	tests := []struct {
		r            reencoder
		source, want string
		rate         int64
	}{
		{reencodeH264(), "hevc", "h264", 3_300_000},
		{reencodeH265(), "h264", "hevc", 2_200_000},
		{reencodeH264(), "h264", "h264", 2_000_000},
		{reencodeH265(), "hevc", "hevc", 2_000_000},
	}
	for _, tc := range tests {
		t.Run(tc.r.label+" "+tc.source, func(t *testing.T) {
			m := withCodec(fakeMedia("movie.mkv"), tc.source)
			m.Tracks[0].BitRate = 2_000_000
			got, _, err := reencode(tc.r).Process(context.Background(),
				flowgraph.NodeContext{Settings: settingsWithDefaults(reencode(tc.r))}, video{Name: "movie", Media: m})
			if err != nil {
				t.Fatal(err)
			}
			if v := got.Media.Tracks[0]; v.Codec != tc.want || v.BitRate != tc.rate {
				t.Errorf("video = %s at %d, want %s at %d", v.Codec, v.BitRate, tc.want, tc.rate)
			}
		})
	}
}

// settingsWithDefaults is the settings of a node of nt holding its defaults.
func settingsWithDefaults(nt NodeType) map[string]any {
	settings := map[string]any{}
	for _, s := range nt.Settings {
		if s.Default != nil {
			settings[s.Name] = s.Default
		}
	}
	return settings
}

// TestQualityFactorFalls checks the mock curve keeps the whole bit rate at
// level 0 and falls with every level to the codec's highest, staying
// positive, for 0–51 through half at 28 and for a wider range such as 0–63.
func TestQualityFactorFalls(t *testing.T) {
	if f := qualityFactor(28, 51); f != 0.5 {
		t.Errorf("level 28 of 51: factor %v, want 0.5", f)
	}
	for _, maxLevel := range []int{51, 63} {
		if f := qualityFactor(0, maxLevel); f != 1 {
			t.Errorf("level 0 of %d: factor %v, want 1", maxLevel, f)
		}
		for level := 1; level <= maxLevel; level++ {
			if prev, f := qualityFactor(level-1, maxLevel), qualityFactor(level, maxLevel); f >= prev || f <= 0 {
				t.Errorf("max %d, level %d: factor %v, level %d: %v; want a positive factor below the previous",
					maxLevel, level-1, prev, level, f)
			}
		}
	}
}

// TestReencodeReadsDefaultsAndJSONNumbers reads the settings as JSON decodes
// them (float64) and as Go defaults hold them (int), each node's profile from
// its own profile setting.
func TestReencodeReadsDefaultsAndJSONNumbers(t *testing.T) {
	for _, n := range []any{float64(3000), 3000} {
		e := encodeSettingsOf(map[string]any{"qualityMode": "fixed_bitrate", "bitrate": n}, "h265Profile")
		if e.Mode != modeFixedBitrate || e.Bitrate != 3000 || e.MaxHeight != 0 {
			t.Errorf("%T: got %+v", n, e)
		}
	}
	tests := []struct {
		r    reencoder
		want encodeSettings
	}{
		{reencodeH265(), encodeSettings{Mode: modeBitrateByHeight, BitrateSmall: 1500, BitrateMedium: 1900, BitrateHigh: 2200,
			Bitrate: 2000, QualityLevel: 28, Profile: "auto"}},
		{reencodeH264(), encodeSettings{Mode: modeBitrateByHeight, BitrateSmall: 2200, BitrateMedium: 2800, BitrateHigh: 3300,
			Bitrate: 3000, QualityLevel: 23, Profile: "auto"}},
		{reencodeAV1(), encodeSettings{Mode: modeBitrateByHeight, BitrateSmall: 1000, BitrateMedium: 1300, BitrateHigh: 1500,
			Bitrate: 1400, QualityLevel: 35, Profile: "auto"}},
	}
	for _, tc := range tests {
		if got := defaultEncodeSettings(tc.r); got != tc.want {
			t.Errorf("%s defaults: got %+v, want %+v", tc.r.label, got, tc.want)
		}
	}
	if got := encodeSettingsOf(map[string]any{"qualityLevel": float64(18), "maxHeight": float64(1080)}, "h265Profile"); got.QualityLevel != 18 || got.MaxHeight != 1080 {
		t.Errorf("quality level and max height: got %+v", got)
	}
	if got := encodeSettingsOf(map[string]any{"h265Profile": "main", "h264Profile": "baseline"}, "h264Profile"); got.Profile != "baseline" {
		t.Errorf("profile: got %q, want the h264Profile setting's", got.Profile)
	}
}

// TestReencodeConflictIsAnItemError previews and runs an hevc movie taller
// than the max height whose bit rate is already below the target: the item
// fails at the Re-encode H.265 node, and nothing is planned or written.
func TestReencodeConflictIsAnItemError(t *testing.T) {
	prober := fakeProber{media: map[string]Media{"movie.mkv": withCodec(fakeMedia("movie.mkv"), "hevc")}}
	doc := simpleChain(videoDir(t, "movie.mkv"), []DocNode{
		node("re", "mock.reencode", map[string]any{"qualityMode": "fixed_bitrate", "bitrate": float64(9000), "maxHeight": float64(720)}, nil),
		containerNode("mkv"),
	}, nil)
	// Each mode returns the item errors and the number of outputs.
	modes := []struct {
		name string
		run  func() ([]ItemError, int, error)
	}{
		{"preview", func() ([]ItemError, int, error) {
			res, err := PreviewDocument(context.Background(), doc, nil, prober)
			return res.Errors, len(res.Outputs), err
		}},
		{"run", func() ([]ItemError, int, error) {
			res, err := RunDocument(context.Background(), doc, nil, prober)
			return res.Errors, len(res.Outputs), err
		}},
	}
	msg := "the video is 1080 px high, above the max height of 720, but its bit rate of 8000 kbps is already at or " +
		"below the target of 9000 kbps, so it would be copied and cannot be scaled; raise the max height or lower the target"
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			errs, outputs, err := m.run()
			if err != nil {
				t.Fatal(err)
			}
			if len(errs) != 1 || errs[0].NodeID != "re" || errs[0].Msg != msg || errs[0].Handled {
				t.Errorf("errors = %+v", errs)
			}
			if outputs != 0 {
				t.Errorf("%d outputs, want none", outputs)
			}
		})
	}
}

// TestOldReencodeNodeIsInvalid validates a Re-encode node saved before its
// encoding settings: the bitrates of the default mode are missing, and the
// stale quality is ignored. After the edit dialog's Apply, which stores the
// defaults of the active settings, keeps the tag and drops the quality, the
// node is valid and its tag names the output.
func TestOldReencodeNodeIsInvalid(t *testing.T) {
	dir := videoDir(t, "movie.mkv")
	doc := simpleChain(dir, []DocNode{
		node("re", "mock.reencode", map[string]any{"quality": "high", "tag": "hq"}, nil), containerNode("mkv"),
	}, nil)
	var got []string
	for _, p := range problems(doc) {
		got = append(got, p.Pointer)
	}
	want := []string{"/graph/nodes/1/settings/bitrateSmall", "/graph/nodes/1/settings/bitrateMedium", "/graph/nodes/1/settings/bitrateHigh"}
	if !slices.Equal(got, want) {
		t.Errorf("problems = %v, want %v", got, want)
	}

	applied := simpleChain(dir, []DocNode{
		node("re", "mock.reencode", map[string]any{
			"encoder": "vaapi", "qualityMode": "bitrate_by_height",
			"bitrateSmall": float64(1500), "bitrateMedium": float64(1900), "bitrateHigh": float64(2200),
			"h265Profile": "auto", "tag": "hq",
		}, nil),
		containerNode("mkv"),
	}, nil)
	if ps := problems(applied); len(ps) != 0 {
		t.Errorf("after Apply: problems = %v, want none", ps)
	}
	res, err := RunDocument(context.Background(), applied, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.hq.mkv"}; !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
		t.Errorf("after Apply: outputs = %v, errors = %v, want %v", res.Outputs, res.Errors, want)
	}
}

// TestReencodeNodeSavedWithCodecStaysValid validates and runs a Re-encode
// H.265 node saved while it had a Codec select: the stale codec is ignored.
func TestReencodeNodeSavedWithCodecStaysValid(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv"), []DocNode{
		node("re", "mock.reencode", map[string]any{
			"encoder": "vaapi", "codec": "h265", "qualityMode": "bitrate_by_height",
			"bitrateSmall": float64(1500), "bitrateMedium": float64(1900), "bitrateHigh": float64(2200),
			"h265Profile": "auto", "tag": "hq",
		}, nil),
		containerNode("mkv"),
	}, nil)
	if ps := problems(doc); len(ps) != 0 {
		t.Errorf("problems = %v, want none", ps)
	}
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.hq.mkv"}; !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
		t.Errorf("outputs = %v, errors = %v, want %v", res.Outputs, res.Errors, want)
	}
}

// TestReencodeNodeTypes checks what the three Re-encode nodes show: their
// labels, their settings in order (no Codec select), the encoder labels, the
// copy help naming the codec, the quality level range, help and default, and
// the profile setting (bit depth for AV1).
func TestReencodeNodeTypes(t *testing.T) {
	setting := func(nt NodeType, name string) flowgraph.Setting {
		i := slices.IndexFunc(nt.Settings, func(s flowgraph.Setting) bool { return s.Name == name })
		if i < 0 {
			t.Fatalf("%s has no %s setting", nt.ID, name)
		}
		return nt.Settings[i]
	}
	tests := []struct {
		r                                 reencoder
		id, label, software, vaapi, nvenc string
		copied                            string
		level, maxLevel                   int
		profile                           flowgraph.Setting
	}{
		{reencodeH265(), "mock.reencode", "Re-encode H.265", "Software (libx265)", "VAAPI", "NVENC",
			"An H.265 source already at or below this bitrate is copied, not re-encoded.", 28, 51,
			flowgraph.Setting{Name: "h265Profile", Label: "H.265 profile", Kind: flowgraph.KindSelect,
				Options:      []string{"auto", "main", "main10"},
				OptionLabels: map[string]string{"auto": "Auto", "main": "Main (8-bit)", "main10": "Main 10 (10-bit)"},
				Default:      "auto"}},
		{reencodeH264(), "mock.reencode_h264", "Re-encode H.264", "Software (libx264)", "VAAPI", "NVENC",
			"An H.264 source already at or below this bitrate is copied, not re-encoded.", 23, 51,
			flowgraph.Setting{Name: "h264Profile", Label: "H.264 profile", Kind: flowgraph.KindSelect,
				Options: []string{"auto", "baseline", "main", "high"},
				OptionLabels: map[string]string{"auto": "Auto", "baseline": "Baseline (8-bit)", "main": "Main (8-bit)",
					"high": "High (8-bit)"},
				Default: "auto"}},
		{reencodeAV1(), "mock.reencode_av1", "Re-encode AV1", "Software (SVT-AV1)",
			"VAAPI (Intel Arc, AMD RDNA3 and newer)", "NVENC (RTX 40 and newer)",
			"An AV1 source already at or below this bitrate is copied, not re-encoded.", 35, 63,
			flowgraph.Setting{Name: "bitDepth", Label: "Bit depth", Kind: flowgraph.KindSelect,
				Options:      []string{"auto", "8bit", "10bit"},
				OptionLabels: map[string]string{"auto": "Auto", "8bit": "8-bit", "10bit": "10-bit"},
				Default:      "auto"}},
	}
	for _, tc := range tests {
		nt := reencode(tc.r)
		t.Run(tc.label, func(t *testing.T) {
			if nt.ID != tc.id || nt.Label != tc.label || nt.Category != "Video" {
				t.Errorf("id %q, label %q, category %q", nt.ID, nt.Label, nt.Category)
			}
			var names []string
			for _, s := range nt.Settings {
				names = append(names, s.Name)
			}
			want := []string{"encoder", "qualityMode", "bitrateSmall", "bitrateMedium", "bitrateHigh", "bitrate",
				"qualityLevel", "maxHeight", tc.profile.Name, "tag"}
			if !slices.Equal(names, want) {
				t.Errorf("settings = %v, want %v", names, want)
			}
			encoder := setting(nt, "encoder")
			if !slices.Equal(encoder.Options, []string{"software", "vaapi", "nvenc"}) || encoder.Default != "vaapi" {
				t.Errorf("encoder options %v, default %v", encoder.Options, encoder.Default)
			}
			wantEncoders := map[string]string{"software": tc.software, "vaapi": tc.vaapi, "nvenc": tc.nvenc}
			if !reflect.DeepEqual(encoder.OptionLabels, wantEncoders) {
				t.Errorf("encoder labels = %v, want %v", encoder.OptionLabels, wantEncoders)
			}
			for _, name := range []string{"bitrateSmall", "bitrateMedium", "bitrateHigh", "bitrate"} {
				if got := setting(nt, name).Help; got != tc.copied {
					t.Errorf("%s help = %q, want %q", name, got, tc.copied)
				}
			}
			level := setting(nt, "qualityLevel")
			if *level.Min != 0 || *level.Max != float64(tc.maxLevel) || level.Default != tc.level ||
				level.Help != fmt.Sprintf("CRF/QP, 0–%d. Lower is better quality and bigger files.", tc.maxLevel) {
				t.Errorf("quality level: %v–%v, default %v, help %q", *level.Min, *level.Max, level.Default, level.Help)
			}
			if got := setting(nt, tc.profile.Name); !reflect.DeepEqual(got, tc.profile) {
				t.Errorf("profile = %+v, want %+v", got, tc.profile)
			}
		})
	}
}

// TestReencodeQualityLevelRange validates the quality level of a Re-encode
// H.264 node, 0 to 51, and of a Re-encode AV1 node, 0 to 63.
func TestReencodeQualityLevelRange(t *testing.T) {
	for _, tc := range []struct {
		typ   string
		level float64
		valid bool
	}{
		{"mock.reencode_h264", 0, true}, {"mock.reencode_h264", 51, true},
		{"mock.reencode_h264", -1, false}, {"mock.reencode_h264", 52, false},
		{"mock.reencode_av1", 0, true}, {"mock.reencode_av1", 63, true},
		{"mock.reencode_av1", -1, false}, {"mock.reencode_av1", 64, false},
	} {
		doc := simpleChain("/in", []DocNode{
			node("re", tc.typ, map[string]any{"qualityMode": "quality_level", "qualityLevel": tc.level}, nil),
			containerNode("mkv"),
		}, nil)
		var got []string
		for _, p := range problems(doc) {
			got = append(got, p.Pointer)
		}
		want := []string{"/graph/nodes/1/settings/qualityLevel"}
		if tc.valid {
			want = nil
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s level %v: problems = %v, want %v", tc.typ, tc.level, got, want)
		}
	}
}

func TestReencodeEmptyTagAddsNothing(t *testing.T) {
	doc := simpleChain(videoDir(t, "movie.mkv"), []DocNode{node("re", "mock.reencode", byHeight(""), nil), containerNode("mkv")}, nil)
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.mkv"}; !slices.Equal(res.Outputs, want) {
		t.Errorf("outputs = %v, want %v", res.Outputs, want)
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
	doc := simpleChain(dir, reencodeIntoContainer("low", "mp4"), nil)
	res, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	src := fakeMedia("movie.mkv")
	movie := filepath.Join(dir, "movie.mkv")
	if len(res.Inputs) != 1 || !reflect.DeepEqual(res.Inputs[0], PreviewFile{Path: movie, Media: src}) {
		t.Errorf("inputs = %+v", res.Inputs)
	}
	// The Container gets only the re-encoded video: nothing feeds it audio.
	reencoded := mustReencode(t, src, codecHEVC, encodeSettings{Mode: modeFixedBitrate, Bitrate: 3000})
	out := PreviewFile{Path: "/out/movie.low.mp4", Source: movie, Media: Media{
		Container: "mp4", DurationSec: src.DurationSec, BitRate: 3_000_000, SizeBytes: int64(3_000_000 * src.DurationSec / 8),
		Tracks: []Track{reencoded.Tracks[0]},
	}}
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
	if len(env.inputs.list()) != 2 || len(env.planned.list()) != 10 {
		t.Errorf("inputs %d, planned %d", len(env.inputs.list()), len(env.planned.list()))
	}
}

func TestPreviewKeepsDuplicateCheck(t *testing.T) {
	// movie.mkv and movie.mp4 both become /out/movie.mp4.
	doc := simpleChain(videoDir(t, "movie.mkv", "movie.mp4"), reencodeIntoContainer("", "mp4"), nil)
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

// failedThroughContainer is failedChain(folder, true) with load folder's
// failed output going through a Re-encode tagged tag and a Container in
// container c before the save node "aside". A good file takes the files
// output straight to the save node "save"; it never reaches the Container,
// which stays silent for it.
func failedThroughContainer(folder, tag, c string) Document {
	doc := failedChain(folder, true)
	doc.Nodes = append(doc.Nodes, node("re", "mock.reencode", byHeight(tag), nil), containerNode(c))
	doc.Edges[len(doc.Edges)-1] = edge("ef", "load", "failed", "re", "in")
	doc.Edges = append(doc.Edges, edge("er", "re", "out", "c", "video_1"), edge("ec", "c", "out", "aside", "in"))
	return doc
}

// TestPreviewFailedFileRemuxed sends a failed file, with no media, through a
// re-encode and a container: its planned output keeps the unknown media, with
// no container or track made up for it.
func TestPreviewFailedFileRemuxed(t *testing.T) {
	dir := videoDir(t, "broken.mkv")
	doc := failedThroughContainer(dir, "", "mp4")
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

// TestFailedFileThroughTransform runs a failed file, with no media, through a
// re-encode and a container before saving it: a handled failure only.
func TestFailedFileThroughTransform(t *testing.T) {
	doc := failedThroughContainer(videoDir(t, "broken.mkv"), "high", "mkv")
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

// TestMixedFolderThroughContainer runs and previews a folder of one good and
// one broken file: the good file takes the files output to /out, the broken
// one the failed output through a Re-encode and a Container to /failed. The
// Container never sees the good file, so it is no failure: one handled
// failure, nothing unhandled.
func TestMixedFolderThroughContainer(t *testing.T) {
	dir := videoDir(t, "broken.mkv", "movie.mkv")
	doc := failedThroughContainer(dir, "high", "mkv")
	assertHandledOnly := func(t *testing.T, errs []ItemError) {
		t.Helper()
		if len(errs) != 1 || !errs[0].Handled || errs[0].NodeID != "load" {
			t.Errorf("errors = %+v", errs)
		}
	}
	t.Run("run", func(t *testing.T) {
		res, err := RunDocument(context.Background(), doc, nil, brokenProber())
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"/failed/broken.high.mkv", "/out/movie.mkv"}; !slices.Equal(res.Outputs, want) {
			t.Errorf("outputs = %v, want %v", res.Outputs, want)
		}
		assertHandledOnly(t, res.Errors)
	})
	t.Run("preview", func(t *testing.T) {
		res, err := PreviewDocument(context.Background(), doc, nil, brokenProber())
		if err != nil {
			t.Fatal(err)
		}
		movie := filepath.Join(dir, "movie.mkv")
		want := []PreviewFile{
			{Path: "/failed/broken.high.mkv", Source: filepath.Join(dir, "broken.mkv")},
			{Path: "/out/movie.mkv", Source: movie, Media: fakeMedia("movie.mkv")},
		}
		if !reflect.DeepEqual(res.Outputs, want) {
			t.Errorf("outputs = %+v, want %+v", res.Outputs, want)
		}
		assertHandledOnly(t, res.Errors)
	})
}

// TestFilesAndFailedIntoOneContainer feeds a Container from both load folder
// outputs, each through a Re-encode: a good file reaches only video_1, which
// fails it at the Container; a broken file reaches only video_2 after its
// handled failure, which explains the missing video_1, so the Container skips
// it silently. Nothing is saved, in a run and in a preview.
func TestFilesAndFailedIntoOneContainer(t *testing.T) {
	doc := failedChain(videoDir(t, "broken.mkv", "movie.mkv"), false)
	doc.Nodes = slices.Insert(doc.Nodes, 1, node("good", "mock.reencode", byHeight(""), nil),
		node("bad", "mock.reencode", byHeight(""), nil), containerNode("mkv"))
	doc.Edges = []DocEdge{
		edge("e1", "load", "files", "good", "in"), edge("e2", "load", "failed", "bad", "in"),
		edge("e3", "good", "out", "c", "video_1"), edge("e4", "bad", "out", "c", "video_2"),
		edge("e5", "c", "out", "save", "in"),
	}
	for name, preview := range map[string]bool{"run": false, "preview": true} {
		t.Run(name, func(t *testing.T) {
			env := newExecEnv(preview, brokenProber())
			errs, err := runEnv(context.Background(), env, doc, nil)
			if err != nil {
				t.Fatal(err)
			}
			if written, planned := env.written.outputs(), env.planned.list(); len(written) != 0 || len(planned) != 0 {
				t.Errorf("written %v, planned %+v, want none", written, planned)
			}
			if len(errs) != 2 || !errs[0].Handled || errs[0].Item != 0 {
				t.Fatalf("errors = %+v", errs)
			}
			if e := errs[1]; e.Handled || e.Item != 1 || e.NodeID != "c" || e.Msg != `input "video_2" got no item` {
				t.Errorf("error = %+v", e)
			}
		})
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
