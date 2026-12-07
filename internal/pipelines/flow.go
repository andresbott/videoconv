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
				Help: "Read from the first video track that is not cover art. An unknown bitrate is estimated from the file's."},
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
