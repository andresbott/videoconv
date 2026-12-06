package jobs

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestRunPreview(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		fake := &fakePipelines{}
		svc := newService(t, db, Cfg{Pipelines: fake})
		run, reused, err := svc.RunPreview(ctx, "p1", map[string]any{"in": "/videos"})
		if err != nil || reused {
			t.Fatalf("preview: %v reused=%v", err, reused)
		}
		if run.Job != PreviewJob || run.Pipeline != "p1" {
			t.Fatalf("run = %+v", run)
		}
		waitRun(t, svc, run.ID, hasStatus("complete"))
		calls := fake.previewCalls()
		if len(calls) != 1 {
			t.Fatalf("previews = %+v", calls)
		}
		// the executor gets the id of the job run, so the preview is found by it
		if calls[0].runID != run.ID || calls[0].pipelineID != "p1" || calls[0].props["in"] != "/videos" {
			t.Errorf("preview call = %+v, run %s", calls[0], run.ID)
		}
		fake.mu.Lock()
		executed := len(fake.ids)
		fake.mu.Unlock()
		if executed != 0 {
			t.Errorf("a preview executed the pipeline %d time(s)", executed)
		}
		lines, err := svc.Log(ctx, run.ID, 0)
		if err != nil || !strings.Contains(logText(lines), "previewed p1") {
			t.Errorf("log = %v, %v", lines, err)
		}
	})
}

func TestRunPreviewCoalescesPerPipeline(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		fake := &fakePipelines{block: make(chan struct{})}
		svc := newService(t, db, Cfg{Pipelines: fake, Parallelism: 2})
		first, _, err := svc.RunPreview(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		again, reused, err := svc.RunPreview(ctx, "p1", map[string]any{"other": 1})
		if err != nil || !reused || again.ID != first.ID {
			t.Fatalf("second preview of p1: %+v reused=%v err=%v", again, reused, err)
		}
		// a real run of the same pipeline does not share the preview's slot,
		// and runs alongside it
		real, reused, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil || reused || real.ID == first.ID {
			t.Fatalf("run of p1: %+v reused=%v err=%v", real, reused, err)
		}
		waitRun(t, svc, first.ID, hasStatus("running"))
		waitRun(t, svc, real.ID, hasStatus("running"))
		other, reused, err := svc.RunPreview(ctx, "p2", nil)
		if err != nil || reused || other.ID == first.ID {
			t.Fatalf("preview of p2: %+v reused=%v err=%v", other, reused, err)
		}
		close(fake.block)
		waitRun(t, svc, first.ID, hasStatus("complete"))
		waitRun(t, svc, real.ID, hasStatus("complete"))
		waitRun(t, svc, other.ID, hasStatus("complete"))
		if calls := fake.previewCalls(); len(calls) != 2 {
			t.Errorf("previews = %+v", calls)
		}
	})
}

func TestPreviewsArePipelineRuns(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		run, _, err := svc.RunPipeline(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, run.ID, hasStatus("complete"))
		preview, _, err := svc.RunPreview(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, preview.ID, hasStatus("complete"))
		other, _, err := svc.RunPreview(ctx, "p2", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, other.ID, hasStatus("complete"))

		// a pipeline's runs list its previews too, newest first; the job
		// tells them apart
		runs, err := svc.PipelineRuns(ctx, "p1")
		if err != nil || len(runs) != 2 || runs[0].ID != preview.ID || runs[1].ID != run.ID {
			t.Fatalf("pipeline runs = %+v, %v", runs, err)
		}
		if runs[0].Job != PreviewJob || runs[1].Job != PipelineJob {
			t.Errorf("jobs = %s, %s", runs[0].Job, runs[1].Job)
		}
		// but a preview is never the pipeline's lastRun
		latest, err := svc.LatestPipelineRuns(ctx)
		if err != nil || latest["p1"].ID != run.ID {
			t.Errorf("latest = %+v, %v", latest, err)
		}
		all, err := svc.Runs(ctx)
		if err != nil || len(all) != 3 || all[1].ID != preview.ID || all[1].Pipeline != "p1" {
			t.Errorf("runs = %+v, %v", all, err)
		}
	})
}

func TestPreviewOnlyPipelineHasNoLastRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		preview, _, err := svc.RunPreview(ctx, "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, preview.ID, hasStatus("complete"))
		if latest, err := svc.LatestPipelineRuns(ctx); err != nil || len(latest) != 0 {
			t.Errorf("latest = %+v, %v", latest, err)
		}
		if runs, err := svc.PipelineRuns(ctx, "p1"); err != nil || len(runs) != 1 || runs[0].ID != preview.ID {
			t.Errorf("pipeline runs = %+v, %v", runs, err)
		}
	})
}

func TestPreviewFails(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{fail: errors.New("boom")}})
		run, _, err := svc.RunPreview(context.Background(), "p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitRun(t, svc, run.ID, hasStatus("failed"))
	})
}

func TestPreviewRunParams(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx, log := context.Background(), slog.New(slog.DiscardHandler)
		if err := svc.runPreview(ctx, log, nil, []byte("{")); err == nil {
			t.Error("bad params should fail")
		}
		if err := svc.runPreview(ctx, log, nil, []byte(`{"pipeline":"p1","nonce":"n"}`)); err == nil {
			t.Error("no executor should fail")
		}
	})
}

func TestPreviewWithoutItsRunFails(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		fake := &fakePipelines{}
		svc := newService(t, db, Cfg{Pipelines: fake})
		ctx, log := context.Background(), slog.New(slog.DiscardHandler)
		// a nonce no queued run carries: the run id cannot be found
		err := svc.runPreview(ctx, log, nil, []byte(`{"pipeline":"p1","nonce":"n"}`))
		if err == nil || !strings.Contains(err.Error(), "preview run not found") {
			t.Errorf("unknown nonce: %v", err)
		}
		if calls := fake.previewCalls(); len(calls) != 0 {
			t.Errorf("previews = %+v", calls)
		}
	})
}

func TestPreviewJobIsHidden(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		list, err := svc.Jobs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range list {
			if j.Name == PreviewJob {
				t.Error("the preview job is listed")
			}
		}
		if _, _, err := svc.Trigger(ctx, PreviewJob); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("trigger: %v", err)
		}
		if _, err := svc.CreateSchedule(ctx, PreviewJob, ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("schedule: %v", err)
		}
	})
}
