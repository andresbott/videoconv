package pipelines

import (
	"encoding/json"
	"fmt"
	"time"
)

// previewRow is the persistence model of a Preview; private to this module.
// The run id is the job run's, so it is the key. Column sizes mirror the
// limits in preview.go.
type previewRow struct {
	RunID      string    `gorm:"primaryKey;size:36"`
	PipelineID string    `gorm:"size:36;not null;index:idx_pipeline_previews_pipeline,priority:1"`
	Status     string    `gorm:"size:16;not null"`
	Error      string    `gorm:"size:1000;not null"`
	Result     string    `gorm:"type:text;not null"`
	CreatedAt  time.Time `gorm:"not null;autoCreateTime:false;index:idx_pipeline_previews_pipeline,priority:2"`
}

// TableName pins the table, so renaming the Go type does not move data.
func (previewRow) TableName() string { return "pipeline_previews" }

// The stored result has the wire shape of the API.
type previewJSON struct {
	Inputs       []previewFileJSON `json:"inputs"`
	InputsTotal  int               `json:"inputsTotal"`
	Outputs      []previewFileJSON `json:"outputs"`
	OutputsTotal int               `json:"outputsTotal"`
	Errors       []itemErrorJSON   `json:"errors"`
	Truncated    bool              `json:"truncated"`
}

type previewFileJSON struct {
	Path   string    `json:"path"`
	Source string    `json:"source,omitempty"`
	Media  mediaJSON `json:"media"`
}

type mediaJSON struct {
	Container       string      `json:"container"`
	DurationSeconds float64     `json:"durationSeconds"`
	SizeBytes       int64       `json:"sizeBytes"`
	BitRate         int64       `json:"bitRate"`
	Tracks          []trackJSON `json:"tracks"`
}

type trackJSON struct {
	Index      int     `json:"index"`
	Kind       string  `json:"kind"`
	Codec      string  `json:"codec"`
	Language   string  `json:"language,omitempty"`
	Title      string  `json:"title,omitempty"`
	BitRate    int64   `json:"bitRate,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	FrameRate  float64 `json:"frameRate,omitempty"`
	Channels   int     `json:"channels,omitempty"`
	SampleRate int     `json:"sampleRate,omitempty"`
}

// toTrackJSON stores the fields of t a preview shows; the others (flags,
// profile, pixel format, channel layout) are for the nodes, not the preview.
func toTrackJSON(t Track) trackJSON {
	return trackJSON{
		Index: t.Index, Kind: t.Kind, Codec: t.Codec, Language: t.Language, Title: t.Title, BitRate: t.BitRate,
		Width: t.Width, Height: t.Height, FrameRate: t.FrameRate, Channels: t.Channels, SampleRate: t.SampleRate,
	}
}

// track is the stored track read back.
func (t trackJSON) track() Track {
	return Track{
		Index: t.Index, Kind: t.Kind, Codec: t.Codec, Language: t.Language, Title: t.Title, BitRate: t.BitRate,
		Width: t.Width, Height: t.Height, FrameRate: t.FrameRate, Channels: t.Channels, SampleRate: t.SampleRate,
	}
}

// itemErrorJSON is one failed item. A row stored before handled failures
// existed has no "handled" key, which reads as false: it had none.
type itemErrorJSON struct {
	Source  string `json:"source"`
	Item    int    `json:"item"`
	Node    string `json:"node"`
	Message string `json:"message"`
	Handled bool   `json:"handled"`
}

// capped returns at most MaxPreviewItems of l and whether it cut any.
func capped[T any](l []T) ([]T, bool) {
	if len(l) > MaxPreviewItems {
		return l[:MaxPreviewItems], true
	}
	return l, false
}

func filesJSON(fs []PreviewFile) []previewFileJSON {
	out := make([]previewFileJSON, len(fs))
	for i, f := range fs {
		m := f.Media
		tracks := make([]trackJSON, len(m.Tracks))
		for k, t := range m.Tracks {
			tracks[k] = toTrackJSON(t)
		}
		out[i] = previewFileJSON{Path: f.Path, Source: f.Source, Media: mediaJSON{
			Container: m.Container, DurationSeconds: m.DurationSec, SizeBytes: m.SizeBytes, BitRate: m.BitRate,
			Tracks: tracks,
		}}
	}
	return out
}

func filesFromJSON(fs []previewFileJSON) []PreviewFile {
	out := make([]PreviewFile, len(fs))
	for i, f := range fs {
		m := f.Media
		tracks := make([]Track, len(m.Tracks))
		for k, t := range m.Tracks {
			tracks[k] = t.track()
		}
		out[i] = PreviewFile{Path: f.Path, Source: f.Source, Media: Media{
			Container: m.Container, DurationSec: m.DurationSeconds, SizeBytes: m.SizeBytes, BitRate: m.BitRate,
			Tracks: tracks,
		}}
	}
	return out
}

// toPreviewRow maps pv onto its row, keeping at most MaxPreviewItems of each
// list and MaxPreviewErrorLen characters of the error; created is the time
// stored.
func toPreviewRow(pv Preview, created time.Time) (previewRow, error) {
	inputs, cutIn := capped(pv.Inputs)
	outputs, cutOut := capped(pv.Outputs)
	errs, cutErr := capped(pv.Errors)
	j := previewJSON{
		Inputs: filesJSON(inputs), InputsTotal: len(pv.Inputs),
		Outputs: filesJSON(outputs), OutputsTotal: len(pv.Outputs),
		Errors:    make([]itemErrorJSON, len(errs)),
		Truncated: cutIn || cutOut || cutErr,
	}
	for i, e := range errs {
		j.Errors[i] = itemErrorJSON{Source: e.Source, Item: e.Item, Node: e.NodeID, Message: e.Msg, Handled: e.Handled}
	}
	b, err := json.Marshal(j)
	if err != nil {
		return previewRow{}, fmt.Errorf("encode preview: %w", err)
	}
	msg := []rune(pv.Error)
	if len(msg) > MaxPreviewErrorLen {
		msg = msg[:MaxPreviewErrorLen]
	}
	return previewRow{
		RunID: pv.RunID, PipelineID: pv.PipelineID, Status: string(pv.Status), Error: string(msg),
		Result: string(b), CreatedAt: created,
	}, nil
}

func (r previewRow) toPreview() (Preview, error) {
	var j previewJSON
	if err := json.Unmarshal([]byte(r.Result), &j); err != nil {
		return Preview{}, fmt.Errorf("preview %s: decode result: %w", r.RunID, err)
	}
	pv := Preview{
		RunID: r.RunID, PipelineID: r.PipelineID, Status: PreviewStatus(r.Status), Error: r.Error,
		// Postgres returns the session's zone; the domain is UTC.
		CreatedAt: r.CreatedAt.UTC(),
		PreviewResult: PreviewResult{
			Inputs: filesFromJSON(j.Inputs), Outputs: filesFromJSON(j.Outputs),
			Errors: make([]ItemError, len(j.Errors)),
		},
		InputsTotal: j.InputsTotal, OutputsTotal: j.OutputsTotal, Truncated: j.Truncated,
	}
	for i, e := range j.Errors {
		pv.Errors[i] = ItemError{Source: e.Source, Item: e.Item, NodeID: e.Node, Msg: e.Message, Handled: e.Handled}
	}
	return pv, nil
}
