package ffprobe

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// defaultBinary is the binary looked up on PATH when Cfg.Binary is empty.
const defaultBinary = "ffprobe"

// waitDelay bounds how long Probe waits for the output pipes after the
// process ends or is killed, so a child that keeps them open cannot hold a
// canceled probe.
const waitDelay = 500 * time.Millisecond

// Cfg configures a Prober.
type Cfg struct {
	// Binary is the ffprobe binary: a path, or a name looked up on PATH.
	// Empty means "ffprobe" on PATH.
	Binary string
}

// Prober runs ffprobe on files. It is safe for concurrent use.
type Prober struct {
	binary string
}

// New returns a Prober for the binary in cfg. It fails when the binary is not
// found or not executable.
func New(cfg Cfg) (*Prober, error) {
	bin := cfg.Binary
	if bin == "" {
		bin = defaultBinary
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return nil, err
	}
	return &Prober{binary: resolved}, nil
}

// Error is a failed probe of a file: ffprobe could not read it, or its output
// could not be parsed.
type Error struct {
	Path string // the path given to Probe
	Msg  string // why, from ffprobe's error output when it gave one
}

func (e *Error) Error() string { return e.Path + ": ffprobe: " + e.Msg }

// Probe runs ffprobe on the file at path and returns its format and streams.
// path is passed to ffprobe as its input, never as an option, so a name
// starting with "-" is read as a file. ffprobe also reads URLs, so a local
// file is best given as an absolute path.
//
// A failed probe is an *Error. When ctx is done, ffprobe is killed and the
// error wraps ctx.Err().
func (p *Prober) Probe(ctx context.Context, path string) (Result, error) {
	cmd := exec.CommandContext(ctx, p.binary, //nolint:gosec // G204: the binary comes from the caller's config, not from a request; the path is ffprobe's input, after -i
		"-v", "error", "-print_format", "json", "-show_format", "-show_streams", "-i", path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Result{}, fmt.Errorf("%s: ffprobe: %w", path, ctx.Err())
		}
		msg := lastLine(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		// ffprobe names its input before the message; Error names it already.
		return Result{}, &Error{Path: path, Msg: strings.TrimPrefix(msg, path+": ")}
	}
	r, err := Parse(stdout.Bytes())
	if err != nil {
		return Result{}, &Error{Path: path, Msg: err.Error()}
	}
	return r, nil
}

// lastLine returns the last non-blank line of s, trimmed.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
