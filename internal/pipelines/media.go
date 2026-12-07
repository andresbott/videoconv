package pipelines

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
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
	_, ok := m.mainVideo()
	return ok
}

// recompute sets the bit rate and the size from the tracks and the duration.
func (m *Media) recompute() {
	m.BitRate = 0
	for _, t := range m.Tracks {
		m.BitRate += t.BitRate
	}
	m.SizeBytes = int64(float64(m.BitRate) * m.DurationSec / 8)
}

// The quality modes of the Re-encode node.
const (
	modeBitrateByHeight = "bitrate_by_height"
	modeFixedBitrate    = "fixed_bitrate"
	modeQualityLevel    = "quality_level"
)

// videoCodec is the codec a Re-encode node encodes to, as its prediction
// needs it: the codec name ffprobe gives its tracks, the highest quality
// level (CRF/QP) of its encoders, and Profile, which returns the profile and
// pixel format, as ffprobe names them, of a video in pixel format src
// re-encoded with the node's profile setting (bit depth for AV1; empty is
// auto).
type videoCodec struct {
	Name     string
	MaxLevel int
	Profile  func(setting, src string) (profile, pixFmt string)
}

// The codecs of the Re-encode nodes.
var (
	codecHEVC = videoCodec{Name: "hevc", MaxLevel: 51, Profile: hevcProfile}
	codecH264 = videoCodec{Name: "h264", MaxLevel: 51, Profile: h264Profile}
	codecAV1  = videoCodec{Name: "av1", MaxLevel: 63, Profile: av1Profile}
)

// encodeSettings are the settings of a Re-encode node that shape its output's
// video track. Bit rates are kbps, as the user typed them.
type encodeSettings struct {
	Mode                                     string
	BitrateSmall, BitrateMedium, BitrateHigh int64  // bitrate_by_height: below 720, 720–1079, 1080 and up
	Bitrate                                  int64  // fixed_bitrate
	QualityLevel                             int    // quality_level, 0 to the codec's MaxLevel
	MaxHeight                                int    // 0 is none
	Profile                                  string // the node's profile setting; empty is auto
}

// targetKbps is the bit rate a video of the given height is re-encoded to,
// and false in quality_level mode, which sets none.
func (e encodeSettings) targetKbps(height int) (int64, bool) {
	switch {
	case e.Mode == modeQualityLevel:
		return 0, false
	case e.Mode == modeFixedBitrate:
		return e.Bitrate, true
	case height >= 1080:
		return e.BitrateHigh, true
	case height >= 720:
		return e.BitrateMedium, true
	}
	return e.BitrateSmall, true
}

// qualityFactor is the share of its bit rate a video keeps at a quality level
// of a codec whose levels go from 0 to maxLevel: a made-up curve that falls
// with every level, from 1 at level 0 to 5/(maxLevel+5) at maxLevel, so no
// level predicts a negative bit rate. For 0–51 it is 0.5 at 28.
func qualityFactor(level, maxLevel int) float64 {
	return 1 - float64(level)/float64(maxLevel+5)
}

// hevcProfile is the profile and pixel format, as ffprobe names them for
// hevc, of a video in pixel format src re-encoded with the H.265 profile
// setting: main is 8-bit yuv420p, main10 is yuv420p10le, and auto keeps src,
// in Main 10 when src is 10-bit.
func hevcProfile(setting, src string) (profile, pixFmt string) {
	switch {
	case setting == "main":
		return "Main", "yuv420p"
	case setting == "main10":
		return "Main 10", "yuv420p10le"
	case isTenBit(src):
		return "Main 10", src
	}
	return "Main", src
}

// h264Profile is the profile and pixel format, as ffprobe names them for
// h264, of a video re-encoded with the H.264 profile setting: always 8-bit
// yuv420p, a 10-bit source too, as Constrained Baseline for baseline, Main
// for main, and High for high and auto.
func h264Profile(setting, _ string) (profile, pixFmt string) {
	switch setting {
	case "baseline":
		return "Constrained Baseline", "yuv420p"
	case "main":
		return "Main", "yuv420p"
	}
	return "High", "yuv420p"
}

// av1Profile is the profile and pixel format, as ffprobe names them for av1,
// of a video in pixel format src re-encoded with the AV1 bit depth setting:
// always Main, which is 4:2:0 only, in yuv420p for 8bit, yuv420p10le for
// 10bit, and for auto yuv420p10le when src is 10-bit, else yuv420p, so a 4:2:2
// source is not kept as it is.
func av1Profile(setting, src string) (profile, pixFmt string) {
	switch {
	case setting == "8bit":
		return "Main", "yuv420p"
	case setting == "10bit", isTenBit(src):
		return "Main", "yuv420p10le"
	}
	return "Main", "yuv420p"
}

// isTenBit tells whether ffmpeg's pixel format pixFmt is 10-bit: its 10-bit
// names end in 10le or 10be (yuv420p10le) or start with p010 (p010le). A plain
// "10" anywhere is not enough, as the 8-bit yuv410p shows.
func isTenBit(pixFmt string) bool {
	return strings.HasSuffix(pixFmt, "10le") || strings.HasSuffix(pixFmt, "10be") || strings.HasPrefix(pixFmt, "p010")
}

// reencodedTrack predicts the video track t after a re-encode to codec c with
// e. In a bitrate mode, a track already in codec c and at or below the target
// is copied unchanged, so it fails when it is also taller than the max
// height, as a copy cannot be scaled; a track in another codec is re-encoded
// at the target whatever its bit rate. A track of unknown bit rate (0) is
// never copied: it is re-encoded at the target. estimated tells that t's bit
// rate is an estimate, which the error then says.
func (e encodeSettings) reencodedTrack(c videoCodec, t Track, estimated bool) (Track, error) {
	taller := e.MaxHeight > 0 && t.Height > e.MaxHeight
	target, bitrateMode := e.targetKbps(t.Height)
	switch {
	case bitrateMode && t.Codec == c.Name && t.BitRate > 0 && t.BitRate <= target*1000:
		if taller {
			rate := "bit rate"
			if estimated {
				rate = "estimated bit rate"
			}
			return t, fmt.Errorf("the video is %d px high, above the max height of %d, but its %s of %d kbps is already "+
				"at or below the target of %d kbps, so it would be copied and cannot be scaled; raise the max height or "+
				"lower the target", t.Height, e.MaxHeight, rate, t.BitRate/1000, target)
		}
		return t, nil
	case bitrateMode:
		t.BitRate = target * 1000
	default:
		t.BitRate = int64(float64(t.BitRate) * qualityFactor(e.QualityLevel, c.MaxLevel))
	}
	t.Codec = c.Name
	t.Profile, t.PixelFormat = c.Profile(e.Profile, t.PixelFormat)
	if taller {
		t.Width = int(math.Round(float64(t.Width)*float64(e.MaxHeight)/float64(t.Height)/2)) * 2
		t.Height = e.MaxHeight
	}
	return t, nil
}

// reencoded predicts m after a Re-encode node to codec c with settings e:
// each video track that is not a still picture is re-encoded to c or copied
// (reencodedTrack), one of unknown bit rate first taking the estimate of
// unknownVideoRate; cover art and the other tracks are kept. m is not
// changed.
func (m Media) reencoded(c videoCodec, e encodeSettings) (Media, error) {
	estimate := m.unknownVideoRate()
	m.Tracks = slices.Clone(m.Tracks)
	for i, t := range m.Tracks {
		if t.Kind != TrackVideo || t.AttachedPic {
			continue
		}
		estimated := t.BitRate == 0
		if estimated {
			t.BitRate = estimate
		}
		r, err := e.reencodedTrack(c, t, estimated)
		if err != nil {
			return Media{}, err
		}
		m.Tracks[i] = r
	}
	m.recompute()
	return m, nil
}

// unknownVideoRate estimates the bit rate of each video track that is not a
// still picture and has none (ffmpeg's mkv writes no BPS tags): the file's bit
// rate less the known track rates, split evenly across those tracks, or 0 when
// nothing is left. A file of unknown bit rate takes its size over its
// duration. It is a prediction only; the probed media keep 0.
func (m Media) unknownVideoRate() int64 {
	file := m.fileRate()
	var known, unknown int64
	for _, t := range m.Tracks {
		switch {
		case t.BitRate > 0:
			known += t.BitRate
		case t.Kind == TrackVideo && !t.AttachedPic:
			unknown++
		}
	}
	if unknown == 0 || file <= known {
		return 0
	}
	return (file - known) / unknown
}

// fileRate is m's bit rate in bits per second, else its size over its
// duration, else 0.
func (m Media) fileRate() int64 {
	if m.BitRate == 0 && m.SizeBytes > 0 && m.DurationSec > 0 {
		return int64(float64(m.SizeBytes) * 8 / m.DurationSec)
	}
	return m.BitRate
}

// mainVideo returns m's first video track that is not a still picture, the
// one the If node measures, and false when m has none.
func (m Media) mainVideo() (Track, bool) {
	i := slices.IndexFunc(m.Tracks, func(t Track) bool { return t.Kind == TrackVideo && !t.AttachedPic })
	if i < 0 {
		return Track{}, false
	}
	return m.Tracks[i], true
}

// measure returns the If node's measure what of m: the height or width in px
// of the main video (mainVideo), its bit rate in kbps (else the estimate of
// unknownVideoRate), or the file's bit rate in kbps (else its size over its
// duration). Every measure needs a main video, so a file with no media (one
// that failed the probe) fails; so does a size or a bit rate that stays
// unknown, as the If node never guesses which way a file goes.
func (m Media) measure(what string) (float64, error) {
	v, ok := m.mainVideo()
	if !ok {
		return 0, errors.New("no video track to test")
	}
	var bps int64
	switch what {
	case measureHeight, measureWidth:
		px := v.Height
		if what == measureWidth {
			px = v.Width
		}
		if px <= 0 {
			return 0, errors.New("size unknown, cannot test it")
		}
		return float64(px), nil
	case measureVideoBitrate:
		bps = v.BitRate
		if bps == 0 {
			bps = m.unknownVideoRate()
		}
	case measureFileBitrate:
		bps = m.fileRate()
	default:
		return 0, fmt.Errorf("unknown measure %q", what)
	}
	if bps <= 0 {
		return 0, errors.New("bit rate unknown, cannot test it")
	}
	return float64(bps) / 1000, nil
}

// subtitleCodec is the text subtitle codec each container takes.
var subtitleCodec = map[string]string{"mp4": "mov_text", "mkv": "subrip"}

// onlyKind returns m with only its tracks of kind, its bit rate and size
// recomputed from them. m is not changed.
func (m Media) onlyKind(kind string) Media {
	m.Tracks = slices.DeleteFunc(slices.Clone(m.Tracks), func(t Track) bool { return t.Kind != kind })
	m.recompute()
	return m
}

// composed predicts a file in container c holding the tracks of parts, in
// order, renumbered from 0: its duration is the longest part's, its bit rate
// and size are recomputed from the tracks, and it is remuxed to c. When no
// part has tracks (all are failed files), the media is unknown and stays so;
// parts with no tracks beside ones with tracks only add nothing.
func composed(c string, parts []Media) Media {
	var m Media
	for _, p := range parts {
		m.DurationSec = max(m.DurationSec, p.DurationSec)
		for _, t := range p.Tracks {
			t.Index = len(m.Tracks)
			m.Tracks = append(m.Tracks, t)
		}
	}
	m.recompute()
	return m.remuxed(c)
}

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
