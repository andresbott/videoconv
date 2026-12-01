package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func addPipelineSchedule(t *testing.T, svc *Service, pipelineID string) Schedule {
	t.Helper()
	sc, err := svc.AddPipelineSchedule(context.Background(), pipelineID, ScheduleInput{Cron: "0 3 * * *", Enabled: true})
	if err != nil {
		t.Fatalf("add schedule of %s: %v", pipelineID, err)
	}
	return sc
}

// fireSchedule fires a stored schedule now, as its cron would.
func fireSchedule(t *testing.T, svc *Service, id string) string {
	t.Helper()
	runID, err := svc.sched.Trigger(context.Background(), uuid.MustParse(id))
	if err != nil {
		t.Fatalf("fire %s: %v", id, err)
	}
	return runID.String()
}

// waitPipelineRuns polls the runs of a pipeline until cond holds.
func waitPipelineRuns(t *testing.T, svc *Service, pipelineID string, cond func([]Run) bool) []Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		runs, err := svc.PipelineRuns(context.Background(), pipelineID)
		if err != nil {
			t.Fatal(err)
		}
		if cond(runs) {
			return runs
		}
		if time.Now().After(deadline) {
			t.Fatalf("runs of %s: condition not met, last seen %+v", pipelineID, runs)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func pipelineFireParams(t *testing.T, pipelineID string) []byte {
	t.Helper()
	b, err := json.Marshal(pipelineParams{Pipeline: pipelineID})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPipelineScheduleFireRunsThePipeline(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		fake := &fakePipelines{}
		svc := newService(t, db, Cfg{Pipelines: fake})
		sc := addPipelineSchedule(t, svc, "p1")
		if sc.Job != PipelineJob || sc.Pipeline != "p1" || !sc.Enabled || sc.NextRunAt.IsZero() {
			t.Fatalf("created: %+v", sc)
		}

		runID := fireSchedule(t, svc, sc.ID)
		waitRun(t, svc, runID, hasStatus("complete"))
		runs := waitPipelineRuns(t, svc, "p1", func(r []Run) bool { return len(r) == 1 })
		if runs[0].ID != runID || runs[0].Status != "complete" {
			t.Errorf("runs of p1 = %+v", runs)
		}
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if !slices.Equal(fake.ids, []string{"p1"}) || fake.calls[0] != nil {
			t.Errorf("executed %v with %v; want p1 with no values, so the saved ones apply", fake.ids, fake.calls)
		}
	})
}

func TestPipelineScheduleFiresCoalescePerPipeline(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		fake := &fakePipelines{block: make(chan struct{})}
		defer close(fake.block)
		svc := newService(t, db, Cfg{Pipelines: fake})
		fire := fireEnqueuer{svc}

		p1, reused, err := fire.AddRaw(PipelineJob, pipelineFireParams(t, "p1"))
		if err != nil || reused {
			t.Fatalf("fire of p1: %v, reused %v", err, reused)
		}
		p2, reused, err := fire.AddRaw(PipelineJob, pipelineFireParams(t, "p2"))
		if err != nil || reused || p2 == p1 {
			t.Fatalf("fire of p2: %s reused %v err %v; want a run of its own", p2, reused, err)
		}
		again, reused, err := fire.AddRaw(PipelineJob, pipelineFireParams(t, "p1"))
		if err != nil || !reused || again != p1 {
			t.Errorf("second fire of p1: %s reused %v err %v; want the first run %s", again, reused, err, p1)
		}
		if run, err := svc.Run(context.Background(), p2.String()); err != nil || run.Pipeline != "p2" {
			t.Errorf("run of p2 = %+v, %v", run, err)
		}
	})
}

func TestPipelineSchedules(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})

		if got, err := svc.PipelineSchedules(ctx, "p1"); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("no schedules: %#v, %v", got, err)
		}
		first := addPipelineSchedule(t, svc, "p1")
		paused, err := svc.AddPipelineSchedule(ctx, "p1", ScheduleInput{Cron: "0 0 4 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		if paused.Enabled || !paused.NextRunAt.IsZero() {
			t.Errorf("a disabled schedule: %+v", paused)
		}
		other := addPipelineSchedule(t, svc, "p2")

		got, err := svc.PipelineSchedules(ctx, "p1")
		if err != nil || len(got) != 2 || got[0].ID != first.ID || got[1].ID != paused.ID {
			t.Fatalf("schedules of p1 = %+v, %v; want both, oldest first", got, err)
		}

		cron, on := "*/5 * * * *", true
		updated, err := svc.UpdatePipelineSchedule(ctx, "p1", paused.ID, SchedulePatch{Cron: &cron, Enabled: &on})
		if err != nil || updated.Cron != "0 */5 * * * *" || !updated.Enabled || updated.Pipeline != "p1" {
			t.Fatalf("updated = %+v, %v", updated, err)
		}

		if err := svc.DeletePipelineSchedule(ctx, "p1", first.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.DeletePipelineSchedule(ctx, "p1", first.ID); !errors.Is(err, ErrScheduleNotFound) {
			t.Errorf("delete twice: %v", err)
		}
		if got, _ := svc.PipelineSchedules(ctx, "p2"); len(got) != 1 || got[0].ID != other.ID {
			t.Errorf("schedules of p2 = %+v", got)
		}

		// the hidden job's schedules are no job's schedules
		jobs, err := svc.Jobs(ctx)
		if err != nil || len(jobs) != 1 || jobs[0].Name != Example || len(jobs[0].Schedules) != 0 {
			t.Errorf("jobs = %+v, %v", jobs, err)
		}
	})
}

func TestPipelineScheduleOwnership(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		sc := addPipelineSchedule(t, svc, "p1")
		job, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		on := true

		notFound := map[string]error{}
		_, notFound["update under another pipeline"] = svc.UpdatePipelineSchedule(ctx, "p2", sc.ID, SchedulePatch{Enabled: &on})
		notFound["delete under another pipeline"] = svc.DeletePipelineSchedule(ctx, "p2", sc.ID)
		_, notFound["update of a job schedule"] = svc.UpdatePipelineSchedule(ctx, "p1", job.ID, SchedulePatch{Enabled: &on})
		notFound["delete of a job schedule"] = svc.DeletePipelineSchedule(ctx, "p1", job.ID)
		_, notFound["update as a job schedule"] = svc.UpdateSchedule(ctx, Example, sc.ID, SchedulePatch{Enabled: &on})
		notFound["delete as a job schedule"] = svc.DeleteSchedule(ctx, Example, sc.ID)
		_, notFound["update of a bad id"] = svc.UpdatePipelineSchedule(ctx, "p1", "nope", SchedulePatch{Enabled: &on})
		for name, err := range notFound {
			if !errors.Is(err, ErrScheduleNotFound) {
				t.Errorf("%s: %v, want ErrScheduleNotFound", name, err)
			}
		}
		if got, _ := svc.PipelineSchedules(ctx, "p1"); len(got) != 1 {
			t.Errorf("schedules of p1 = %+v; want it untouched", got)
		}
	})
}

func TestPipelineScheduleValidation(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		var verr *ValidationError
		if _, err := svc.AddPipelineSchedule(ctx, "p1", ScheduleInput{Cron: "* * * * * *"}); !errors.As(err, &verr) || verr.Field != "cron" {
			t.Errorf("add with a bad cron: %v", err)
		}
		sc := addPipelineSchedule(t, svc, "p1")
		bad := "not a cron"
		if _, err := svc.UpdatePipelineSchedule(ctx, "p1", sc.ID, SchedulePatch{Cron: &bad}); !errors.As(err, &verr) || verr.Field != "cron" {
			t.Errorf("update to a bad cron: %v", err)
		}
		if _, err := svc.AddPipelineSchedule(ctx, " ", ScheduleInput{Cron: "0 3 * * *"}); !errors.As(err, &verr) || verr.Field != "pipeline" {
			t.Errorf("add without a pipeline: %v", err)
		}
	})
}

func TestPipelineScheduleLimit(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		for range MaxSchedulesPerPipeline {
			addPipelineSchedule(t, svc, "p1")
		}
		if _, err := svc.AddPipelineSchedule(ctx, "p1", ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrTooManySchedules) {
			t.Errorf("one schedule too many: %v, want ErrTooManySchedules", err)
		}
		// the cap is per pipeline, and apart from the jobs'
		addPipelineSchedule(t, svc, "p2")
		if _, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"}); err != nil {
			t.Errorf("a job schedule: %v", err)
		}
	})
}

func TestDeletePipelineSchedules(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		addPipelineSchedule(t, svc, "p1")
		addPipelineSchedule(t, svc, "p1")
		kept := addPipelineSchedule(t, svc, "p2")
		job, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"})
		if err != nil {
			t.Fatal(err)
		}

		if err := svc.DeletePipelineSchedules(ctx, "p1"); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.PipelineSchedules(ctx, "p1"); err != nil || len(got) != 0 {
			t.Errorf("schedules of p1 = %+v, %v; want none", got, err)
		}
		if got, _ := svc.PipelineSchedules(ctx, "p2"); len(got) != 1 || got[0].ID != kept.ID {
			t.Errorf("schedules of p2 = %+v", got)
		}
		if jobs, _ := svc.Jobs(ctx); len(jobs[0].Schedules) != 1 || jobs[0].Schedules[0].ID != job.ID {
			t.Errorf("job schedules = %+v", jobs[0].Schedules)
		}
		if err := svc.DeletePipelineSchedules(ctx, "p1"); err != nil {
			t.Errorf("delete with none left: %v", err)
		}
	})
}

func TestPipelineScheduleFireOfAMissingPipelineFails(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{fail: errors.New("pipeline not found")}})
		sc := addPipelineSchedule(t, svc, "gone")

		first := fireSchedule(t, svc, sc.ID)
		waitRun(t, svc, first, hasStatus("failed"))
		lines, err := svc.Log(ctx, first, 0)
		if err != nil || !strings.Contains(logText(lines), "pipeline not found") {
			t.Errorf("the log must say why the run failed: %v, %v", logText(lines), err)
		}
		// the failure ends that run only: the next fire queues a new one
		next := fireSchedule(t, svc, sc.ID)
		if next == first {
			t.Fatal("a fire after a failed run must queue a new run")
		}
		waitRun(t, svc, next, hasStatus("failed"))
	})
}

func TestScheduledPipelines(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		svc := newService(t, db, Cfg{Pipelines: &fakePipelines{}})
		if got, err := svc.ScheduledPipelines(ctx); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("no schedules: %#v, %v", got, err)
		}
		addPipelineSchedule(t, svc, "p2")
		addPipelineSchedule(t, svc, "p1")
		addPipelineSchedule(t, svc, "p2")
		if _, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"}); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.ScheduledPipelines(ctx); err != nil || !slices.Equal(got, []string{"p1", "p2"}) {
			t.Errorf("scheduled pipelines = %v, %v; want p1, p2 once each", got, err)
		}
	})
}
