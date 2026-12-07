package pipelines

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/AndresBott/videoconv/libs/flowgraph"
)

func TestOutputChannels(t *testing.T) {
	for _, tc := range []struct {
		src     int
		setting string
		max     int
		want    int
	}{
		{6, "keep", 8, 6}, {8, "keep", 6, 6}, {6, "keep", 2, 2}, {6, "stereo", 8, 2}, {1, "stereo", 8, 1},
		{6, "mono", 8, 1}, {0, "keep", 8, 2}, {0, "mono", 8, 1},
	} {
		if got := outputChannels(tc.src, tc.setting, tc.max); got != tc.want {
			t.Errorf("outputChannels(%d, %q, %d) = %d, want %d", tc.src, tc.setting, tc.max, got, tc.want)
		}
	}
}

func TestEncodedTrack(t *testing.T) {
	src := Track{Index: 2, Kind: TrackAudio, Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Language: "eng",
		Title: "Main", BitRate: 3_000_000, Channels: 8, SampleRate: 48_000, ChannelLayout: "7.1", Default: true}
	with := func(f func(*Track)) Track {
		tr := src
		f(&tr)
		return tr
	}
	keep := audioSettings{Channels: "keep", Mono: 96, Stereo: 160, Surround: 384}
	for _, tc := range []struct {
		name string
		a    audioEncoder
		s    audioSettings
		in   Track
		want Track
	}{
		{"aac keeps 7.1", audioAAC(), keep, src, with(func(t *Track) {
			t.Codec, t.Profile, t.BitRate = "aac", "LC", 384_000
		})},
		{"ac3 caps 7.1", audioAC3(), audioSettings{Channels: "keep", Mono: 96, Stereo: 192, Surround: 448}, src,
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout = "ac3", "", 448_000, 6, "5.1(side)"
			})},
		{"mp3 caps to stereo", audioMP3(), audioSettings{Channels: "keep", Mono: 96, Stereo: 192}, src,
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout = "mp3", "", 192_000, 2, "stereo"
			})},
		{"opus resamples to 48 kHz", audioOpus(), audioSettings{Channels: "stereo", Mono: 64, Stereo: 128, Surround: 256},
			with(func(t *Track) { t.SampleRate = 44_100 }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout, t.SampleRate = "opus", "", 128_000, 2, "stereo", 48_000
			})},
		{"mp3 caps 96 kHz", audioMP3(), audioSettings{Channels: "mono", Mono: 96, Stereo: 192},
			with(func(t *Track) { t.SampleRate = 96_000 }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout, t.SampleRate = "mp3", "", 96_000, 1, "mono", 48_000
			})},
		{"aac keeps 96 kHz", audioAAC(), keep, with(func(t *Track) { t.SampleRate = 96_000 }),
			with(func(t *Track) { t.Codec, t.Profile, t.BitRate, t.SampleRate = "aac", "LC", 384_000, 96_000 })},
		{"flac 5.1", audioFLAC(), audioSettings{Channels: "keep"},
			with(func(t *Track) { t.Channels, t.ChannelLayout = 6, "5.1(side)" }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout = "flac", "", 2_764_800, 6, "5.1(side)"
			})},
		{"flac unknown rate", audioFLAC(), audioSettings{Channels: "stereo"},
			with(func(t *Track) { t.SampleRate = 0 }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout, t.SampleRate = "flac", "", 921_600, 2, "stereo", 0
			})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.encodedTrack(tc.in, tc.s); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// TestAudioEncoded encodes fakeMedia's two audio tracks (aac stereo, ac3 5.1)
// to AAC stereo; the video and subtitle stay, the bit rate is recomputed and
// the input is unchanged.
func TestAudioEncoded(t *testing.T) {
	in := fakeMedia("movie.mkv")
	got := in.audioEncoded(audioAAC(), audioSettings{Channels: "stereo", Mono: 96, Stereo: 160, Surround: 384})
	if got.Tracks[0] != in.Tracks[0] || got.Tracks[3] != in.Tracks[3] {
		t.Errorf("video or subtitle changed: %+v", got.Tracks)
	}
	for _, i := range []int{1, 2} {
		if tr := got.Tracks[i]; tr.Codec != "aac" || tr.Channels != 2 || tr.BitRate != 160_000 || tr.Index != i {
			t.Errorf("track %d = %+v", i, tr)
		}
	}
	if got.BitRate != 8_000_000+2*160_000 {
		t.Errorf("bit rate = %d", got.BitRate)
	}
	if in.Tracks[2].Codec != "ac3" {
		t.Error("the input media was changed")
	}
}

// TestAudioSettingsOf reads JSON numbers and Go defaults alike.
func TestAudioSettingsOf(t *testing.T) {
	got := audioSettingsOf(map[string]any{"channels": "mono", "bitrateMono": float64(80), "bitrateStereo": 160})
	if want := (audioSettings{Channels: "mono", Mono: 80, Stereo: 160}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// audioChain loads the mkv files of folder; each goes through a Re-encode
// H.265 at a fixed 3 000 kbps into the video_1 input of a Container in c, and
// through the audio node audio into its audio_1 input; the Container's file
// is saved to /out. The audio node is node 2.
func audioChain(folder string, audio DocNode, c string) Document {
	return Document{
		Version: DocVersion,
		Nodes: []DocNode{
			node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv"}}, map[string]any{"folder": folder}),
			node("re", "mock.reencode", fixedBitrate(3000, ""), nil),
			audio,
			containerNode(c),
			node("save", "mock.save_folder", nil, map[string]any{"folder": "/out"}),
		},
		Edges: []DocEdge{
			edge("e0", "load", "files", "re", "in"),
			edge("e1", "load", "files", audio.ID, "in"),
			edge("e2", "re", "out", "c", "video_1"),
			edge("e3", audio.ID, "out", "c", "audio_1"),
			edge("e4", "c", "out", "save", "in"),
		},
	}
}

// aacNode is an Encode AAC node "a" with its default settings, as JSON
// numbers.
func aacNode() DocNode {
	return node("a", "mock.audio_aac", map[string]any{"channels": "keep", "bitrateMono": float64(96),
		"bitrateStereo": float64(160), "bitrateSurround": float64(384)}, nil)
}

func TestAudioNodeTypes(t *testing.T) {
	audioOut := []flowgraph.Port{{Name: "out", Label: "Audio", Type: "audio", Stream: true}}
	four := []string{"channels", "bitrateMono", "bitrateStereo", "bitrateSurround"}
	all := []string{"keep", "stereo", "mono"}
	for _, tc := range []struct {
		a        audioEncoder
		id       string
		label    string
		settings []string
		channels []string
		keep     string
		min, max float64
		defaults []int
	}{
		{audioAAC(), "mock.audio_aac", "Encode AAC", four, all, "Keep (up to 7.1)", 16, 1024, []int{96, 160, 384}},
		{audioOpus(), "mock.audio_opus", "Encode Opus", four, all, "Keep (up to 7.1)", 6, 1024, []int{64, 128, 256}},
		{audioAC3(), "mock.audio_ac3", "Encode AC3", four, all, "Keep (up to 5.1)", 32, 640, []int{96, 192, 448}},
		{audioMP3(), "mock.audio_mp3", "Encode MP3", []string{"channels", "bitrateMono", "bitrateStereo"},
			[]string{"keep", "mono"}, "Keep (up to stereo)", 32, 320, []int{96, 192}},
		{audioFLAC(), "mock.audio_flac", "Encode FLAC", []string{"channels"}, all, "Keep (up to 7.1)", 0, 0, nil},
	} {
		nt := encodeAudio(tc.a)
		t.Run(tc.label, func(t *testing.T) {
			if nt.ID != tc.id || nt.Label != tc.label || nt.Category != "Audio" || nt.Role != flowgraph.RoleTransform {
				t.Errorf("id %q, label %q, category %q, role %v", nt.ID, nt.Label, nt.Category, nt.Role)
			}
			if !reflect.DeepEqual(nt.Inputs, []flowgraph.Port{fileIn}) || !reflect.DeepEqual(nt.Outputs, audioOut) {
				t.Errorf("inputs %+v, outputs %+v", nt.Inputs, nt.Outputs)
			}
			var names []string
			for _, s := range nt.Settings {
				names = append(names, s.Name)
			}
			if !slices.Equal(names, tc.settings) {
				t.Fatalf("settings = %v, want %v", names, tc.settings)
			}
			ch := nt.Settings[0]
			wantLabels := map[string]string{"keep": tc.keep, "stereo": "Stereo", "mono": "Mono"}
			for k := range wantLabels {
				if !slices.Contains(tc.channels, k) {
					delete(wantLabels, k)
				}
			}
			if ch.Label != "Channels" || ch.Kind != flowgraph.KindSelect || !slices.Equal(ch.Options, tc.channels) ||
				ch.Default != "keep" || !reflect.DeepEqual(ch.OptionLabels, wantLabels) {
				t.Errorf("channels = %+v", ch)
			}
			labels := map[string]string{"bitrateMono": "Bitrate mono (kbps)", "bitrateStereo": "Bitrate stereo (kbps)",
				"bitrateSurround": "Bitrate surround (kbps)"}
			for i, s := range nt.Settings[1:] {
				if s.Label != labels[s.Name] || s.Kind != flowgraph.KindNumber || !s.Required || !s.Integer ||
					*s.Min != tc.min || *s.Max != tc.max || s.Default != tc.defaults[i] || s.ShowWhen != nil {
					t.Errorf("%s = %+v", s.Name, s)
				}
			}
			if i := slices.Index(names, "bitrateSurround"); i > 0 && nt.Settings[i].Help != "Used for more than 2 channels." {
				t.Errorf("surround help = %q", nt.Settings[i].Help)
			}
		})
	}
}

func TestCopyAudioNode(t *testing.T) {
	nt := copyAudio()
	audioOut := []flowgraph.Port{{Name: "out", Label: "Audio", Type: "audio", Stream: true}}
	if nt.ID != "mock.audio_copy" || nt.Label != "Copy audio" || nt.Category != "Audio" || len(nt.Settings) != 0 ||
		!reflect.DeepEqual(nt.Inputs, []flowgraph.Port{fileIn}) || !reflect.DeepEqual(nt.Outputs, audioOut) {
		t.Errorf("copy audio = %+v", nt)
	}
	in := fakeMedia("movie.mkv")
	got, out, err := nt.Process(context.Background(), flowgraph.NodeContext{}, video{Name: "movie", Media: in})
	if err != nil || out != "" || !reflect.DeepEqual(got.Media, in.onlyKind(TrackAudio)) {
		t.Errorf("media = %+v, out %q, err %v", got.Media, out, err)
	}
}

// TestEncodeAudioOutputsOnlyAudio: the stream holds fakeMedia's two audio
// tracks, encoded, and nothing else.
func TestEncodeAudioOutputsOnlyAudio(t *testing.T) {
	got, out, err := encodeAudio(audioOpus()).Process(context.Background(),
		flowgraph.NodeContext{Settings: map[string]any{"channels": "keep", "bitrateMono": 64, "bitrateStereo": 128, "bitrateSurround": 256}},
		video{Name: "movie", Media: fakeMedia("movie.mkv")})
	m := got.Media
	if err != nil || out != "" || len(m.Tracks) != 2 || m.Tracks[0].Codec != "opus" || m.Tracks[0].BitRate != 128_000 ||
		m.Tracks[1].Codec != "opus" || m.Tracks[1].BitRate != 256_000 || m.BitRate != 128_000+256_000 {
		t.Errorf("media = %+v, out %q, err %v", m, out, err)
	}
}

// TestAudioNodeWithoutAudio: a file with no audio track, and a failed file
// with no media, give an empty audio stream and no error; the Container still
// writes the file, holding only the video.
func TestAudioNodeWithoutAudio(t *testing.T) {
	silent := fakeMedia("movie.mkv").onlyKind(TrackVideo)
	nc := flowgraph.NodeContext{Settings: aacNode().Settings}
	for name, v := range map[string]video{
		"no audio track": {Name: "movie", Media: silent},
		"failed file":    {Name: "broken", Err: "boom"},
	} {
		for _, nt := range []NodeType{encodeAudio(audioAAC()), copyAudio()} {
			got, _, err := nt.Process(context.Background(), nc, v)
			if err != nil || len(got.Media.Tracks) != 0 || got.Err != v.Err {
				t.Errorf("%s through %s: %+v, %v", name, nt.ID, got, err)
			}
		}
	}
	prober := fakeProber{media: map[string]Media{"movie.mkv": silent}}
	pv, err := PreviewDocument(context.Background(), audioChain(videoDir(t, "movie.mkv"), aacNode(), "mp4"), nil, prober)
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Errors) != 0 || len(pv.Outputs) != 1 || len(pv.Outputs[0].Media.Tracks) != 1 ||
		pv.Outputs[0].Media.Tracks[0].Kind != TrackVideo {
		t.Errorf("preview = %+v", pv)
	}
}

// TestAudioBitrateRange validates the stereo bitrate at the edges of its
// range: AC3 640 / 641, MP3 320 / 321, Opus 6 / 5.
func TestAudioBitrateRange(t *testing.T) {
	for _, tc := range []struct {
		typ   string
		kbps  float64
		valid bool
	}{
		{"mock.audio_ac3", 640, true}, {"mock.audio_ac3", 641, false},
		{"mock.audio_mp3", 320, true}, {"mock.audio_mp3", 321, false},
		{"mock.audio_opus", 6, true}, {"mock.audio_opus", 5, false},
	} {
		settings := map[string]any{"channels": "keep", "bitrateMono": float64(96), "bitrateStereo": tc.kbps}
		if tc.typ != "mock.audio_mp3" {
			settings["bitrateSurround"] = float64(256)
		}
		var got []string
		for _, p := range problems(audioChain("/in", node("a", tc.typ, settings, nil), "mkv")) {
			got = append(got, p.Pointer)
		}
		want := []string{"/graph/nodes/2/settings/bitrateStereo"}
		if tc.valid {
			want = nil
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s at %v kbps: problems = %v, want %v", tc.typ, tc.kbps, got, want)
		}
	}
}

// TestPreviewWithAudio previews and runs Load folder → Re-encode H.265 and
// Encode AAC → an mp4 Container → Save to folder: the output holds the hevc
// video, then fakeMedia's two audio tracks in AAC (160 kbps stereo, 384 kbps
// 5.1), numbered 0 to 2.
func TestPreviewWithAudio(t *testing.T) {
	doc := audioChain(videoDir(t, "movie.mkv"), aacNode(), "mp4")
	pv, err := PreviewDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Errors) != 0 || len(pv.Outputs) != 1 {
		t.Fatalf("preview = %+v", pv)
	}
	tr := pv.Outputs[0].Media.Tracks
	if len(tr) != 3 || tr[0].Codec != "hevc" ||
		tr[1].Kind != TrackAudio || tr[1].Codec != "aac" || tr[1].Channels != 2 || tr[1].BitRate != 160_000 || tr[1].Index != 1 ||
		tr[2].Kind != TrackAudio || tr[2].Codec != "aac" || tr[2].Channels != 6 || tr[2].BitRate != 384_000 || tr[2].Index != 2 ||
		tr[2].Language != "spa" {
		t.Errorf("tracks = %+v", tr)
	}
	res, err := RunDocument(context.Background(), doc, nil, fakeProber{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.mp4"}; !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
		t.Errorf("outputs = %v, errors = %v, want %v", res.Outputs, res.Errors, want)
	}
}

func TestAudioFits(t *testing.T) {
	with := func(codec string) Media { return Media{Tracks: []Track{{Kind: TrackAudio, Codec: codec}}} }
	for _, c := range []string{"aac", "mp3", "ac3", "eac3", "opus", "flac", "alac"} {
		if err := with(c).audioFits("mp4"); err != nil {
			t.Errorf("%s in mp4: %v", c, err)
		}
	}
	for _, c := range []string{"truehd", "dts", "vorbis", "pcm_s16le"} {
		if err := with(c).audioFits("mkv"); err != nil {
			t.Errorf("%s in mkv: %v", c, err)
		}
	}
	want := "container: audio codec truehd cannot go into MP4; use MKV or re-encode the audio"
	if err := with("truehd").audioFits("mp4"); err == nil || err.Error() != want {
		t.Errorf("truehd in mp4: %v, want %q", err, want)
	}
	if err := (Media{}).audioFits("mp4"); err != nil {
		t.Errorf("unknown media: %v", err)
	}
}

// TestCopyTrueHDIntoMP4: Copy audio of a TrueHD track into an mp4 Container
// is an unhandled item error at the Container, in a run and a preview, with
// no output; into an mkv Container the file is written.
func TestCopyTrueHDIntoMP4(t *testing.T) {
	m := fakeMedia("movie.mkv")
	m.Tracks = slices.Clone(m.Tracks)
	m.Tracks[2].Codec = "truehd"
	prober := fakeProber{media: map[string]Media{"movie.mkv": m}}
	dir := videoDir(t, "movie.mkv")
	doc := audioChain(dir, node("a", "mock.audio_copy", nil, nil), "mp4")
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
	msg := "container: audio codec truehd cannot go into MP4; use MKV or re-encode the audio"
	for _, md := range modes {
		t.Run(md.name, func(t *testing.T) {
			errs, outputs, err := md.run()
			if err != nil {
				t.Fatal(err)
			}
			if len(errs) != 1 || errs[0].NodeID != "c" || errs[0].Msg != msg || errs[0].Handled {
				t.Errorf("errors = %+v", errs)
			}
			if outputs != 0 {
				t.Errorf("%d outputs, want none", outputs)
			}
		})
	}
	res, err := RunDocument(context.Background(), audioChain(dir, node("a", "mock.audio_copy", nil, nil), "mkv"), nil, prober)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/out/movie.mkv"}; !slices.Equal(res.Outputs, want) || len(res.Errors) != 0 {
		t.Errorf("mkv: outputs = %v, errors = %v, want %v", res.Outputs, res.Errors, want)
	}
}
