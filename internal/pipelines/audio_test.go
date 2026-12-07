package pipelines

import (
	"reflect"
	"testing"
)

func TestOutputChannels(t *testing.T) {
	for _, tc := range []struct {
		src     int
		setting string
		max     int
		want    int
	}{
		{6, "keep", 8, 6}, {8, "keep", 6, 6}, {6, "keep", 2, 2}, {6, "stereo", 8, 2}, {1, "stereo", 8, 1},
		{6, "mono", 8, 1}, {0, "keep", 8, 2}, {0, "mono", 8, 1},
	} {
		if got := outputChannels(tc.src, tc.setting, tc.max); got != tc.want {
			t.Errorf("outputChannels(%d, %q, %d) = %d, want %d", tc.src, tc.setting, tc.max, got, tc.want)
		}
	}
}

func TestEncodedTrack(t *testing.T) {
	src := Track{Index: 2, Kind: TrackAudio, Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Language: "eng",
		Title: "Main", BitRate: 3_000_000, Channels: 8, SampleRate: 48_000, ChannelLayout: "7.1", Default: true}
	with := func(f func(*Track)) Track {
		tr := src
		f(&tr)
		return tr
	}
	keep := audioSettings{Channels: "keep", Mono: 96, Stereo: 160, Surround: 384}
	for _, tc := range []struct {
		name string
		a    audioEncoder
		s    audioSettings
		in   Track
		want Track
	}{
		{"aac keeps 7.1", audioAAC(), keep, src, with(func(t *Track) {
			t.Codec, t.Profile, t.BitRate = "aac", "LC", 384_000
		})},
		{"ac3 caps 7.1", audioAC3(), audioSettings{Channels: "keep", Mono: 96, Stereo: 192, Surround: 448}, src,
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout = "ac3", "", 448_000, 6, "5.1(side)"
			})},
		{"mp3 caps to stereo", audioMP3(), audioSettings{Channels: "keep", Mono: 96, Stereo: 192}, src,
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout = "mp3", "", 192_000, 2, "stereo"
			})},
		{"opus resamples to 48 kHz", audioOpus(), audioSettings{Channels: "stereo", Mono: 64, Stereo: 128, Surround: 256},
			with(func(t *Track) { t.SampleRate = 44_100 }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout, t.SampleRate = "opus", "", 128_000, 2, "stereo", 48_000
			})},
		{"mp3 caps 96 kHz", audioMP3(), audioSettings{Channels: "mono", Mono: 96, Stereo: 192},
			with(func(t *Track) { t.SampleRate = 96_000 }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout, t.SampleRate = "mp3", "", 96_000, 1, "mono", 48_000
			})},
		{"aac keeps 96 kHz", audioAAC(), keep, with(func(t *Track) { t.SampleRate = 96_000 }),
			with(func(t *Track) { t.Codec, t.Profile, t.BitRate, t.SampleRate = "aac", "LC", 384_000, 96_000 })},
		{"flac 5.1", audioFLAC(), audioSettings{Channels: "keep"},
			with(func(t *Track) { t.Channels, t.ChannelLayout = 6, "5.1(side)" }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout = "flac", "", 2_764_800, 6, "5.1(side)"
			})},
		{"flac unknown rate", audioFLAC(), audioSettings{Channels: "stereo"},
			with(func(t *Track) { t.SampleRate = 0 }),
			with(func(t *Track) {
				t.Codec, t.Profile, t.BitRate, t.Channels, t.ChannelLayout, t.SampleRate = "flac", "", 921_600, 2, "stereo", 0
			})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.encodedTrack(tc.in, tc.s); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// TestAudioEncoded encodes fakeMedia's two audio tracks (aac stereo, ac3 5.1)
// to AAC stereo; the video and subtitle stay, the bit rate is recomputed and
// the input is unchanged.
func TestAudioEncoded(t *testing.T) {
	in := fakeMedia("movie.mkv")
	got := in.audioEncoded(audioAAC(), audioSettings{Channels: "stereo", Mono: 96, Stereo: 160, Surround: 384})
	if got.Tracks[0] != in.Tracks[0] || got.Tracks[3] != in.Tracks[3] {
		t.Errorf("video or subtitle changed: %+v", got.Tracks)
	}
	for _, i := range []int{1, 2} {
		if tr := got.Tracks[i]; tr.Codec != "aac" || tr.Channels != 2 || tr.BitRate != 160_000 || tr.Index != i {
			t.Errorf("track %d = %+v", i, tr)
		}
	}
	if got.BitRate != 8_000_000+2*160_000 {
		t.Errorf("bit rate = %d", got.BitRate)
	}
	if in.Tracks[2].Codec != "ac3" {
		t.Error("the input media was changed")
	}
}

// TestAudioSettingsOf reads JSON numbers and Go defaults alike.
func TestAudioSettingsOf(t *testing.T) {
	got := audioSettingsOf(map[string]any{"channels": "mono", "bitrateMono": float64(80), "bitrateStereo": 160})
	if want := (audioSettings{Channels: "mono", Mono: 80, Stereo: 160}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
