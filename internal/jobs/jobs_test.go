package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-bumbu/tempo"
	"github.com/go-bumbu/testdbs"
	"gorm.io/gorm"
)

// TestMain prepares the databases every test runs against: SQLite always, and
// Postgres (in a container, needs docker) with TESTDBS_ALL=1.
func TestMain(m *testing.M) {
	testdbs.InitCustomDbs(
		[]testdbs.TargetDb{&testdbs.SqliteNoCgo{}},
		[]testdbs.TargetDb{testdbs.NewPostgres("")},
	)
	code := m.Run()
	if err := testdbs.Clean(); err != nil {
		fmt.Fprintf(os.Stderr, "clean test dbs: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// forEachDB runs fn once per test database, each with a fresh database of its own.
func forEachDB(t *testing.T, fn func(t *testing.T, db *gorm.DB)) {
	t.Helper()
	for _, target := range testdbs.DBs() {
		t.Run(target.DbType(), func(t *testing.T) {
			fn(t, target.ConnDbName(t.Name()))
		})
	}
}

// recorder records every step the example job handed to ExampleStep.
type recorder struct {
	mu    sync.Mutex
	steps []int
}

func (r *recorder) step(_ context.Context, i int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps = append(r.steps, i)
	return nil
}

func (r *recorder) got() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.steps)
}

// blockingStep holds every step until release is closed or the run is stopped.
func blockingStep(release <-chan struct{}) func(context.Context, int) error {
	return func(ctx context.Context, _ int) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
}

// newService builds and starts a Service on db, logging to a temp dir, and
// shuts it down when the test ends.
func newService(t *testing.T, db *gorm.DB, cfg Cfg) *Service {
	t.Helper()
	if cfg.LogDir == "" {
		cfg.LogDir = t.TempDir()
	}
	svc, err := New(db, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { shutDown(t, svc) })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return svc
}

func shutDown(t *testing.T, svc *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := svc.ShutDown(ctx); err != nil {
		t.Errorf("ShutDown: %v", err)
	}
}

// waitRun polls the run until cond holds; runs are asynchronous.
func waitRun(t *testing.T, svc *Service, id string, cond func(Run) bool) Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		r, err := svc.Run(context.Background(), id)
		if err != nil {
			t.Fatalf("run %s: %v", id, err)
		}
		if cond(r) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s: condition not met, last seen %+v", id, r)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func hasStatus(want string) func(Run) bool {
	return func(r Run) bool { return r.Status == want }
}

func trigger(t *testing.T, svc *Service) (Run, bool) {
	t.Helper()
	r, reused, err := svc.Trigger(context.Background(), Example)
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	return r, reused
}

func TestExampleJobRunsAllSteps(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		rec := &recorder{}
		svc := newService(t, db, Cfg{ExampleStep: rec.step})

		run, reused := trigger(t, svc)
		if reused || run.Job != Example || run.ID == "" || run.QueuedAt.IsZero() {
			t.Fatalf("got %+v, reused %v; want a new queued run", run, reused)
		}
		done := waitRun(t, svc, run.ID, hasStatus("complete"))

		if got, want := rec.got(), []int{0, 1, 2, 3, 4}; !slices.Equal(got, want) {
			t.Errorf("steps %v, want %v", got, want)
		}
		if done.StartedAt.IsZero() || done.EndedAt.IsZero() || done.Progress != nil {
			t.Errorf("a finished run: got %+v; want start and end times, no progress", done)
		}
		if done.QueuedAt.Location() != time.UTC {
			t.Errorf("times must be UTC, got %v", done.QueuedAt.Location())
		}

		lines, err := svc.Log(context.Background(), run.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		text := logText(lines)
		for _, want := range []string{"step 1 of 5", "step 5 of 5"} {
			if !strings.Contains(text, want) {
				t.Errorf("log lacks %q:\n%s", want, text)
			}
		}
	})
}

func logText(lines []LogLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Level + " " + l.Message + "\n")
	}
	return b.String()
}

func TestFailingStepFailsTheRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ExampleStep: func(_ context.Context, i int) error {
			if i == 2 {
				return errors.New("unreadable")
			}
			return nil
		}})
		run, _ := trigger(t, svc)
		waitRun(t, svc, run.ID, hasStatus("failed"))
		lines, err := svc.Log(context.Background(), run.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if text := logText(lines); !strings.Contains(text, "ERROR") || !strings.Contains(text, "step 3: unreadable") {
			t.Errorf("the log must say why the run failed:\n%s", text)
		}
	})
}

func TestLogTail(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ExampleStep: (&recorder{}).step})
		run, _ := trigger(t, svc)
		waitRun(t, svc, run.ID, hasStatus("complete"))
		all, err := svc.Log(context.Background(), run.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		last, err := svc.Log(context.Background(), run.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(all) < 2 || len(last) != 1 || last[0] != all[len(all)-1] {
			t.Errorf("tail 1: got %v of %v", last, all)
		}
	})
}

func TestRunsSurviveRestart(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		logDir := t.TempDir()
		svc := newService(t, db, Cfg{ExampleStep: (&recorder{}).step, LogDir: logDir})
		run, _ := trigger(t, svc)
		waitRun(t, svc, run.ID, hasStatus("complete"))
		shutDown(t, svc)

		restarted := newService(t, db, Cfg{LogDir: logDir})
		got, err := restarted.Run(context.Background(), run.ID)
		if err != nil || got.Status != "complete" {
			t.Fatalf("after a restart: got %+v, %v", got, err)
		}
		lines, err := restarted.Log(context.Background(), run.ID, 0)
		if err != nil || len(lines) == 0 {
			t.Errorf("the log must survive a restart: got %d lines, %v", len(lines), err)
		}
	})
}

func TestShutDownStopsARunningRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ExampleStep: blockingStep(release)})
		run, _ := trigger(t, svc)
		waitRun(t, svc, run.ID, hasStatus("running"))

		shutDown(t, svc)
		if got, err := svc.Run(context.Background(), run.ID); err != nil || got.Status != "canceled" {
			t.Errorf("after shutdown: got %+v, %v; want canceled", got, err)
		}
		if err := svc.ShutDown(context.Background()); err != nil {
			t.Errorf("a second ShutDown: %v", err)
		}
	})
}

func TestSchedules(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()

		created, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: " 0 3 * * * ", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		if created.Cron != "0 0 3 * * *" || !created.Enabled || created.NextRunAt.IsZero() || created.Job != Example {
			t.Errorf("created: got %+v; want the 6-field form, enabled, with a next run", created)
		}
		paused, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 0 4 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		if paused.Enabled || !paused.NextRunAt.IsZero() {
			t.Errorf("a disabled schedule: got %+v; want no next run", paused)
		}

		jobs, err := svc.Jobs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 1 || jobs[0].Name != Example || len(jobs[0].Schedules) != 2 ||
			jobs[0].Schedules[0].ID != created.ID {
			t.Fatalf("jobs: got %+v", jobs)
		}

		cron, on := "*/5 * * * *", true
		updated, err := svc.UpdateSchedule(ctx, Example, paused.ID, SchedulePatch{Cron: &cron, Enabled: &on})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Cron != "0 */5 * * * *" || !updated.Enabled || updated.CreatedAt != paused.CreatedAt {
			t.Errorf("updated: got %+v", updated)
		}
		off := false
		if kept, err := svc.UpdateSchedule(ctx, Example, paused.ID, SchedulePatch{Enabled: &off}); err != nil ||
			kept.Cron != "0 */5 * * * *" || kept.Enabled {
			t.Errorf("a patch of enabled only: got %+v, %v", kept, err)
		}

		if err := svc.DeleteSchedule(ctx, Example, created.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.DeleteSchedule(ctx, Example, created.ID); !errors.Is(err, ErrScheduleNotFound) {
			t.Errorf("delete twice: got %v, want ErrScheduleNotFound", err)
		}
	})
}

func TestScheduleValidation(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		for _, cron := range []string{"", "  ", "not a cron", "* * * * * *", "*/10 * * * * *", strings.Repeat("1", MaxCronLen+1)} {
			var verr *ValidationError
			if _, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: cron}); !errors.As(err, &verr) || verr.Field != "cron" {
				t.Errorf("create with cron %q: got %v, want a ValidationError on cron", cron, err)
			}
		}
		sc, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		bad := "* * * * * *"
		var verr *ValidationError
		if _, err := svc.UpdateSchedule(ctx, Example, sc.ID, SchedulePatch{Cron: &bad}); !errors.As(err, &verr) {
			t.Errorf("update to an every-second cron: got %v, want a ValidationError", err)
		}

		for range MaxSchedulesPerJob - 1 {
			if _, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrTooManySchedules) {
			t.Errorf("one schedule too many: got %v, want ErrTooManySchedules", err)
		}
	})
}

func TestTriggerCoalesces(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		svc := newService(t, db, Cfg{ExampleStep: blockingStep(release)})

		first, _ := trigger(t, svc)
		running := waitRun(t, svc, first.ID, func(r Run) bool {
			return r.Status == "running" && r.Progress != nil && r.Progress.Total == 5
		})
		if running.Progress.Done != 0 || running.Progress.Stage != "Working" {
			t.Errorf("progress: got %+v", running.Progress)
		}

		again, reused := trigger(t, svc)
		if !reused || again.ID != first.ID {
			t.Errorf("second trigger: got %s reused %v; want the running run %s", again.ID, reused, first.ID)
		}

		close(release)
		waitRun(t, svc, first.ID, hasStatus("complete"))
		if next, reused := trigger(t, svc); reused || next.ID == first.ID {
			t.Error("a trigger after the run ended must queue a new run")
		}
	})
}

func TestScheduleFiresCoalesce(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ExampleStep: blockingStep(release)})
		fire := fireEnqueuer{svc}

		id, reused, err := fire.AddRaw(Example, nil)
		if err != nil || reused {
			t.Fatalf("first fire: %v, reused %v", err, reused)
		}
		again, reused, err := fire.AddRaw(Example, nil)
		if err != nil || !reused || again != id {
			t.Errorf("second fire: got %s reused %v err %v; want the first run %s", again, reused, err, id)
		}
	})
}

func TestRunsListsNewestFirst(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ExampleStep: (&recorder{}).step})
		first, _ := trigger(t, svc)
		waitRun(t, svc, first.ID, hasStatus("complete"))
		second, _ := trigger(t, svc)
		waitRun(t, svc, second.ID, hasStatus("complete"))
		// a task of no job of the catalogue is not a run
		if _, _, err := svc.runner.AddRaw("not-a-job", nil); err != nil {
			t.Fatal(err)
		}

		runs, err := svc.Runs(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range runs {
			ids = append(ids, r.ID)
		}
		if want := []string{second.ID, first.ID}; !slices.Equal(ids, want) {
			t.Errorf("got %v, want %v", ids, want)
		}
	})
}

func TestCancel(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ExampleStep: blockingStep(release), Parallelism: 1})
		ctx := context.Background()

		running, _ := trigger(t, svc)
		waitRun(t, svc, running.ID, hasStatus("running"))
		// one worker, busy: a run queued past the per-job check waits
		waitingID, _, err := svc.runner.AddRaw(Example, nil)
		if err != nil {
			t.Fatal(err)
		}
		waiting := waitingID.String()

		if err := svc.Cancel(ctx, waiting); err != nil {
			t.Fatalf("cancel a waiting run: %v", err)
		}
		waitRun(t, svc, waiting, hasStatus("canceled"))

		if err := svc.Cancel(ctx, running.ID); err != nil {
			t.Fatalf("cancel a running run: %v", err)
		}
		r := waitRun(t, svc, running.ID, hasStatus("canceled"))
		if r.EndedAt.IsZero() {
			t.Error("a canceled run must have an end time")
		}
		if err := svc.Cancel(ctx, running.ID); err != nil {
			t.Errorf("cancel an ended run: got %v, want nil", err)
		}
	})
}

func TestQueueFull(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc, err := New(db, Cfg{LogDir: t.TempDir(), Parallelism: 1, QueueSize: 1})
		if err != nil {
			t.Fatal(err)
		}
		// a task that is no job of the catalogue holds the one worker, and a
		// second one fills the queue, so the per-job check finds no Example run
		release := make(chan struct{})
		svc.runner.RegisterRaw("blocker", func(ctx context.Context, _ *slog.Logger, _ tempo.Progress, _ []byte) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		})
		t.Cleanup(func() { close(release); shutDown(t, svc) })
		if err := svc.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		holder, _, err := svc.runner.AddRaw("blocker", nil)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			info, err := svc.runner.GetTask(holder)
			if err != nil {
				t.Fatal(err)
			}
			if info.Status == tempo.TaskStatusRunning {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the blocker never started: %+v", info)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if _, _, err := svc.runner.AddRaw("blocker", nil); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.Trigger(context.Background(), Example); !errors.Is(err, ErrQueueFull) {
			t.Errorf("got %v, want ErrQueueFull", err)
		}
	})
}

// TestUnknownRun checks ids that name no run, malformed ones included, are
// ErrRunNotFound on every run call.
func TestUnknownRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		filler, _, err := svc.runner.AddRaw("not-a-job", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"not-a-uuid", "00000000-0000-0000-0000-000000000001", filler.String()} {
			if _, err := svc.Run(ctx, id); !errors.Is(err, ErrRunNotFound) {
				t.Errorf("run %s: got %v, want ErrRunNotFound", id, err)
			}
			if err := svc.Cancel(ctx, id); !errors.Is(err, ErrRunNotFound) {
				t.Errorf("cancel %s: got %v, want ErrRunNotFound", id, err)
			}
			if _, err := svc.Log(ctx, id, 0); !errors.Is(err, ErrRunNotFound) {
				t.Errorf("log %s: got %v, want ErrRunNotFound", id, err)
			}
		}
		on := true
		for _, id := range []string{"not-a-uuid", "00000000-0000-0000-0000-000000000001"} {
			if _, err := svc.UpdateSchedule(ctx, Example, id, SchedulePatch{Enabled: &on}); !errors.Is(err, ErrScheduleNotFound) {
				t.Errorf("update schedule %s: got %v, want ErrScheduleNotFound", id, err)
			}
			if err := svc.DeleteSchedule(ctx, Example, id); !errors.Is(err, ErrScheduleNotFound) {
				t.Errorf("delete schedule %s: got %v, want ErrScheduleNotFound", id, err)
			}
		}
	})
}

func TestUnknownJob(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		on := true
		if _, _, err := svc.Trigger(ctx, "nope"); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("trigger: got %v", err)
		}
		if _, err := svc.CreateSchedule(ctx, "nope", ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("create schedule: got %v", err)
		}
		if _, err := svc.UpdateSchedule(ctx, "nope", "x", SchedulePatch{Enabled: &on}); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("update schedule: got %v", err)
		}
		if err := svc.DeleteSchedule(ctx, "nope", "x"); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("delete schedule: got %v", err)
		}
		// a schedule of one job is not found under another name
		sc, err := svc.CreateSchedule(ctx, Example, ScheduleInput{Cron: "0 3 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		svc.defs = append(svc.defs, definition{name: "other"})
		if err := svc.DeleteSchedule(ctx, "other", sc.ID); !errors.Is(err, ErrScheduleNotFound) {
			t.Errorf("delete under another job: got %v, want ErrScheduleNotFound", err)
		}
	})
}

func TestNewRequiresItsDependencies(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		for name, tc := range map[string]struct {
			db  *gorm.DB
			cfg Cfg
		}{
			"db":     {cfg: Cfg{LogDir: t.TempDir()}},
			"logDir": {db: db, cfg: Cfg{}},
		} {
			if _, err := New(tc.db, tc.cfg); err == nil {
				t.Errorf("without %s: want an error", name)
			}
		}
		// a ShutDown without Start does nothing
		svc, err := New(db, Cfg{LogDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.ShutDown(context.Background()); err != nil {
			t.Errorf("ShutDown without Start: %v", err)
		}
	})
}

func TestExampleStepStub(t *testing.T) {
	if err := exampleStepStub(context.Background(), 0); err != nil {
		t.Errorf("stub: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := exampleStepStub(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("stub on a canceled context: got %v", err)
	}
}
