package pipelines

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/AndresBott/videoconv/libs/ffprobe"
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
	Index           int    // the stream's index in the file, as ffprobe numbers it
	Kind            string // TrackVideo, TrackAudio or TrackSubtitle
	Codec, Language string
	Title           string
	Profile         string
	BitRate         int64 // bits per second, 0 when unknown
	Width, Height   int
	FrameRate       float64
	PixelFormat     string // e.g. "yuv420p10le"
	Channels        int
	SampleRate      int
	ChannelLayout   string // e.g. "5.1(side)"
	Default, Forced bool
	AttachedPic     bool // a still picture such as cover art, not a video to play
}

// Prober reads the media of the file at path.
type Prober interface {
	Probe(ctx context.Context, path string) (Media, error)
}

// ErrProberUnavailable is the error of a Prober that cannot probe at all, as
// when the ffprobe binary is missing.
var ErrProberUnavailable = errors.New("ffprobe not available")

// FFProber is a Prober running ffprobe through p.
func FFProber(p *ffprobe.Prober) Prober { return ffProber{p: p} }

type ffProber struct{ p *ffprobe.Prober }

// Probe returns the media of file. When ffprobe reports no size, the size is
// the file's on the file system.
func (f ffProber) Probe(ctx context.Context, file string) (Media, error) {
	r, err := f.p.Probe(ctx, file)
	if err != nil {
		return Media{}, err
	}
	m := mediaFromProbe(file, r)
	if m.SizeBytes == 0 {
		if fi, err := os.Stat(file); err == nil {
			m.SizeBytes = fi.Size()
		}
	}
	return m, nil
}

// UnavailableProber is a Prober whose every probe fails with
// ErrProberUnavailable and reason, reading "ffprobe not available: <reason>".
func UnavailableProber(reason error) Prober { return unavailableProber{reason: reason} }

type unavailableProber struct{ reason error }

func (u unavailableProber) Probe(context.Context, string) (Media, error) {
	return Media{}, fmt.Errorf("%w: %w", ErrProberUnavailable, u.reason)
}

// trackKinds maps ffprobe's codec types to track kinds. Other streams
// (attachments such as fonts, data) are not tracks.
var trackKinds = map[string]string{"video": TrackVideo, "audio": TrackAudio, "subtitle": TrackSubtitle}

// mediaFromProbe is the media of the file at file as ffprobe reported it in
// r: the container is the file's extension, the tracks are its video, audio
// and subtitle streams with their ffprobe index.
func mediaFromProbe(file string, r ffprobe.Result) Media {
	m := Media{
		Container:   strings.ToLower(strings.TrimPrefix(filepath.Ext(file), ".")),
		DurationSec: r.Format.DurationSec,
		SizeBytes:   r.Format.SizeBytes,
		BitRate:     r.Format.BitRate,
	}
	for _, s := range r.Streams {
		kind, ok := trackKinds[s.CodecType]
		if !ok {
			continue
		}
		frameRate := s.AvgFrameRate
		if frameRate == 0 {
			frameRate = s.RFrameRate
		}
		m.Tracks = append(m.Tracks, Track{
			Index:         s.Index,
			Kind:          kind,
			Codec:         s.CodecName,
			Language:      s.Tags["language"],
			Title:         s.Tags["title"],
			Profile:       s.Profile,
			BitRate:       streamBitRate(s),
			Width:         s.Width,
			Height:        s.Height,
			FrameRate:     frameRate,
			PixelFormat:   s.PixelFormat,
			Channels:      s.Channels,
			SampleRate:    s.SampleRate,
			ChannelLayout: s.ChannelLayout,
			Default:       s.Disposition.Default,
			Forced:        s.Disposition.Forced,
			AttachedPic:   s.Disposition.AttachedPic,
		})
	}
	return m
}

// streamBitRate is the stream's bit rate, else the BPS tag MKV muxers write
// (the tag "BPS", else the first "BPS-<lang>" by name), else 0.
func streamBitRate(s ffprobe.Stream) int64 {
	if s.BitRate > 0 {
		return s.BitRate
	}
	tag, ok := s.Tags["BPS"]
	if !ok {
		keys := make([]string, 0, len(s.Tags))
		for k := range s.Tags {
			if strings.HasPrefix(k, "BPS-") {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			return 0
		}
		tag = s.Tags[slices.Min(keys)]
	}
	n, err := strconv.ParseInt(tag, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// hasVideo reports whether m has a video track that is not a still picture.
func (m Media) hasVideo() bool {
	return slices.ContainsFunc(m.Tracks, func(t Track) bool { return t.Kind == TrackVideo && !t.AttachedPic })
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
