package handlers

import (
	"time"

	"github.com/AndresBott/videoconv/internal/pipelines"
)

// pipelinePreviewResponse is schema PipelinePreview.
type pipelinePreviewResponse struct {
	RunID        string                `json:"runId"`
	PipelineID   string                `json:"pipelineId"`
	Status       string                `json:"status"`
	Error        string                `json:"error,omitempty"`
	CreatedAt    time.Time             `json:"createdAt"`
	Inputs       []previewFileResponse `json:"inputs"`
	Outputs      []previewFileResponse `json:"outputs"`
	InputsTotal  int                   `json:"inputsTotal"`
	OutputsTotal int                   `json:"outputsTotal"`
	Truncated    bool                  `json:"truncated"`
	Errors       []previewItemError    `json:"errors"`
}

// previewFileResponse is schema PreviewFile.
type previewFileResponse struct {
	Path   string            `json:"path"`
	Source string            `json:"source,omitempty"`
	Media  mediaInfoResponse `json:"media"`
}

// mediaInfoResponse is schema MediaInfo.
type mediaInfoResponse struct {
	Container       string               `json:"container"`
	DurationSeconds float64              `json:"durationSeconds"`
	SizeBytes       int64                `json:"sizeBytes"`
	BitRate         int64                `json:"bitRate"`
	Tracks          []mediaTrackResponse `json:"tracks"`
}

// mediaTrackResponse is schema MediaTrack; the fields that do not apply to
// the track's kind are zero, so omitted.
type mediaTrackResponse struct {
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

// previewItemError is schema PreviewItemError.
type previewItemError struct {
	Source  string `json:"source"`
	Item    int    `json:"item"`
	Node    string `json:"node"`
	Message string `json:"message"`
	Handled bool   `json:"handled"`
}

func toPreviewResponse(pv pipelines.Preview) pipelinePreviewResponse {
	errs := make([]previewItemError, 0, len(pv.Errors))
	for _, e := range pv.Errors {
		errs = append(errs, previewItemError{Source: e.Source, Item: e.Item, Node: e.NodeID, Message: e.Msg,
			Handled: e.Handled})
	}
	return pipelinePreviewResponse{
		RunID: pv.RunID, PipelineID: pv.PipelineID, Status: string(pv.Status), Error: pv.Error,
		CreatedAt: pv.CreatedAt, Inputs: toPreviewFiles(pv.Inputs), Outputs: toPreviewFiles(pv.Outputs),
		InputsTotal: pv.InputsTotal, OutputsTotal: pv.OutputsTotal, Truncated: pv.Truncated, Errors: errs,
	}
}

func toPreviewFiles(files []pipelines.PreviewFile) []previewFileResponse {
	out := make([]previewFileResponse, 0, len(files))
	for _, f := range files {
		out = append(out, previewFileResponse{Path: f.Path, Source: f.Source, Media: toMediaInfo(f.Media)})
	}
	return out
}

func toMediaInfo(m pipelines.Media) mediaInfoResponse {
	tracks := make([]mediaTrackResponse, 0, len(m.Tracks))
	for _, t := range m.Tracks {
		tracks = append(tracks, mediaTrackResponse{
			Index: t.Index, Kind: t.Kind, Codec: t.Codec, Language: t.Language, Title: t.Title,
			BitRate: t.BitRate, Width: t.Width, Height: t.Height, FrameRate: t.FrameRate,
			Channels: t.Channels, SampleRate: t.SampleRate,
		})
	}
	return mediaInfoResponse{
		Container: m.Container, DurationSeconds: m.DurationSec, SizeBytes: m.SizeBytes, BitRate: m.BitRate,
		Tracks: tracks,
	}
}
