package ffprobe

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// testdata returns the path of a file in this package's testdata folder,
// resolved from this file rather than from go test's working directory.
func testdata(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	return filepath.Join(filepath.Dir(file), "testdata", name)
}

// parseFixture parses the recorded ffprobe output in testdata/name.
func parseFixture(t *testing.T, name string) Result {
	t.Helper()
	data, err := os.ReadFile(testdata(t, name))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return r
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestParseMP4(t *testing.T) {
	r := parseFixture(t, "mp4.json")
	f := r.Format
	if f.Name != "mov,mp4,m4a,3gp,3g2,mj2" || !near(f.DurationSec, 2.24) || f.SizeBytes != 93142 || f.BitRate != 332650 {
		t.Errorf("format: got %+v", f)
	}
	if f.Tags["major_brand"] != "isom" {
		t.Errorf("format tags: got %v", f.Tags)
	}
	if len(r.Streams) != 2 {
		t.Fatalf("streams: got %d, want 2", len(r.Streams))
	}
	v := r.Streams[0]
	if v.Index != 0 || v.CodecName != "h264" || v.CodecType != "video" || v.Profile != "Constrained Baseline" ||
		v.Width != 320 || v.Height != 180 || v.PixelFormat != "yuv420p" || v.BitRate != 190710 {
		t.Errorf("video stream: got %+v", v)
	}
	if !near(v.AvgFrameRate, 25) || !near(v.RFrameRate, 25) {
		t.Errorf("frame rates: got avg %v, r %v, want 25", v.AvgFrameRate, v.RFrameRate)
	}
	if !v.Disposition.Default || v.Tags["language"] != "und" {
		t.Errorf("video disposition or tags: got %+v, %v", v.Disposition, v.Tags)
	}
	a := r.Streams[1]
	if a.Index != 1 || a.CodecType != "audio" || a.SampleRate != 48000 || a.Channels != 2 ||
		a.ChannelLayout != "stereo" || a.AvgFrameRate != 0 {
		t.Errorf("audio stream: got %+v", a)
	}
}

func TestParseMKV(t *testing.T) {
	r := parseFixture(t, "mkv.json")
	if r.Format.Name != "matroska,webm" || !near(r.Format.DurationSec, 1.021) || r.Format.SizeBytes != 1504647 {
		t.Errorf("format: got %+v", r.Format)
	}
	if len(r.Streams) != 5 {
		t.Fatalf("streams: got %d, want 5 (the attachment included)", len(r.Streams))
	}
	v, eng, spa, sub, att := r.Streams[0], r.Streams[1], r.Streams[2], r.Streams[3], r.Streams[4]
	if v.BitRate != 0 || v.Tags["BPS"] != "10500000" || v.PixelFormat != "yuv420p10le" || v.Profile != "High 10" {
		t.Errorf("video stream: got %+v", v)
	}
	if !near(v.AvgFrameRate, 24000.0/1001) {
		t.Errorf("video frame rate: got %v, want %v", v.AvgFrameRate, 24000.0/1001)
	}
	if eng.Tags["language"] != "eng" || !eng.Disposition.Default || eng.Channels != 6 || eng.SampleRate != 48000 ||
		eng.ChannelLayout != "5.1(side)" || eng.BitRate != 448000 {
		t.Errorf("eng audio: got %+v", eng)
	}
	if spa.Tags["language"] != "spa" || spa.Tags["title"] != "Castellano" || spa.Disposition.Default ||
		spa.Tags["BPS-eng"] != "128000" {
		t.Errorf("spa audio: got %+v", spa)
	}
	if sub.CodecType != "subtitle" || !sub.Disposition.Forced || sub.Disposition.Default {
		t.Errorf("subtitle: got %+v", sub)
	}
	if att.Index != 4 || att.CodecType != "attachment" || att.CodecName != "" {
		t.Errorf("attachment: got %+v", att)
	}
}

func TestParseCoverArt(t *testing.T) {
	r := parseFixture(t, "coverart.json")
	if len(r.Streams) != 2 {
		t.Fatalf("streams: got %d, want 2", len(r.Streams))
	}
	if a := r.Streams[0]; a.CodecType != "audio" || a.Disposition.AttachedPic {
		t.Errorf("audio stream: got %+v", a)
	}
	if c := r.Streams[1]; c.CodecName != "mjpeg" || c.CodecType != "video" || !c.Disposition.AttachedPic {
		t.Errorf("cover art stream: got %+v", c)
	}
}

func TestParseMissingNumbers(t *testing.T) {
	r := parseFixture(t, "missing_numbers.json")
	if r.Format.DurationSec != 0 || r.Format.BitRate != 0 || r.Format.SizeBytes != 0 {
		t.Errorf("format: got %+v, want zero numbers", r.Format)
	}
	if len(r.Streams) != 1 {
		t.Fatalf("streams: got %d, want 1", len(r.Streams))
	}
	s := r.Streams[0]
	if s.BitRate != 0 || s.SampleRate != 0 || s.AvgFrameRate != 0 || s.RFrameRate != 0 {
		t.Errorf("stream: got %+v, want zero numbers", s)
	}
	if s.Width != 720 || s.Height != 576 {
		t.Errorf("stream size: got %dx%d, want 720x576", s.Width, s.Height)
	}
}

func TestParseInvalidJSON(t *testing.T) {
	if _, err := Parse([]byte("{")); err == nil {
		t.Error("Parse of a broken document: got nil error")
	}
}

func TestParseFrameRate(t *testing.T) {
	tcs := []struct {
		in   string
		want float64
	}{
		{"30000/1001", 30000.0 / 1001},
		{"25/1", 25},
		{"25", 25},
		{"0/0", 0},
		{"1/0", 0},
		{"x/1", 0},
		{"1/x", 0},
		{"", 0},
		{"N/A", 0},
	}
	for _, tc := range tcs {
		if got := parseRate(tc.in); !near(got, tc.want) {
			t.Errorf("parseRate(%q): got %v, want %v", tc.in, got, tc.want)
		}
	}
}
