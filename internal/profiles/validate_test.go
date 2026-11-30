package profiles

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func i64(v int64) *int64 { return &v }
func ip(v int) *int      { return &v }

// baseInput is a valid bitrate_by_height profile every case starts from.
func baseInput() Input {
	return Input{
		Name:          "H.265 VAAPI",
		VideoCodec:    CodecH265,
		Encoder:       EncoderVAAPI,
		Container:     ContainerMKV,
		QualityMode:   ModeBitrateByHeight,
		BitrateSmall:  i64(1500000),
		BitrateMedium: i64(1900000),
		BitrateHigh:   i64(2200000),
		CopySubtitles: true,
	}
}

func fieldsOf(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("want *ValidationError, got %T: %v", err, err)
	}
	out := make([]string, 0, len(verr.Errors))
	for _, f := range verr.Errors {
		out = append(out, f.Field)
	}
	slices.Sort(out)
	return out
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(in *Input)
		fields []string
	}{
		{name: "valid base", edit: func(*Input) {}},
		{name: "empty name", edit: func(in *Input) { in.Name = "" }, fields: []string{"name"}},
		{name: "blank name", edit: func(in *Input) { in.Name = "   " }, fields: []string{"name"}},
		{name: "name 65 chars", edit: func(in *Input) { in.Name = strings.Repeat("a", 65) }, fields: []string{"name"}},
		{name: "name 64 chars", edit: func(in *Input) { in.Name = strings.Repeat("a", 64) }},
		{name: "bad codec", edit: func(in *Input) { in.VideoCodec = "h264" }, fields: []string{"videoCodec"}},
		{name: "bad encoder", edit: func(in *Input) { in.Encoder = "qsv" }, fields: []string{"encoder"}},
		{name: "bad container", edit: func(in *Input) { in.Container = "avi" }, fields: []string{"container"}},
		{name: "bad mode", edit: func(in *Input) { in.QualityMode = "x" }, fields: []string{"qualityMode"}},
		{name: "bad h265 profile", edit: func(in *Input) { in.H265Profile = "main12" }, fields: []string{"h265Profile"}},
		{name: "main10 ok", edit: func(in *Input) { in.H265Profile = H265Main10 }},
		{name: "tiers missing high", edit: func(in *Input) { in.BitrateHigh = nil }, fields: []string{"bitrateHigh"}},
		{name: "tier zero", edit: func(in *Input) { in.BitrateSmall = i64(0) }, fields: []string{"bitrateSmall"}},
		{name: "tier over max", edit: func(in *Input) { in.BitrateMedium = i64(1_000_000_001) }, fields: []string{"bitrateMedium"}},
		{name: "tier at max", edit: func(in *Input) { in.BitrateMedium = i64(1_000_000_000) }},
		{name: "tiers plus quality level", edit: func(in *Input) { in.QualityLevel = ip(22) }, fields: []string{"qualityLevel"}},
		{name: "tiers plus bitrate", edit: func(in *Input) { in.Bitrate = i64(2000000) }, fields: []string{"bitrate"}},
		{name: "fixed ok", edit: func(in *Input) {
			in.QualityMode = ModeFixedBitrate
			in.BitrateSmall, in.BitrateMedium, in.BitrateHigh = nil, nil, nil
			in.Bitrate = i64(2000000)
		}},
		{name: "fixed missing", edit: func(in *Input) {
			in.QualityMode = ModeFixedBitrate
			in.BitrateSmall, in.BitrateMedium, in.BitrateHigh = nil, nil, nil
		}, fields: []string{"bitrate"}},
		{name: "fixed with tier", edit: func(in *Input) {
			in.QualityMode = ModeFixedBitrate
			in.BitrateMedium, in.BitrateHigh = nil, nil
			in.Bitrate = i64(2000000)
		}, fields: []string{"bitrateSmall"}},
		{name: "quality 0", edit: qualityMode(0)},
		{name: "quality 51", edit: qualityMode(51)},
		{name: "quality 52", edit: qualityMode(52), fields: []string{"qualityLevel"}},
		{name: "quality -1", edit: qualityMode(-1), fields: []string{"qualityLevel"}},
		{name: "quality missing", edit: func(in *Input) {
			in.QualityMode = ModeQualityLevel
			in.BitrateSmall, in.BitrateMedium, in.BitrateHigh = nil, nil, nil
		}, fields: []string{"qualityLevel"}},
		{name: "max height 143", edit: func(in *Input) { in.MaxHeight = ip(143) }, fields: []string{"maxHeight"}},
		{name: "max height 4321", edit: func(in *Input) { in.MaxHeight = ip(4321) }, fields: []string{"maxHeight"}},
		{name: "max height 144", edit: func(in *Input) { in.MaxHeight = ip(144) }},
		{name: "max height 4320", edit: func(in *Input) { in.MaxHeight = ip(4320) }},
		{name: "mp4 with subtitles", edit: func(in *Input) { in.Container = ContainerMP4 }, fields: []string{"copySubtitles"}},
		{name: "mp4 without subtitles", edit: func(in *Input) {
			in.Container = ContainerMP4
			in.CopySubtitles = false
		}},
		{name: "two broken fields", edit: func(in *Input) {
			in.Name = ""
			in.Encoder = "qsv"
		}, fields: []string{"encoder", "name"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput()
			tc.edit(&in)
			_, err := normalize(in)
			if got := fieldsOf(t, err); !slices.Equal(got, tc.fields) {
				t.Errorf("fields: got %v, want %v (err %v)", got, tc.fields, err)
			}
		})
	}
}

func qualityMode(level int) func(in *Input) {
	return func(in *Input) {
		in.QualityMode = ModeQualityLevel
		in.BitrateSmall, in.BitrateMedium, in.BitrateHigh = nil, nil, nil
		in.QualityLevel = ip(level)
	}
}

func TestNormalizeDefaultsAndTrims(t *testing.T) {
	in := baseInput()
	in.Name = "  Foo  "
	out, err := normalize(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "Foo" {
		t.Errorf("name: got %q", out.Name)
	}
	if out.H265Profile != H265Auto {
		t.Errorf("h265Profile: got %q, want auto", out.H265Profile)
	}
	if !strings.Contains((&ValidationError{Errors: []FieldError{{Field: "name", Msg: "required"}}}).Error(), "name") {
		t.Error("ValidationError.Error should name the field")
	}
}
