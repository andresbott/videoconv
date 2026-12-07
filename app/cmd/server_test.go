package cmd

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AndresBott/videoconv/internal/pipelines"
)

// TestNewProberMissingBinary checks a missing ffprobe logs one warning naming
// it and yields a prober that fails every probe as unavailable.
func TestNewProberMissingBinary(t *testing.T) {
	var buf bytes.Buffer
	p := newProber(toolsCfg{Ffprobe: "/nope/ffprobe"}, slog.New(slog.NewTextHandler(&buf, nil)))
	if n := strings.Count(buf.String(), "level=WARN"); n != 1 || !strings.Contains(buf.String(), "/nope/ffprobe") {
		t.Errorf("log: got %d warning(s), want one naming /nope/ffprobe:\n%s", n, buf.String())
	}
	_, err := p.Probe(context.Background(), "/v/a.mkv")
	if !errors.Is(err, pipelines.ErrProberUnavailable) || !strings.Contains(err.Error(), "/nope/ffprobe") {
		t.Errorf("probe: got %v, want ErrProberUnavailable naming the binary", err)
	}
}

// TestNewProberFound checks a configured binary that exists is the one that
// probes, with nothing logged.
func TestNewProberFound(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	bin := filepath.Join(dir, "ffprobe")
	script := "#!/bin/sh\n: > '" + marker + "'\necho '{\"format\":{},\"streams\":[]}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // G306: the script must be executable to stand in for ffprobe
		t.Fatal(err)
	}
	var buf bytes.Buffer
	p := newProber(toolsCfg{Ffprobe: bin}, slog.New(slog.NewTextHandler(&buf, nil)))
	if buf.Len() != 0 {
		t.Errorf("log: got %q, want nothing", buf.String())
	}
	if _, err := p.Probe(context.Background(), filepath.Join(dir, "a.mkv")); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the configured binary did not run: %v", err)
	}
}
