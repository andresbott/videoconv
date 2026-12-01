package jobs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
)

// fakePipelines records the runs and previews it executes; block holds each
// run and preview until closed when set, and fail makes every one fail.
type fakePipelines struct {
	mu       sync.Mutex
	calls    []map[string]any
	ids      []string
	previews []fakePreview
	block    chan struct{}
	fail     error
}

// fakePreview is one call of fakePipelines.Preview.
type fakePreview struct {
	runID, pipelineID string
	props             map[string]any
}

func (f *fakePipelines) Execute(ctx context.Context, id string, props map[string]any, log *slog.Logger) error {
	f.mu.Lock()
	f.ids = append(f.ids, id)
	f.calls = append(f.calls, props)
	f.mu.Unlock()
	log.Info("ran " + id)
	return f.wait(ctx)
}

func (f *fakePipelines) Preview(ctx context.Context, runID, id string, props map[string]any, log *slog.Logger) error {
	f.mu.Lock()
	f.previews = append(f.previews, fakePreview{runID: runID, pipelineID: id, props: props})
	f.mu.Unlock()
	log.Info("previewed " + id)
	return f.wait(ctx)
}

func (f *fakePipelines) previewCalls() []fakePreview {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.previews)
}

// wait holds the call until block is closed or ctx ends, then fails with fail.
func (f *fakePipelines) wait(ctx context.Context) error {
	if f.block != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-f.block:
		}
	}
	return f.fail
}

func TestRunPipeline(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		fake := &fakePipelines{}
		svc := newService(t, db, Cfg{Pipelines: fake})
		run, reused, err := svc.RunPipeline(ctx, "p1", map[string]any{"in": "/videos", "n": 2})
		if err != nil || reused {
			t.Fatalf("run: %v reused=%v", err, reused)
		}
		if run.Job != PipelineJob || run.Pipeline != "p1" {
			t.Fatalf("run = %+v", run)
		}
		waitRun(t, svc, run.ID, hasStatus("complete"))
		fake.mu.Lock()
		got := fake.calls[0]
		fake.mu.Unlock()
		if got["in"] != "/videos" || got["n"] != float64(2) {
			t.Errorf("props = %v", got)
		}
		lines, err := svc.Log(ctx, run.ID, 0)
		if err != nil || !strings.Contains(logText(lines), "ran p1") {
			t.Errorf("log = %v, %v", lines, err)
		}
		runs, err := svc.PipelineRuns(ctx, "p1")
		if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
			t.Errorf("pipeline runs = %+v, %v", runs, err)
		}
		if runs, _ := svc.PipelineRuns(ctx, "p2"); len(runs) != 0 {
			t.Errorf("other pipeline runs = %+v", runs)
		}
	})
}

func TestRunPipelineCoalescesPerPipeline(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		fake := &fakePipelines{block: make(chan struct{})}
		svc := newService(t, db, Cfg{Pipelines: fake})
		first, _, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		again, reused, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil || !reused || again.ID != first.ID {
			t.Fatalf("second run of p1: %+v reused=%v err=%v", again, reused, err)
		}
		other, reused, err := svc.RunPipeline(ctx, "p2", nil)
		if err != nil || reused || other.ID == first.ID {
			t.Fatalf("run of p2: %+v reused=%v err=%v", other, reused, err)
		}
		close(fake.block)
		waitRun(t, svc, first.ID, hasStatus("complete"))
		waitRun(t, svc, other.ID, hasStatus("complete"))
	})
}

func TestPipelineRunFails(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{fail: errors.New("boom")}})
		run, _, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, run.ID, hasStatus("failed"))
	})
}

func TestPipelineRunParams(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx, log := context.Background(), slog.New(slog.DiscardHandler)
		if err := svc.runPipeline(ctx, log, nil, []byte("{")); err == nil {
			t.Error("bad params should fail")
		}
		if err := svc.runPipeline(ctx, log, nil, []byte(`{"pipeline":"p1"}`)); err == nil {
			t.Error("no executor should fail")
		}
	})
}

func TestPipelineJobIsHidden(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		list, err := svc.Jobs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range list {
			if j.Name == PipelineJob {
				t.Error("the pipeline job is listed")
			}
		}
		if _, _, err := svc.Trigger(ctx, PipelineJob); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("trigger: %v", err)
		}
		if _, err := svc.CreateSchedule(ctx, PipelineJob, ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("schedule: %v", err)
		}
		// its runs are still runs: listed, readable, cancelable
		run, _, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, run.ID, hasStatus("complete"))
		all, err := svc.Runs(ctx)
		if err != nil || len(all) != 1 || all[0].Pipeline != "p1" {
			t.Errorf("runs = %+v, %v", all, err)
		}
	})
}

func TestLatestPipelineRuns(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		if latest, err := svc.LatestPipelineRuns(ctx); err != nil || len(latest) != 0 {
			t.Fatalf("no runs: %+v, %v", latest, err)
		}
		first, _, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, first.ID, hasStatus("complete"))
		second, _, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, second.ID, hasStatus("complete"))
		other, _, err := svc.RunPipeline(ctx, "p2", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, other.ID, hasStatus("complete"))
		trigger(t, svc) // a run of another job is no pipeline's run

		latest, err := svc.LatestPipelineRuns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(latest) != 2 {
			t.Fatalf("latest = %+v", latest)
		}
		if latest["p1"].ID != second.ID || latest["p2"].ID != other.ID {
			t.Errorf("latest p1 = %+v, p2 = %+v", latest["p1"], latest["p2"])
		}
		if latest["p1"].Status != "complete" || latest["p1"].EndedAt.IsZero() {
			t.Errorf("latest p1 = %+v", latest["p1"])
		}
	})
}
