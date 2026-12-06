package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-bumbu/tempo"
)

// PipelineJob is the name of the hidden job that runs a pipeline.
const PipelineJob = "pipeline"

// pipelineParams are the params of a PipelineJob or PreviewJob run. Nonce
// is set on a preview only, for it to find its own run (runPreview).
type pipelineParams struct {
	Pipeline   string         `json:"pipeline"`
	Properties map[string]any `json:"properties"`
	Nonce      string         `json:"nonce,omitempty"`
}

// RunPipeline queues a run of the pipeline with the given property values.
// While a run of the same pipeline is waiting or running, it returns that run
// with reused true instead. It does not check that the pipeline exists.
func (s *Service) RunPipeline(_ context.Context, pipelineID string, props map[string]any) (Run, bool, error) {
	if props == nil {
		props = map[string]any{}
	}
	params, err := json.Marshal(pipelineParams{Pipeline: pipelineID, Properties: props})
	if err != nil {
		return Run{}, false, fmt.Errorf("encode pipeline run: %w", err)
	}
	info, reused, err := s.enqueue(PipelineJob, params, func(t tempo.TaskInfo) bool {
		return pipelineOf(t) == pipelineID
	})
	if err != nil {
		return Run{}, false, err
	}
	return s.toRun(info), reused, nil
}

// PipelineRuns returns the runs of one pipeline, newest first: its real runs
// (PipelineJob) and its previews (PreviewJob), told apart by Run.Job. A
// preview is still never the pipeline's lastRun (LatestPipelineRuns).
func (s *Service) PipelineRuns(ctx context.Context, pipelineID string) ([]Run, error) {
	all, err := s.Runs(ctx)
	if err != nil {
		return nil, err
	}
	out := []Run{}
	for _, r := range all {
		if (r.Job == PipelineJob || r.Job == PreviewJob) && r.Pipeline == pipelineID {
			out = append(out, r)
		}
	}
	return out, nil
}

// LatestPipelineRuns returns the latest run (the one queued last) of every
// pipeline that has a run in the history, keyed by pipeline id. Only runs of
// PipelineJob count: a preview (PreviewJob) is no run of the pipeline, so it
// is never its lastRun.
func (s *Service) LatestPipelineRuns(ctx context.Context) (map[string]Run, error) {
	all, err := s.Runs(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]Run{}
	for _, r := range all { // newest first: the first run of a pipeline is its latest
		if r.Job != PipelineJob || r.Pipeline == "" {
			continue
		}
		if _, seen := out[r.Pipeline]; !seen {
			out[r.Pipeline] = r
		}
	}
	return out, nil
}

// pipelineOf returns the pipeline id of a PipelineJob or PreviewJob task, or
// "".
func pipelineOf(t tempo.TaskInfo) string {
	if t.Name != PipelineJob && t.Name != PreviewJob {
		return ""
	}
	return pipelineIDOf(t.Params)
}

// pipelineIDOf returns the pipeline id of PipelineJob or PreviewJob params,
// or "".
func pipelineIDOf(params []byte) string {
	var p pipelineParams
	if err := json.Unmarshal(params, &p); err != nil {
		return ""
	}
	return p.Pipeline
}

// runPipeline runs PipelineJob: the pipeline of params through the executor.
func (s *Service) runPipeline(ctx context.Context, log *slog.Logger, prog tempo.Progress, params []byte) error {
	var p pipelineParams
	if err := json.Unmarshal(params, &p); err != nil {
		return fmt.Errorf("decode pipeline run: %w", err)
	}
	if s.pipelines == nil {
		return errors.New("pipelines are not available")
	}
	prog.SetStage("Running pipeline")
	return s.pipelines.Execute(ctx, p.Pipeline, p.Properties, log)
}
