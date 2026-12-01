package cmd

import (
	"context"
	"errors"
	"log/slog"

	"github.com/AndresBott/videoconv/internal/pipelines"
)

// scheduledPipelines is what the sweep needs from the jobs module.
type scheduledPipelines interface {
	ScheduledPipelines(ctx context.Context) ([]string, error)
	DeletePipelineSchedules(ctx context.Context, pipelineID string) error
}

// pipelineGetter is what the sweep needs from the pipelines module.
type pipelineGetter interface {
	Get(ctx context.Context, id string) (pipelines.Pipeline, error)
}

// sweepPipelineSchedules deletes the schedules of pipelines that no longer
// exist. Deleting a pipeline deletes its schedules too, but a failure there,
// or a schedule added while the pipeline was deleted, leaves some behind;
// the API cannot reach them (their routes are a 404) and each fire would
// fail. It runs at startup, right after the jobs start (tempo deletes
// schedules only on a started scheduler), and never fails it: every failure
// is logged and the schedules concerned are kept.
func sweepPipelineSchedules(ctx context.Context, js scheduledPipelines, ps pipelineGetter, l *slog.Logger) {
	l = l.With(slog.String("component", "jobs"))
	ids, err := js.ScheduledPipelines(ctx)
	if err != nil {
		l.Error("sweep pipeline schedules", slog.String("error", err.Error()))
		return
	}
	for _, id := range ids {
		_, err := ps.Get(ctx, id)
		switch {
		case err == nil:
			continue
		case !errors.Is(err, pipelines.ErrNotFound):
			l.Error("sweep pipeline schedules: look up pipeline", slog.String("pipeline", id), slog.String("error", err.Error()))
			continue
		}
		if err := js.DeletePipelineSchedules(ctx, id); err != nil {
			l.Error("sweep pipeline schedules: delete", slog.String("pipeline", id), slog.String("error", err.Error()))
			continue
		}
		l.Info("deleted the schedules of a deleted pipeline", slog.String("pipeline", id))
	}
}
