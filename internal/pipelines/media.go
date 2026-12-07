package pipelines

import (
	"hash/fnv"
	"path"
	"slices"
	"strings"
)

// Track kinds.
const (
	TrackVideo    = "video"
	TrackAudio    = "audio"
	TrackSubtitle = "subtitle"
)

// Media describes a video file: its container, its length and its tracks.
type Media struct {
	Container   string
	DurationSec float64
	SizeBytes   int64
	BitRate     int64 // bits per second, all tracks together
	Tracks      []Track
}

// Track is one stream of a video file. The fields that do not apply to its
// kind are zero.
type Track struct {
	Index           int
	Kind            string // TrackVideo, TrackAudio or TrackSubtitle
	Codec, Language string
	Title           string
	BitRate         int64 // bits per second
	Width, Height   int
	FrameRate       float64
	Channels        int
	SampleRate      int
}

// mockMedia is the made-up media of a mock input file: the tracks depend on
// its extension, the duration (and so the size) on a hash of its name, so a
// file always gets the same media.
func mockMedia(file string) Media {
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

// recompute sets the bit rate and the size from the tracks and the duration.
func (m *Media) recompute() {
	m.BitRate = 0
	for _, t := range m.Tracks {
		m.BitRate += t.BitRate
	}
	m.SizeBytes = int64(float64(m.BitRate) * m.DurationSec / 8)
}

// reencodeFactor is the bit rate a re-encode keeps, by quality.
var reencodeFactor = map[string]float64{"high": 0.6, "low": 0.35}

// reencoded predicts m after a re-encode to HEVC at quality. m is not changed.
func (m Media) reencoded(quality string) Media {
	f, ok := reencodeFactor[quality]
	if !ok {
		f = reencodeFactor["high"]
	}
	m.Tracks = slices.Clone(m.Tracks)
	for i, t := range m.Tracks {
		if t.Kind == TrackVideo {
			m.Tracks[i].Codec = "hevc"
			m.Tracks[i].BitRate = int64(float64(t.BitRate) * f)
		}
	}
	m.recompute()
	return m
}

// subtitleCodec is the text subtitle codec each container takes.
var subtitleCodec = map[string]string{"mp4": "mov_text", "mkv": "subrip"}

// remuxed predicts m in container c: text subtitles take the codec c takes.
// Unknown media, with no container and no tracks (a file that failed the
// probe), stays unknown. m is not changed.
func (m Media) remuxed(c string) Media {
	if m.Container == "" && len(m.Tracks) == 0 {
		return m
	}
	m.Container = c
	m.Tracks = slices.Clone(m.Tracks)
	codec, ok := subtitleCodec[c]
	for i, t := range m.Tracks {
		if ok && t.Kind == TrackSubtitle && (t.Codec == "subrip" || t.Codec == "mov_text") {
			m.Tracks[i].Codec = codec
		}
	}
	return m
}
