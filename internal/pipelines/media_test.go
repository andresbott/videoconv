package pipelines

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/AndresBott/videoconv/libs/ffprobe"
)

// probeFixture parses a recorded ffprobe output of libs/ffprobe's testdata,
// resolved from this file rather than from go test's working directory.
func probeFixture(t *testing.T, name string) ffprobe.Result {
	t.Helper()
	data, err := os.ReadFile(probeFixturePath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	r, err := ffprobe.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func probeFixturePath(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "libs", "ffprobe", "testdata", name)
}

func TestMediaFromProbeMKV(t *testing.T) {
	m := mediaFromProbe("/v/Movie.MKV", probeFixture(t, "mkv.json"))
	if m.Container != "mkv" || m.DurationSec != 1.021 || m.SizeBytes != 1504647 || m.BitRate != 11789594 {
		t.Errorf("media: got container %q, duration %v, size %d, bit rate %d",
			m.Container, m.DurationSec, m.SizeBytes, m.BitRate)
	}
	want := []Track{
		{
			Index: 0, Kind: TrackVideo, Codec: "h264", Profile: "High 10", PixelFormat: "yuv420p10le",
			BitRate: 10_500_000, Width: 1920, Height: 1080, FrameRate: 24000.0 / 1001,
		},
		{
			Index: 1, Kind: TrackAudio, Codec: "ac3", Language: "eng", Default: true, BitRate: 448_000,
			Channels: 6, SampleRate: 48_000, ChannelLayout: "5.1(side)",
		},
		{
			Index: 2, Kind: TrackAudio, Codec: "aac", Profile: "LC", Language: "spa", Title: "Castellano",
			BitRate: 128_000, Channels: 2, SampleRate: 48_000, ChannelLayout: "stereo",
		},
		{Index: 3, Kind: TrackSubtitle, Codec: "subrip", Language: "eng", Forced: true},
	}
	if !reflect.DeepEqual(m.Tracks, want) {
		t.Errorf("tracks (the attachment skipped):\n got %+v\nwant %+v", m.Tracks, want)
	}
}

func TestMediaFromProbeMP4(t *testing.T) {
	m := mediaFromProbe("/v/video.mp4", probeFixture(t, "mp4.json"))
	if m.Container != "mp4" || len(m.Tracks) != 2 {
		t.Fatalf("media: got %+v", m)
	}
	v, a := m.Tracks[0], m.Tracks[1]
	if v.Kind != TrackVideo || v.Codec != "h264" || v.BitRate != 190710 || v.FrameRate != 25 || v.Language != "und" {
		t.Errorf("video track: got %+v", v)
	}
	if a.Kind != TrackAudio || a.Codec != "aac" || a.Index != 1 || a.SampleRate != 48_000 || a.FrameRate != 0 {
		t.Errorf("audio track: got %+v", a)
	}
}

func TestMediaFromProbeKeepsStreamIndexes(t *testing.T) {
	r := ffprobe.Result{Streams: []ffprobe.Stream{
		{Index: 0, CodecType: "video", CodecName: "h264"},
		{Index: 1, CodecType: "data", CodecName: "bin_data"},
		{Index: 2, CodecType: "attachment"},
		{Index: 3, CodecType: "audio", CodecName: "aac"},
	}}
	m := mediaFromProbe("/v/a.mp4", r)
	var got []int
	for _, tr := range m.Tracks {
		got = append(got, tr.Index)
	}
	if !reflect.DeepEqual(got, []int{0, 3}) {
		t.Errorf("track indexes: got %v, want [0 3]", got)
	}
}

func TestMediaFromProbeFrameRateFallback(t *testing.T) {
	r := ffprobe.Result{Streams: []ffprobe.Stream{{CodecType: "video", AvgFrameRate: 0, RFrameRate: 25}}}
	if got := mediaFromProbe("/v/a.mkv", r).Tracks[0].FrameRate; got != 25 {
		t.Errorf("frame rate: got %v, want 25", got)
	}
}

func TestMediaFromProbeBitRateTags(t *testing.T) {
	tcs := []struct {
		name string
		s    ffprobe.Stream
		want int64
	}{
		{"stream bit rate first", ffprobe.Stream{BitRate: 5, Tags: map[string]string{"BPS": "7"}}, 5},
		{"BPS before BPS-lang", ffprobe.Stream{Tags: map[string]string{"BPS-eng": "8", "BPS": "7"}}, 7},
		{"first BPS-lang by name", ffprobe.Stream{Tags: map[string]string{"BPS-spa": "9", "BPS-eng": "8"}}, 8},
		{"unparsable BPS", ffprobe.Stream{Tags: map[string]string{"BPS": "x"}}, 0},
		{"no tags", ffprobe.Stream{}, 0},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			tc.s.CodecType = "audio"
			r := ffprobe.Result{Streams: []ffprobe.Stream{tc.s}}
			if got := mediaFromProbe("/v/a.mkv", r).Tracks[0].BitRate; got != tc.want {
				t.Errorf("bit rate: got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestHasVideo(t *testing.T) {
	if !mediaFromProbe("/v/a.mkv", probeFixture(t, "mkv.json")).hasVideo() {
		t.Error("mkv: got no video, want video")
	}
	cover := mediaFromProbe("/v/song.mp4", probeFixture(t, "coverart.json"))
	if len(cover.Tracks) != 2 || cover.Tracks[1].Kind != TrackVideo || !cover.Tracks[1].AttachedPic {
		t.Errorf("cover art: got tracks %+v, want the picture kept as a flagged video track", cover.Tracks)
	}
	if cover.hasVideo() {
		t.Error("cover art only: got video, want none")
	}
	if (Media{Tracks: []Track{{Kind: TrackAudio}}}).hasVideo() {
		t.Error("audio only: got video, want none")
	}
}

func TestUnavailableProber(t *testing.T) {
	_, err := UnavailableProber(errors.New("boom")).Probe(context.Background(), "/v/a.mkv")
	if !errors.Is(err, ErrProberUnavailable) || err.Error() != "ffprobe not available: boom" {
		t.Errorf("got %v, want ffprobe not available: boom", err)
	}
}

// fakeFFprobe returns a libs/ffprobe Prober running a shell script that
// stands in for the ffprobe binary.
func fakeFFprobe(t *testing.T, body string) *ffprobe.Prober {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // G306: the script must be executable to stand in for ffprobe
		t.Fatal(err)
	}
	p, err := ffprobe.New(ffprobe.Cfg{Binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFFProber(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Clip.MKV")
	if err := os.WriteFile(file, make([]byte, 1234), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("media from the probe", func(t *testing.T) {
		t.Setenv("FAKE_OUT", probeFixturePath(t, "mkv.json"))
		m, err := FFProber(fakeFFprobe(t, `cat "$FAKE_OUT"`)).Probe(context.Background(), file)
		if err != nil {
			t.Fatal(err)
		}
		if m.Container != "mkv" || m.SizeBytes != 1504647 || len(m.Tracks) != 4 {
			t.Errorf("media: got %+v", m)
		}
	})

	t.Run("size from the file system when ffprobe has none", func(t *testing.T) {
		t.Setenv("FAKE_OUT", probeFixturePath(t, "missing_numbers.json"))
		m, err := FFProber(fakeFFprobe(t, `cat "$FAKE_OUT"`)).Probe(context.Background(), file)
		if err != nil {
			t.Fatal(err)
		}
		if m.SizeBytes != 1234 {
			t.Errorf("size: got %d, want 1234", m.SizeBytes)
		}
	})

	t.Run("probe error passed on", func(t *testing.T) {
		p := FFProber(fakeFFprobe(t, "echo 'Invalid data found when processing input' >&2; exit 1"))
		_, err := p.Probe(context.Background(), file)
		var perr *ffprobe.Error
		if !errors.As(err, &perr) || err.Error() != file+": ffprobe: Invalid data found when processing input" {
			t.Errorf("got %v, want the *ffprobe.Error", err)
		}
	})
}
