package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-bumbu/tempo"
)

// Example is the name of the placeholder job.
// TODO replace with the transcode job
const Example = "example"

// exampleSteps is how many steps a run of the example job works through.
const exampleSteps = 5

// catalogue is every job the app defines, in the order the API lists them. A
// new job is one more entry here and its run function.
func (s *Service) catalogue() []definition {
	return []definition{
		{
			name:        Example,
			title:       "Example job",
			description: "Placeholder that logs a few lines and reports progress; replaced by the transcode job.",
			run:         s.runExample,
		},
		{
			name:        PipelineJob,
			title:       "Pipeline",
			description: "Runs a pipeline with property values; started from the pipeline's page.",
			hidden:      true,
			run:         s.runPipeline,
		},
		{
			name:        PreviewJob,
			title:       "Pipeline preview",
			description: "Previews a pipeline without writing anything; started from the pipeline's page.",
			hidden:      true,
			run:         s.runPreview,
		},
	}
}

// runExample runs Example: exampleSteps steps of exampleStep, reporting
// progress and logging a line per step. It stops at the first failing step,
// and returns ctx's error when a cancel or a shutdown stops it, so the run
// ends canceled rather than failed.
func (s *Service) runExample(ctx context.Context, log *slog.Logger, prog tempo.Progress, _ []byte) error {
	prog.SetStage("Working")
	prog.SetTotal(exampleSteps)
	for i := range exampleSteps {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.exampleStep(ctx, i); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		log.Info(fmt.Sprintf("step %d of %d", i+1, exampleSteps))
		prog.Inc(1)
	}
	return nil
}

// exampleStepDelay is the time the stub pretends to work on one step, so a
// run's progress can be watched in the UI.
const exampleStepDelay = 50 * time.Millisecond

// exampleStepStub stands in for the work of one step.
func exampleStepStub(ctx context.Context, _ int) error {
	t := time.NewTimer(exampleStepDelay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
