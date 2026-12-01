package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-bumbu/tempo/schedule"
)

// Schedules of a pipeline are schedules of the hidden PipelineJob whose
// params name the pipeline. A fire runs it with no property values, so the
// stored defaults apply, and is skipped while a run of the same pipeline is
// waiting or running. Like RunPipeline, none of these check that the
// pipeline exists: a fire of a deleted one fails its run.

// PipelineSchedules returns the schedules of the pipeline, oldest first;
// never nil.
func (s *Service) PipelineSchedules(ctx context.Context, pipelineID string) ([]Schedule, error) {
	all, err := s.schedules(ctx)
	if err != nil {
		return nil, err
	}
	out := []Schedule{}
	for _, sc := range all {
		if sc.Job == PipelineJob && sc.Pipeline == pipelineID {
			out = append(out, sc)
		}
	}
	return out, nil
}

// ScheduledPipelines returns the ids of the pipelines that have schedules,
// each once, sorted; never nil. The app uses it to find the schedules of
// pipelines deleted meanwhile.
func (s *Service) ScheduledPipelines(ctx context.Context) ([]string, error) {
	all, err := s.schedules(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, sc := range all {
		if sc.Job == PipelineJob && !slices.Contains(out, sc.Pipeline) {
			out = append(out, sc.Pipeline)
		}
	}
	slices.Sort(out)
	return out, nil
}

// AddPipelineSchedule adds a schedule that runs the pipeline, at most
// MaxSchedulesPerPipeline per pipeline.
func (s *Service) AddPipelineSchedule(ctx context.Context, pipelineID string, in ScheduleInput) (Schedule, error) {
	if strings.TrimSpace(pipelineID) == "" {
		return Schedule{}, &ValidationError{Field: "pipeline", Msg: "must not be empty"}
	}
	params, err := json.Marshal(pipelineParams{Pipeline: pipelineID})
	if err != nil {
		return Schedule{}, fmt.Errorf("encode pipeline schedule: %w", err)
	}
	sch := schedule.Schedule{TaskName: PipelineJob, Cron: in.Cron, Enabled: in.Enabled, Params: params}
	return s.createSchedule(ctx, sch, MaxSchedulesPerPipeline, func(sc Schedule) bool {
		return sc.Job == PipelineJob && sc.Pipeline == pipelineID
	})
}

// UpdatePipelineSchedule changes the cron expression or the enabled flag of
// one of the pipeline's schedules.
func (s *Service) UpdatePipelineSchedule(ctx context.Context, pipelineID, id string, p SchedulePatch) (Schedule, error) {
	return s.updateSchedule(ctx, id, p, pipelineOwns(pipelineID))
}

// DeletePipelineSchedule deletes one of the pipeline's schedules. Runs it
// queued already are not affected.
func (s *Service) DeletePipelineSchedule(ctx context.Context, pipelineID, id string) error {
	return s.deleteSchedule(ctx, id, pipelineOwns(pipelineID))
}

// DeletePipelineSchedules deletes every schedule of the pipeline, for when
// the pipeline is deleted. A schedule gone already is no error; it tries
// every schedule and returns the other failures joined.
func (s *Service) DeletePipelineSchedules(ctx context.Context, pipelineID string) error {
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	all, err := s.sched.List(ctx)
	if err != nil {
		return fmt.Errorf("list schedules: %w", err)
	}
	owns := pipelineOwns(pipelineID)
	var errs []error
	for _, info := range all {
		if !owns(info) {
			continue
		}
		err := s.sched.Delete(ctx, info.ID)
		if err != nil && !errors.Is(err, schedule.ErrScheduleNotFound) {
			errs = append(errs, fmt.Errorf("delete schedule %s: %w", info.ID, err))
		}
	}
	return errors.Join(errs...)
}

// pipelineOwns accepts the schedules of the pipeline.
func pipelineOwns(pipelineID string) func(schedule.ScheduleInfo) bool {
	return func(info schedule.ScheduleInfo) bool {
		return info.TaskName == PipelineJob && pipelineIDOf(info.Params) == pipelineID
	}
}
