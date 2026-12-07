package pipelines

import (
	"context"
	"errors"
	"hash/fnv"
	"path"
	"path/filepath"
	"strings"
)

// fakeProber is a Prober for tests, keyed by the file's base name: a name in
// fail fails with its error; with block, every other probe waits for its
// context to end and returns its error; a name in media gets that media; any
// other name gets fakeMedia.
type fakeProber struct {
	fail  map[string]error
	media map[string]Media
	block bool
}

func (f fakeProber) Probe(ctx context.Context, file string) (Media, error) {
	base := filepath.Base(file)
	if err, ok := f.fail[base]; ok {
		return Media{}, err
	}
	if f.block {
		<-ctx.Done()
		return Media{}, ctx.Err()
	}
	if m, ok := f.media[base]; ok {
		return m, nil
	}
	return fakeMedia(base), nil
}

// errInvalidData is the error brokenProber fails its files with; it does not
// name the file, so load folder adds the path.
var errInvalidData = errors.New("ffprobe: Invalid data found when processing input")

// brokenProber fails broken.mkv and broken.mp4 with errInvalidData.
func brokenProber() fakeProber {
	return fakeProber{fail: map[string]error{"broken.mkv": errInvalidData, "broken.mp4": errInvalidData}}
}

// fakeMedia is made-up media for the file named file: the tracks depend on
// its extension, the duration (and so the size) on a hash of its name, so a
// file always gets the same media.
func fakeMedia(file string) Media {
	tracks := []Track{
		{Kind: TrackVideo, Codec: "h264", BitRate: 8_000_000, Width: 1920, Height: 1080, FrameRate: 23.976},
		{Kind: TrackAudio, Codec: "aac", Language: "eng", BitRate: 192_000, Channels: 2, SampleRate: 48_000},
		{Kind: TrackAudio, Codec: "ac3", Language: "spa", BitRate: 448_000, Channels: 6, SampleRate: 48_000},
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(file), "."))
	if ext == "mkv" {
		tracks = append(tracks, Track{Kind: TrackSubtitle, Codec: "subrip", Language: "eng"})
	}
	for i := range tracks {
		tracks[i].Index = i
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(file))
	m := Media{Container: ext, DurationSec: float64(600 + h.Sum32()%6600), Tracks: tracks}
	m.recompute()
	return m
}
