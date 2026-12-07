package cmd

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/AndresBott/videoconv/internal/jobs"
	"github.com/AndresBott/videoconv/internal/pipelines"
	"github.com/go-bumbu/db/gormdb/gormdbtest"
	"github.com/go-bumbu/db/gormdb/sqlite"
)

// TestSweepPipelineSchedules runs the startup sweep on the real modules: the
// schedules of a pipeline deleted meanwhile go, the others stay.
func TestSweepPipelineSchedules(t *testing.T) {
	ctx := context.Background()
	db := gormdbtest.Sqlite(t, sqlite.Driver{})
	pipelinesSvc, err := pipelines.New(db, pipelines.Cfg{})
	if err != nil {
		t.Fatal(err)
	}
	jobsSvc, err := jobs.New(db, jobs.Cfg{LogDir: t.TempDir(), Pipelines: pipelinesSvc})
	if err != nil {
		t.Fatal(err)
	}
	// tempo writes schedules only on a started scheduler, as in runServer
	if err := jobsSvc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := jobsSvc.ShutDown(context.Background()); err != nil {
			t.Errorf("jobs.ShutDown: %v", err)
		}
	})
	kept, err := pipelinesSvc.Create(ctx, pipelines.Input{Name: "kept"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := pipelinesSvc.Create(ctx, pipelines.Input{Name: "gone"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{kept.ID, gone.ID, gone.ID} {
		if _, err := jobsSvc.AddPipelineSchedule(ctx, id, jobs.ScheduleInput{Cron: "0 3 * * *", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	// deleted behind the API's back, as a failed cleanup or a race leaves it
	if err := pipelinesSvc.Delete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	sweepPipelineSchedules(ctx, jobsSvc, pipelinesSvc, slog.New(slog.NewTextHandler(&logs, nil)))

	if got, err := jobsSvc.PipelineSchedules(ctx, gone.ID); err != nil || len(got) != 0 {
		t.Errorf("schedules of the deleted pipeline: %+v, %v; want none", got, err)
	}
	if got, err := jobsSvc.PipelineSchedules(ctx, kept.ID); err != nil || len(got) != 1 {
		t.Errorf("schedules of the kept pipeline: %+v, %v; want its one", got, err)
	}
	if !strings.Contains(logs.String(), "pipeline="+gone.ID) || strings.Contains(logs.String(), "pipeline="+kept.ID) {
		t.Errorf("logs: %s; want one line for the deleted pipeline only", logs.String())
	}
}

// fakeScheduled lists the pipelines with schedules and records deletes.
type fakeScheduled struct {
	ids       []string
	listErr   error
	deleteErr error
	deleted   []string
}

func (f *fakeScheduled) ScheduledPipelines(context.Context) ([]string, error) {
	return f.ids, f.listErr
}

func (f *fakeScheduled) DeletePipelineSchedules(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

// fakeGetter finds the pipelines in found, fails for "broken" and reports
// the rest as not found.
type fakeGetter struct{ found map[string]bool }

func (f fakeGetter) Get(_ context.Context, id string) (pipelines.Pipeline, error) {
	switch {
	case id == "broken":
		return pipelines.Pipeline{}, errors.New("db down")
	case f.found[id]:
		return pipelines.Pipeline{ID: id}, nil
	}
	return pipelines.Pipeline{}, pipelines.ErrNotFound
}

// TestSweepPipelineSchedulesFailures checks the sweep never fails startup: a
// failing step is logged at error level, and schedules of a pipeline whose
// lookup failed are kept.
func TestSweepPipelineSchedulesFailures(t *testing.T) {
	ctx := context.Background()
	var logs bytes.Buffer
	l := slog.New(slog.NewTextHandler(&logs, nil))

	sweepPipelineSchedules(ctx, &fakeScheduled{listErr: errors.New("db down")}, fakeGetter{}, l)
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "db down") {
		t.Errorf("list failure: logs %s", logs.String())
	}

	logs.Reset()
	f := &fakeScheduled{ids: []string{"broken", "here", "gone"}, deleteErr: errors.New("disk full")}
	sweepPipelineSchedules(ctx, f, fakeGetter{found: map[string]bool{"here": true}}, l)
	if len(f.deleted) != 1 || f.deleted[0] != "gone" {
		t.Errorf("deleted %v; want only gone", f.deleted)
	}
	for _, want := range []string{"pipeline=broken", "pipeline=gone", "disk full"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs miss %q: %s", want, logs.String())
		}
	}
}
