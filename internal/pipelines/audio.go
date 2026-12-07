package pipelines

import (
	"context"
	"fmt"
	"slices"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// The options of an audio encoder node's channels setting.
const (
	channelsKeep   = "keep"   // the source's channels, down to the format's max
	channelsStereo = "stereo" // at most 2 channels
	channelsMono   = "mono"   // 1 channel
)

// audioEncoder is what an audio encoder node varies by format: its id and
// label, the codec and profile an encoded track gets (as ffprobe names them;
// profile empty for none), the most channels the format holds, the label of
// the keep option naming that limit, the default bitrates in kbps for mono,
// stereo and surround (all zero for a lossless format, which has no bitrate
// settings; the surround one zero for a format of at most 2 channels, which
// has no surround setting), the range of the bitrate settings, and the sample
// rate an encoded track of source rate src gets.
type audioEncoder struct {
	id, label        string
	codec, profile   string
	maxChannels      int
	keepLabel        string
	bitrates         [3]int
	minKbps, maxKbps float64
	sampleRate       func(src int) int
}

// sameRate keeps the source's sample rate.
func sameRate(src int) int { return src }

// at48k is always 48 kHz, the only rate Opus encodes at.
func at48k(int) int { return 48_000 }

// atMost48k turns a rate above 48 kHz into 48 kHz, the highest AC3 and MP3
// take.
func atMost48k(src int) int { return min(src, 48_000) }

func audioAAC() audioEncoder {
	return audioEncoder{id: "mock.audio_aac", label: "Encode AAC", codec: "aac", profile: "LC", maxChannels: 8,
		keepLabel: "Keep (up to 7.1)", bitrates: [3]int{96, 160, 384}, minKbps: 16, maxKbps: 1024, sampleRate: sameRate}
}

func audioOpus() audioEncoder {
	return audioEncoder{id: "mock.audio_opus", label: "Encode Opus", codec: "opus", maxChannels: 8,
		keepLabel: "Keep (up to 7.1)", bitrates: [3]int{64, 128, 256}, minKbps: 6, maxKbps: 1024, sampleRate: at48k}
}

// audioAC3 is Dolby Digital: at most 5.1.
func audioAC3() audioEncoder {
	return audioEncoder{id: "mock.audio_ac3", label: "Encode AC3", codec: "ac3", maxChannels: 6,
		keepLabel: "Keep (up to 5.1)", bitrates: [3]int{96, 192, 448}, minKbps: 32, maxKbps: 640, sampleRate: atMost48k}
}

// audioMP3 is at most stereo, so it has no surround bitrate.
func audioMP3() audioEncoder {
	return audioEncoder{id: "mock.audio_mp3", label: "Encode MP3", codec: "mp3", maxChannels: 2,
		keepLabel: "Keep (up to stereo)", bitrates: [3]int{96, 192, 0}, minKbps: 32, maxKbps: 320, sampleRate: atMost48k}
}

// audioFLAC is lossless, so it has no bitrate settings.
func audioFLAC() audioEncoder {
	return audioEncoder{id: "mock.audio_flac", label: "Encode FLAC", codec: "flac", maxChannels: 8,
		keepLabel: "Keep (up to 7.1)", sampleRate: sameRate}
}

// lossless tells whether the format has no bitrate settings.
func (a audioEncoder) lossless() bool { return a.bitrates == [3]int{} }

// audioSettings are the settings of an audio encoder node: the channels
// option and the bitrates in kbps for mono, stereo and surround.
type audioSettings struct {
	Channels               string
	Mono, Stereo, Surround int64
}

// audioSettingsOf reads the audioSettings of an audio encoder node's
// settings. A missing number, as on FLAC, reads as 0.
func audioSettingsOf(settings map[string]any) audioSettings {
	whole := func(k string) int64 {
		f, _ := num(settings, k)
		return int64(f)
	}
	return audioSettings{
		Channels: str(settings, "channels"),
		Mono:     whole("bitrateMono"),
		Stereo:   whole("bitrateStereo"),
		Surround: whole("bitrateSurround"),
	}
}

// outputChannels is the channel count of a track of src channels encoded
// with the channels option setting to a format of at most maxChannels: mono
// is 1, stereo at most 2, keep src, all capped at maxChannels. An unknown
// count (0) counts as 2.
func outputChannels(src int, setting string, maxChannels int) int {
	if src <= 0 {
		src = 2
	}
	switch setting {
	case channelsMono:
		src = 1
	case channelsStereo:
		src = min(src, 2)
	}
	return min(src, maxChannels)
}

// downmixLayout is the layout, as ffprobe names it, of a track downmixed to n
// channels, and empty for a count no downmix gives.
func downmixLayout(n int) string {
	switch n {
	case 1:
		return "mono"
	case 2:
		return "stereo"
	case 6:
		return "5.1(side)"
	}
	return ""
}

// bitRate is the bit rate in bits per second of a track of n channels at
// sample rate rate encoded by a with s: the setting for n channels, or, for a
// lossless format, a made-up 60% of 16-bit PCM, an unknown rate counting as
// 48 kHz.
func (a audioEncoder) bitRate(s audioSettings, n, rate int) int64 {
	if a.lossless() {
		if rate <= 0 {
			rate = 48_000
		}
		return int64(0.6 * float64(n*rate*16))
	}
	switch n {
	case 1:
		return s.Mono * 1000
	case 2:
		return s.Stereo * 1000
	}
	return s.Surround * 1000
}

// encodedTrack predicts the audio track t encoded by a with s: a's codec and
// profile, the channels of outputChannels (a changed count takes the layout
// of downmixLayout, an unchanged one keeps its own), a's sample rate and the
// bit rate of bitRate. Its index, language, title and dispositions stay.
func (a audioEncoder) encodedTrack(t Track, s audioSettings) Track {
	n := outputChannels(t.Channels, s.Channels, a.maxChannels)
	if n != t.Channels {
		t.ChannelLayout = downmixLayout(n)
	}
	t.Channels = n
	t.SampleRate = a.sampleRate(t.SampleRate)
	t.Codec, t.Profile = a.codec, a.profile
	t.BitRate = a.bitRate(s, n, t.SampleRate)
	return t
}

// audioEncoded predicts m after an audio encoder node a with settings s:
// each audio track is encoded (encodedTrack), the other tracks are kept, and
// the bit rate and size are recomputed. m is not changed.
func (m Media) audioEncoded(a audioEncoder, s audioSettings) Media {
	m.Tracks = slices.Clone(m.Tracks)
	for i, t := range m.Tracks {
		if t.Kind == TrackAudio {
			m.Tracks[i] = a.encodedTrack(t, s)
		}
	}
	m.recompute()
	return m
}

// audioOut is the output of the audio nodes: an audio stream, for a
// Container's audio input.
var audioOut = fg.Port{Name: "out", Label: "Audio", Type: streamAudio, Stream: true}

// audioSettingsFor are the settings of a's node: the channels option (no
// stereo for a format of at most 2 channels, as keep already is), then, unless
// a is lossless, the bitrate for mono, stereo and, when a has one, surround.
func audioSettingsFor(a audioEncoder) []fg.Setting {
	options := []string{channelsKeep, channelsStereo, channelsMono}
	labels := map[string]string{channelsKeep: a.keepLabel, channelsStereo: "Stereo", channelsMono: "Mono"}
	if a.maxChannels <= 2 {
		options = []string{channelsKeep, channelsMono}
		delete(labels, channelsStereo)
	}
	settings := []fg.Setting{{Name: "channels", Label: "Channels", Kind: fg.KindSelect, Options: options,
		OptionLabels: labels, Default: channelsKeep}}
	if a.lossless() {
		return settings
	}
	bitrate := func(name, label string, def int) fg.Setting {
		lo, hi := a.minKbps, a.maxKbps
		return fg.Setting{Name: name, Label: label, Kind: fg.KindNumber, Default: def, Required: true,
			Min: &lo, Max: &hi, Integer: true}
	}
	settings = append(settings,
		bitrate("bitrateMono", "Bitrate mono (kbps)", a.bitrates[0]),
		bitrate("bitrateStereo", "Bitrate stereo (kbps)", a.bitrates[1]))
	if a.bitrates[2] > 0 {
		s := bitrate("bitrateSurround", "Bitrate surround (kbps)", a.bitrates[2])
		s.Help = "Used for more than 2 channels."
		settings = append(settings, s)
	}
	return settings
}

// encodeAudio encodes every audio track of its item to a's format
// (Media.audioEncoded). It takes a file and outputs an audio stream: its item
// keeps only the audio tracks, for a Container node to put into a file. A file
// with no audio track gives a stream with none. It has no tag, as the
// Container names its file after its video input.
func encodeAudio(a audioEncoder) NodeType {
	return NodeType{
		ID: a.id, Label: a.label, Category: "Audio", Role: fg.RoleTransform,
		Inputs: []fg.Port{fileIn}, Outputs: []fg.Port{audioOut},
		Settings: audioSettingsFor(a),
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, string, error) {
			v.Media = v.Media.audioEncoded(a, audioSettingsOf(nc.Settings)).onlyKind(TrackAudio)
			return v, "", nil
		},
	}
}

// copyAudio passes the audio tracks of its item on unchanged, as an audio
// stream.
func copyAudio() NodeType {
	return NodeType{
		ID: "mock.audio_copy", Label: "Copy audio", Category: "Audio", Role: fg.RoleTransform,
		Inputs: []fg.Port{fileIn}, Outputs: []fg.Port{audioOut},
		Process: func(_ context.Context, _ fg.NodeContext, v video) (video, string, error) {
			v.Media = v.Media.onlyKind(TrackAudio)
			return v, "", nil
		},
	}
}

// mp4Audio are the audio codecs, as ffprobe names them, an MP4 file can hold.
// The list is strict: a codec a recent ffmpeg might still put into MP4 (DTS,
// PCM) is left out rather than guessed.
var mp4Audio = map[string]bool{"aac": true, "mp3": true, "ac3": true, "eac3": true, "opus": true, "flac": true,
	"alac": true}

// audioFits fails when container c cannot hold one of m's audio tracks: MP4
// takes the codecs of mp4Audio only, MKV takes any.
func (m Media) audioFits(c string) error {
	if c != "mp4" {
		return nil
	}
	for _, t := range m.Tracks {
		if t.Kind == TrackAudio && !mp4Audio[t.Codec] {
			return fmt.Errorf("container: audio codec %s cannot go into MP4; use MKV or re-encode the audio", t.Codec)
		}
	}
	return nil
}
