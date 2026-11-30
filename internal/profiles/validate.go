package profiles

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits of a profile; the store's column sizes mirror MaxNameLen.
const (
	MaxNameLen      = 64
	MaxBitrate      = 1_000_000_000
	MinQualityLevel = 0
	MaxQualityLevel = 51
	MinMaxHeight    = 144
	MaxMaxHeight    = 4320
)

var (
	codecs       = []string{CodecH265}
	encoders     = []string{EncoderSoftware, EncoderVAAPI, EncoderNVENC}
	containers   = []string{ContainerMKV, ContainerMP4}
	modes        = []string{ModeBitrateByHeight, ModeFixedBitrate, ModeQualityLevel}
	h265Profiles = []string{H265Auto, H265Main, H265Main10}
)

// fieldErrors collects broken rules.
type fieldErrors []FieldError

func (fe *fieldErrors) add(field, msg string) {
	*fe = append(*fe, FieldError{Field: field, Msg: msg})
}

// normalize trims the name, defaults the H.265 profile to auto, and checks
// every rule, returning a *ValidationError that lists all broken ones.
func normalize(in Input) (Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.H265Profile == "" {
		in.H265Profile = H265Auto
	}

	var errs fieldErrors
	checkName(&errs, in.Name)
	checkEnum(&errs, "videoCodec", in.VideoCodec, codecs)
	checkEnum(&errs, "encoder", in.Encoder, encoders)
	checkEnum(&errs, "container", in.Container, containers)
	checkEnum(&errs, "qualityMode", in.QualityMode, modes)
	checkEnum(&errs, "h265Profile", in.H265Profile, h265Profiles)
	checkQuality(&errs, in)
	if in.MaxHeight != nil && (*in.MaxHeight < MinMaxHeight || *in.MaxHeight > MaxMaxHeight) {
		errs.add("maxHeight", fmt.Sprintf("must be between %d and %d", MinMaxHeight, MaxMaxHeight))
	}
	if in.Container == ContainerMP4 && in.CopySubtitles {
		errs.add("copySubtitles", "MP4 cannot hold most subtitle formats; turn subtitle copy off")
	}

	if len(errs) > 0 {
		return in, &ValidationError{Errors: errs}
	}
	return in, nil
}

func checkName(errs *fieldErrors, name string) {
	switch {
	case name == "":
		errs.add("name", "is required")
	case utf8.RuneCountInString(name) > MaxNameLen:
		errs.add("name", fmt.Sprintf("must be at most %d characters", MaxNameLen))
	}
}

func checkEnum(errs *fieldErrors, field, v string, allowed []string) {
	if !slices.Contains(allowed, v) {
		errs.add(field, "must be one of "+strings.Join(allowed, ", "))
	}
}

// checkQuality requires the numbers of the chosen mode and rejects the
// numbers of every other mode. With an unknown mode it checks nothing: the
// qualityMode error already says what is wrong.
func checkQuality(errs *fieldErrors, in Input) {
	if !slices.Contains(modes, in.QualityMode) {
		return
	}
	tiers := map[string]*int64{"bitrateSmall": in.BitrateSmall, "bitrateMedium": in.BitrateMedium, "bitrateHigh": in.BitrateHigh}
	tierOrder := []string{"bitrateSmall", "bitrateMedium", "bitrateHigh"}
	for _, f := range tierOrder {
		checkBitrate(errs, f, tiers[f], in.QualityMode == ModeBitrateByHeight)
	}
	checkBitrate(errs, "bitrate", in.Bitrate, in.QualityMode == ModeFixedBitrate)
	checkLevel(errs, in.QualityLevel, in.QualityMode == ModeQualityLevel)
}

func checkBitrate(errs *fieldErrors, field string, v *int64, wanted bool) {
	switch {
	case !wanted && v != nil:
		errs.add(field, "is not used by this quality mode")
	case wanted && v == nil:
		errs.add(field, "is required by this quality mode")
	case wanted && (*v < 1 || *v > MaxBitrate):
		errs.add(field, fmt.Sprintf("must be between 1 and %d bits per second", MaxBitrate))
	}
}

func checkLevel(errs *fieldErrors, v *int, wanted bool) {
	switch {
	case !wanted && v != nil:
		errs.add("qualityLevel", "is not used by this quality mode")
	case wanted && v == nil:
		errs.add("qualityLevel", "is required by this quality mode")
	case wanted && (*v < MinQualityLevel || *v > MaxQualityLevel):
		errs.add("qualityLevel", fmt.Sprintf("must be between %d and %d", MinQualityLevel, MaxQualityLevel))
	}
}
