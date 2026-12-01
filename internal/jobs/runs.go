package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-bumbu/tempo"
	"github.com/google/uuid"
)

// Run is one execution of a job.
type Run struct {
	ID  string
	Job string
	// Status is tempo's: waiting, running, complete, failed, panicked,
	// canceled or cancel_error (a cancel that timed out; it still ends with
	// the status its own return gives).
	Status string
	// Pipeline is the id of the pipeline a run of PipelineJob runs or a run of
	// PreviewJob previews; empty for the other jobs.
	Pipeline string
	QueuedAt time.Time
	// StartedAt and EndedAt are zero until the run starts and ends.
	StartedAt time.Time
	EndedAt   time.Time
	// Progress is the latest progress of a running run; nil otherwise.
	Progress *Progress
}

// Progress is how far a running run is: Done of Total units of its current
// Stage. Total is 0 while the size is not known.
type Progress struct {
	Done  int64
	Total int64
	Stage string
}

// LogLine is one line of a run's log.
type LogLine struct {
	At      time.Time
	Level   string
	Message string
}

// Trigger queues a run of the job. While a run of the job is waiting or
// running, it returns that run with reused true instead of queueing a second
// one.
func (s *Service) Trigger(_ context.Context, job string) (run Run, reused bool, err error) {
	if _, ok := s.publicDefinition(job); !ok {
		return Run{}, false, ErrJobNotFound
	}
	info, reused, err := s.enqueue(job, nil, func(tempo.TaskInfo) bool { return true })
	if err != nil {
		return Run{}, false, err
	}
	return s.toRun(info), reused, nil
}

// enqueue queues a run of job with params unless a waiting or running run of
// job that same accepts is there already. The check and the enqueue happen
// under one lock, so two concurrent triggers cannot both queue. Schedule fires
// come through here too, so a job has at most one waiting or running run (a
// pipeline run, one per pipeline).
func (s *Service) enqueue(job string, params []byte, same func(tempo.TaskInfo) bool) (tempo.TaskInfo, bool, error) {
	s.enqueueMu.Lock()
	defer s.enqueueMu.Unlock()
	for _, t := range s.runner.List() {
		active := t.Status == tempo.TaskStatusWaiting || t.Status == tempo.TaskStatusRunning
		if active && t.Name == job && same(t) {
			return t, true, nil
		}
	}
	id, _, err := s.runner.AddRaw(job, params)
	if errors.Is(err, tempo.ErrQueueFull) {
		return tempo.TaskInfo{}, false, ErrQueueFull
	}
	if err != nil {
		return tempo.TaskInfo{}, false, fmt.Errorf("enqueue %s: %w", job, err)
	}
	info, err := s.runner.GetTask(id)
	if err != nil {
		return tempo.TaskInfo{}, false, fmt.Errorf("read queued run: %w", err)
	}
	return info, false, nil
}

// fireEnqueuer is what the scheduler enqueues through: each fire goes through
// enqueue's check, so a fire while the job's run is still going (for
// PipelineJob, a run of the same pipeline) is skipped (logged by the
// scheduler) instead of piling up. The schedule's params go to the run.
type fireEnqueuer struct{ s *Service }

func (f fireEnqueuer) AddRaw(job string, params []byte) (uuid.UUID, bool, error) {
	same := func(tempo.TaskInfo) bool { return true }
	if job == PipelineJob {
		id := pipelineIDOf(params)
		same = func(t tempo.TaskInfo) bool { return pipelineOf(t) == id }
	}
	info, reused, err := f.s.enqueue(job, params, same)
	return info.ID, reused, err
}

// Runs returns the runs of every job, newest first: those waiting or running
// and the history the runner keeps.
func (s *Service) Runs(_ context.Context) ([]Run, error) {
	tasks := s.runner.List()
	slices.SortFunc(tasks, func(x, y tempo.TaskInfo) int {
		if c := y.QueuedAt.Compare(x.QueuedAt); c != 0 {
			return c
		}
		return strings.Compare(x.ID.String(), y.ID.String())
	})
	out := make([]Run, 0, len(tasks))
	for _, t := range tasks {
		if _, ok := s.definition(t.Name); ok {
			out = append(out, s.toRun(t))
		}
	}
	return out, nil
}

// Run returns one run, or ErrRunNotFound.
func (s *Service) Run(_ context.Context, id string) (Run, error) {
	t, err := s.jobTask(id)
	if err != nil {
		return Run{}, err
	}
	return s.toRun(t), nil
}

// Cancel cancels a waiting run, or stops a running one and waits for it to
// end, bounded by ctx. A run that already ended is left as it is.
func (s *Service) Cancel(ctx context.Context, id string) error {
	t, err := s.jobTask(id)
	if err != nil {
		return err
	}
	if ended(t.Status) {
		return nil
	}
	if err := s.runner.Cancel(ctx, t.ID); err != nil {
		// it may have ended between the read and the cancel
		if now, gerr := s.runner.GetTask(t.ID); gerr == nil && ended(now.Status) {
			return nil
		}
		return fmt.Errorf("cancel run %s: %w", id, err)
	}
	return nil
}

// Log returns the last tail lines of a run's log (every line when tail < 1).
func (s *Service) Log(ctx context.Context, id string, tail int) ([]LogLine, error) {
	t, err := s.jobTask(id)
	if err != nil {
		return nil, err
	}
	entries, err := s.logs.Logs(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("read run log: %w", err)
	}
	if tail > 0 && len(entries) > tail {
		entries = entries[len(entries)-tail:]
	}
	out := make([]LogLine, len(entries))
	for i, e := range entries {
		out[i] = LogLine{At: e.At.UTC(), Level: e.Level, Message: e.Message}
	}
	return out, nil
}

// jobTask returns the run id names when it is a run of a job of the
// catalogue; anything else is ErrRunNotFound.
func (s *Service) jobTask(id string) (tempo.TaskInfo, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return tempo.TaskInfo{}, ErrRunNotFound
	}
	t, err := s.runner.GetTask(uid)
	if errors.Is(err, tempo.ErrTaskNotFound) {
		return tempo.TaskInfo{}, ErrRunNotFound
	}
	if err != nil {
		return tempo.TaskInfo{}, fmt.Errorf("read run: %w", err)
	}
	if _, ok := s.definition(t.Name); !ok {
		return tempo.TaskInfo{}, ErrRunNotFound
	}
	return t, nil
}

func ended(st tempo.TaskStatus) bool {
	return slices.Contains(tempo.TaskTerminalStatus, st)
}

// toRun maps a tempo task onto a Run, with the progress of a running one.
func (s *Service) toRun(t tempo.TaskInfo) Run {
	r := Run{
		ID:        t.ID.String(),
		Job:       t.Name,
		Status:    t.Status.Str(),
		Pipeline:  pipelineOf(t),
		QueuedAt:  utc(t.QueuedAt),
		StartedAt: utc(t.StartedAt),
		EndedAt:   utc(t.EndedAt),
	}
	// progress is a live-run thing: an ended run never shows a stale count
	if t.Status == tempo.TaskStatusRunning {
		if p, ok, err := s.progress.Progress(context.Background(), t.ID); err == nil && ok {
			r.Progress = &Progress{Done: p.Done, Total: p.Total, Stage: p.Stage}
		}
	}
	return r
}

// utc converts t to UTC, keeping the zero time zero.
func utc(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.UTC()
}
