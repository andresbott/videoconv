package ffprobe

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeBinary writes a shell script standing in for ffprobe into a temporary
// folder and returns its path.
func fakeBinary(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // G306: the script must be executable to stand in for ffprobe
		t.Fatal(err)
	}
	return p
}

// newFake builds a Prober running a fake binary with body.
func newFake(t *testing.T, body string) *Prober {
	t.Helper()
	p, err := New(Cfg{Binary: fakeBinary(t, "ffprobe", body)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewMissingBinary(t *testing.T) {
	_, err := New(Cfg{Binary: "/nope/ffprobe"})
	if err == nil || !strings.Contains(err.Error(), "/nope/ffprobe") {
		t.Errorf("got %v, want an error naming /nope/ffprobe", err)
	}
}

func TestNewEmptyUsesPath(t *testing.T) {
	bin := fakeBinary(t, "ffprobe", "exit 0")
	t.Setenv("PATH", filepath.Dir(bin))
	p, err := New(Cfg{})
	if err != nil {
		t.Fatal(err)
	}
	if p.binary != bin {
		t.Errorf("binary: got %q, want %q", p.binary, bin)
	}
}

func TestNewEmptyNotOnPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := New(Cfg{})
	if err == nil || !strings.Contains(err.Error(), "ffprobe") {
		t.Errorf("got %v, want an error naming ffprobe", err)
	}
}

func TestProbeArgs(t *testing.T) {
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_ARGS", args)
	t.Setenv("FAKE_OUT", testdata(t, "mp4.json"))
	p := newFake(t, `for a in "$@"; do printf '%s\n' "$a"; done > "$FAKE_ARGS"; cat "$FAKE_OUT"`)

	path := "/v/-odd name &$·ŋ.mkv"
	r, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(args) //nolint:gosec // G304: a file of the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	want := []string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams", "-i", path}
	if !slices.Equal(got, want) {
		t.Errorf("args: got %q, want %q", got, want)
	}
	if len(r.Streams) != 2 || r.Format.SizeBytes != 93142 {
		t.Errorf("result: got %+v", r)
	}
}

func TestProbeFailureMessage(t *testing.T) {
	tcs := []struct {
		name string
		body string
		want string
	}{
		{
			name: "stderr message",
			body: "echo 'Invalid data found when processing input' >&2; exit 1",
			want: "/v/x.mkv: ffprobe: Invalid data found when processing input",
		},
		{
			name: "last stderr line, path prefix dropped",
			body: "echo 'EBML header parsing failed' >&2; echo '/v/x.mkv: Invalid data found when processing input' >&2; echo >&2; exit 1",
			want: "/v/x.mkv: ffprobe: Invalid data found when processing input",
		},
		{
			name: "empty stderr",
			body: "exit 1",
			want: "/v/x.mkv: ffprobe: exit status 1",
		},
		{
			name: "output not JSON",
			body: "echo '{'",
			want: "/v/x.mkv: ffprobe: parse ffprobe output: unexpected end of JSON input",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newFake(t, tc.body).Probe(context.Background(), "/v/x.mkv")
			var perr *Error
			if !errors.As(err, &perr) {
				t.Fatalf("got %v, want an *Error", err)
			}
			if perr.Path != "/v/x.mkv" || err.Error() != tc.want {
				t.Errorf("got %q (path %q), want %q", err.Error(), perr.Path, tc.want)
			}
		})
	}
}

func TestProbeCanceled(t *testing.T) {
	// No exec: the shell's child keeps the output pipe open after the shell
	// is killed, so Probe must not wait for it.
	p := newFake(t, "sleep 10")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	start := time.Now()
	_, err := p.Probe(ctx, "/v/x.mkv")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Probe returned after %v, want under 2s", d)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
	if err != nil && !strings.HasPrefix(err.Error(), "/v/x.mkv: ffprobe: ") {
		t.Errorf("message: got %q, want it to start with the path", err.Error())
	}
}

func TestProbeRealFiles(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is not installed")
	}
	p, err := New(Cfg{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"video.mp4", "sample with erroneus name &$·ŋ640x360.webm"} {
		t.Run(name, func(t *testing.T) {
			r, err := p.Probe(context.Background(), testdata(t, name))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(r.Streams, func(s Stream) bool { return s.CodecType == "video" }) {
				t.Errorf("streams: got %+v, want a video stream", r.Streams)
			}
			if r.Format.DurationSec <= 0 {
				t.Errorf("duration: got %v, want positive", r.Format.DurationSec)
			}
		})
	}

	t.Run("not media", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "-not media.mkv")
		if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := p.Probe(context.Background(), path)
		want := path + ": ffprobe: Invalid data found when processing input"
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %q", err, want)
		}
	})
}
