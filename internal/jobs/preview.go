package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-bumbu/tempo"
	"github.com/google/uuid"
)

// PreviewJob is the name of the hidden job that previews a pipeline: a dry
// run that writes nothing and stores what it found under its run id.
const PreviewJob = "pipeline-preview"

// errPreviewRunNotFound fails a preview whose own run cannot be found.
var errPreviewRunNotFound = errors.New("preview run not found")

// RunPreview queues a preview of the pipeline with the given property values.
// While a preview of the same pipeline is waiting or running, it returns that
// run with reused true instead; a real run of the pipeline does not count, the
// two run side by side. It does not check that the pipeline exists.
func (s *Service) RunPreview(_ context.Context, pipelineID string, props map[string]any) (Run, bool, error) {
	if props == nil {
		props = map[string]any{}
	}
	// the nonce lets the run find its own task, and so its id (runPreview);
	// the reuse check ignores it
	params, err := json.Marshal(pipelineParams{Pipeline: pipelineID, Properties: props, Nonce: uuid.NewString()})
	if err != nil {
		return Run{}, false, fmt.Errorf("encode pipeline preview: %w", err)
	}
	info, reused, err := s.enqueue(PreviewJob, params, func(t tempo.TaskInfo) bool {
		return pipelineOf(t) == pipelineID
	})
	if err != nil {
		return Run{}, false, err
	}
	return s.toRun(info), reused, nil
}

// runPreview runs PreviewJob: the preview of the pipeline of params through
// the executor, under the id of its own run.
func (s *Service) runPreview(ctx context.Context, log *slog.Logger, prog tempo.Progress, params []byte) error {
	var p pipelineParams
	if err := json.Unmarshal(params, &p); err != nil {
		return fmt.Errorf("decode pipeline preview: %w", err)
	}
	if s.pipelines == nil {
		return errors.New("pipelines are not available")
	}
	runID, ok := s.previewRunID(p.Nonce)
	if !ok {
		return errPreviewRunNotFound
	}
	prog.SetStage("Previewing pipeline")
	return s.pipelines.Preview(ctx, runID, p.Pipeline, p.Properties, log)
}

// previewRunID returns the id of the PreviewJob run whose params carry nonce.
// tempo hands a handler no task id, so the run looks itself up.
// TODO use the task id once tempo passes it to the handler.
func (s *Service) previewRunID(nonce string) (string, bool) {
	if nonce == "" {
		return "", false
	}
	for _, t := range s.runner.List() {
		if t.Name != PreviewJob {
			continue
		}
		var p pipelineParams
		if err := json.Unmarshal(t.Params, &p); err == nil && p.Nonce == nonce {
			return t.ID.String(), true
		}
	}
	return "", false
}
