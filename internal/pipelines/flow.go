package pipelines

import (
	"context"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// The measures the If node tests (Media.measure).
const (
	measureVideoBitrate = "video_bitrate"
	measureFileBitrate  = "file_bitrate"
	measureHeight       = "height"
	measureWidth        = "width"
)

// The operators the If node compares with (compare).
const (
	opGreater = "gt"
	opAtLeast = "ge"
	opLess    = "lt"
	opAtMost  = "le"
)

// compare reports whether a op b holds; an unknown op never does.
func compare(op string, a, b float64) bool {
	switch op {
	case opGreater:
		return a > b
	case opAtLeast:
		return a >= b
	case opLess:
		return a < b
	case opAtMost:
		return a <= b
	}
	return false
}

// ifNode routes each file by one test of its media: the measure, compared by
// the operator with the value, sends the item unchanged on Then when it holds
// and on Else when it does not. A file it cannot test (no video track that is
// not cover art, or a bit rate unknown even after the estimate) fails at the If,
// with a message starting with its path; it never goes to Else. Users combine
// tests by chaining If nodes. A preview routes by the predicted media, the
// same code as a run.
func ifNode() NodeType {
	zero := 0.0
	return NodeType{
		ID: "mock.if", Label: "If", Category: "Flow", Role: fg.RoleTransform,
		Inputs: []fg.Port{fileIn},
		Outputs: []fg.Port{
			{Name: "then", Label: "Then", Type: streamFile, Stream: true},
			{Name: "else", Label: "Else", Type: streamFile, Stream: true},
		},
		Settings: []fg.Setting{
			{Name: "measure", Label: "Measure", Kind: fg.KindSelect, Required: true, Default: measureHeight,
				Options: []string{measureVideoBitrate, measureFileBitrate, measureHeight, measureWidth},
				OptionLabels: map[string]string{measureVideoBitrate: "Video bitrate (kbps)", measureFileBitrate: "File bitrate (kbps)",
					measureHeight: "Height (px)", measureWidth: "Width (px)"},
				Help: "Height, width and video bitrate are read from the first video track that is not cover art; " +
					"an unknown video bitrate is estimated from the file's. File bitrate is the whole file's."},
			{Name: "operator", Label: "Operator", Kind: fg.KindSelect, Required: true, Default: opGreater,
				Options: []string{opGreater, opAtLeast, opLess, opAtMost},
				OptionLabels: map[string]string{opGreater: "greater than (>)", opAtLeast: "at least (≥)", opLess: "less than (<)",
					opAtMost: "at most (≤)"}},
			{Name: "value", Label: "Value", Kind: fg.KindNumber, Required: true, Min: &zero, Default: 1080,
				Help: "In the measure's unit. A file that passes the test goes to Then, any other to Else."},
		},
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, string, error) {
			got, err := v.Media.measure(str(nc.Settings, "measure"))
			if err != nil {
				return v, "", withPath(v.Source, err)
			}
			want, _ := num(nc.Settings, "value")
			if compare(str(nc.Settings, "operator"), got, want) {
				return v, "then", nil
			}
			return v, "else", nil
		},
	}
}

// mergeNode joins the branches of an If again: its one stream input is a
// group of numbered instances, one wire each, drawn like a Container's
// inputs, but a fan-in (fg.Port.FanIn), not a join, so a branch that gets no
// item fails nothing; it passes every item on unchanged. Its Type setting (video,
// audio or subtitle) is the type of both its ports (fg.Port.TypeFrom). A file
// that reaches it on two wires gives two items, which fails the file at the
// Container after it.
func mergeNode() NodeType {
	return NodeType{
		ID: "mock.merge", Label: "Merge", Category: "Flow", Role: fg.RoleTransform,
		Inputs: []fg.Port{{Name: "in", Label: "In", Type: streamVideo, Stream: true, Repeat: true, FanIn: true,
			TypeFrom: "type"}},
		Outputs: []fg.Port{{Name: "out", Label: "Out", Type: streamVideo, Stream: true, TypeFrom: "type"}},
		Settings: []fg.Setting{
			{Name: "type", Label: "Type", Kind: fg.KindSelect, Required: true, Default: streamVideo,
				Options:      []string{streamVideo, streamAudio, streamSubtitle},
				OptionLabels: map[string]string{streamVideo: "Video", streamAudio: "Audio", streamSubtitle: "Subtitle"},
				Help:         "The type of stream it merges: wire the branches of an If into it, then it into one Container input."},
		},
		Process: func(_ context.Context, _ fg.NodeContext, v video) (video, string, error) { return v, "", nil },
	}
}
