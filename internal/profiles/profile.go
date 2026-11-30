// Package profiles owns the conversion profiles: named presets (codec,
// encoder, container, quality) the transcode job will turn into an ffmpeg
// command. The ffmpeg recipe is code; a profile only holds the settings that
// feed it.
package profiles

import (
	"errors"
	"strings"
	"time"
)

// Video codecs.
const CodecH265 = "h265"

// Encoders.
const (
	EncoderSoftware = "software" // libx265
	EncoderVAAPI    = "vaapi"
	EncoderNVENC    = "nvenc"
)

// Containers.
const (
	ContainerMKV = "mkv"
	ContainerMP4 = "mp4"
)

// Quality modes: how a profile sets the output quality.
const (
	// ModeBitrateByHeight picks one of three bitrates by the source height:
	// below 720, 720 to 1079, 1080 and up.
	ModeBitrateByHeight = "bitrate_by_height"
	// ModeFixedBitrate uses one bitrate for every source.
	ModeFixedBitrate = "fixed_bitrate"
	// ModeQualityLevel uses one constant-quality level (CRF/QP).
	ModeQualityLevel = "quality_level"
)

// H.265 profiles: auto lets ffmpeg choose, main forces 8-bit, main10 10-bit.
const (
	H265Auto   = "auto"
	H265Main   = "main"
	H265Main10 = "main10"
)

// ErrNotFound is returned for a profile that does not exist.
var ErrNotFound = errors.New("profile not found")

// Input is what a caller sets on a profile. Only the numbers of the chosen
// QualityMode are set; the others are nil.
type Input struct {
	Name        string
	VideoCodec  string
	Encoder     string
	Container   string
	QualityMode string
	// H265Profile is optional; empty means auto.
	H265Profile string

	// Bits per second, ModeBitrateByHeight only.
	BitrateSmall  *int64
	BitrateMedium *int64
	BitrateHigh   *int64
	// Bits per second, ModeFixedBitrate only.
	Bitrate *int64
	// CRF/QP, ModeQualityLevel only.
	QualityLevel *int

	// MaxHeight downscales taller sources; nil keeps the source size.
	MaxHeight     *int
	CopySubtitles bool
}

// Profile is a stored profile.
type Profile struct {
	ID string
	Input
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FieldError is one broken rule; Field is the wire name of the input field.
type FieldError struct {
	Field string
	Msg   string
}

// ValidationError lists every rule an input breaks.
type ValidationError struct {
	Errors []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Errors))
	for _, f := range e.Errors {
		parts = append(parts, f.Field+": "+f.Msg)
	}
	return "invalid profile: " + strings.Join(parts, "; ")
}
