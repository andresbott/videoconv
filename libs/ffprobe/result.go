package ffprobe

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Result is what ffprobe reports about a file: its format and its streams.
type Result struct {
	Format  Format
	Streams []Stream
}

// Format describes the container of a file. Numbers ffprobe does not report
// are zero.
type Format struct {
	Name        string // ffprobe's format_name, e.g. "matroska,webm"
	DurationSec float64
	SizeBytes   int64
	BitRate     int64 // bits per second
	Tags        map[string]string
}

// Stream is one stream of a file, in ffprobe's order. Fields that do not
// apply to its type, and numbers ffprobe does not report, are zero.
type Stream struct {
	Index         int    // ffprobe's stream index
	CodecName     string // e.g. "h264"
	CodecType     string // ffprobe's codec_type: "video", "audio", "subtitle", "attachment", "data"
	Profile       string
	PixelFormat   string // e.g. "yuv420p10le"
	ChannelLayout string // e.g. "5.1(side)"
	Width, Height int
	Channels      int
	SampleRate    int
	BitRate       int64 // bits per second
	AvgFrameRate  float64
	RFrameRate    float64
	Disposition   Disposition
	Tags          map[string]string
}

// Disposition holds the stream flags.
type Disposition struct {
	Default     bool
	Forced      bool
	AttachedPic bool // the stream is a still picture, such as cover art
}

// wireResult mirrors ffprobe's JSON. ffprobe prints several numbers as
// strings ("N/A" when unknown); they stay strings here and are parsed by
// Parse.
type wireResult struct {
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		Size       string            `json:"size"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
	Streams []wireStream `json:"streams"`
}

type wireStream struct {
	Index         int    `json:"index"`
	CodecName     string `json:"codec_name"`
	CodecType     string `json:"codec_type"`
	Profile       string `json:"profile"`
	PixFmt        string `json:"pix_fmt"`
	ChannelLayout string `json:"channel_layout"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Channels      int    `json:"channels"`
	SampleRate    string `json:"sample_rate"`
	BitRate       string `json:"bit_rate"`
	AvgFrameRate  string `json:"avg_frame_rate"`
	RFrameRate    string `json:"r_frame_rate"`
	Disposition   struct {
		Default     int `json:"default"`
		Forced      int `json:"forced"`
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
	Tags map[string]string `json:"tags"`
}

// Parse reads the JSON ffprobe prints with -print_format json -show_format
// -show_streams. A number ffprobe does not report, or reports as "N/A", is 0.
func Parse(data []byte) (Result, error) {
	var w wireResult
	if err := json.Unmarshal(data, &w); err != nil {
		return Result{}, fmt.Errorf("parse ffprobe output: %w", err)
	}
	r := Result{
		Format: Format{
			Name:        w.Format.FormatName,
			DurationSec: parseFloat(w.Format.Duration),
			SizeBytes:   parseInt(w.Format.Size),
			BitRate:     parseInt(w.Format.BitRate),
			Tags:        w.Format.Tags,
		},
		Streams: make([]Stream, 0, len(w.Streams)),
	}
	for _, s := range w.Streams {
		r.Streams = append(r.Streams, Stream{
			Index:         s.Index,
			CodecName:     s.CodecName,
			CodecType:     s.CodecType,
			Profile:       s.Profile,
			PixelFormat:   s.PixFmt,
			ChannelLayout: s.ChannelLayout,
			Width:         s.Width,
			Height:        s.Height,
			Channels:      s.Channels,
			SampleRate:    int(parseInt(s.SampleRate)),
			BitRate:       parseInt(s.BitRate),
			AvgFrameRate:  parseRate(s.AvgFrameRate),
			RFrameRate:    parseRate(s.RFrameRate),
			Disposition: Disposition{
				Default:     s.Disposition.Default != 0,
				Forced:      s.Disposition.Forced != 0,
				AttachedPic: s.Disposition.AttachedPic != 0,
			},
			Tags: s.Tags,
		})
	}
	return r, nil
}

// parseInt parses a decimal integer, 0 when s is not one.
func parseInt(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// parseFloat parses a decimal number, 0 when s is not one.
func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

// parseRate parses a frame rate, a fraction such as "30000/1001" or a plain
// number; 0 when it is neither or its denominator is 0.
func parseRate(s string) float64 {
	num, den, ok := strings.Cut(s, "/")
	if !ok {
		return parseFloat(s)
	}
	d := parseFloat(den)
	if d == 0 {
		return 0
	}
	return parseFloat(num) / d
}
