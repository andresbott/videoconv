package router

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AndresBott/videoconv/libs/client"
)

// TestClientAgainstRouter runs libs/client against the real router: the two
// share no types, so this is where a drift between them shows up.
func TestClientAgainstRouter(t *testing.T) {
	r := newTestRouter(t, newDeps(t), false)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	ctx := context.Background()

	c, err := client.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Info(ctx); err != nil {
		t.Fatalf("info: %v", err)
	}
	testJobsClient(ctx, t, c)
	testProfilesClient(ctx, t, c)
}

// testJobsClient drives every jobs operation of the client; the run is held
// running (holdUntilStopped) until it is canceled.
func testJobsClient(ctx context.Context, t *testing.T, c *client.Client) {
	t.Helper()
	list, err := c.Jobs(ctx)
	if err != nil || len(list) == 0 || list[0].Name != "example" || list[0].Schedules == nil {
		t.Fatalf("jobs: got %+v, %v", list, err)
	}
	run, reused, err := c.RunJob(ctx, "example")
	if err != nil || reused || run.ID == "" {
		t.Fatalf("run job: got %+v reused %v, %v", run, reused, err)
	}
	again, reused, err := c.RunJob(ctx, "example")
	if err != nil || !reused || again.ID != run.ID {
		t.Errorf("run job again: got %+v reused %v, %v; want the first run", again, reused, err)
	}
	if _, _, err := c.RunJob(ctx, "nope"); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("run a missing job: got %v, want ErrNotFound", err)
	}
	runs, err := c.JobRuns(ctx)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Errorf("runs: got %+v, %v", runs, err)
	}
	if _, err := c.JobRun(ctx, "00000000-0000-0000-0000-000000000001"); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("an unknown run: got %v, want ErrNotFound", err)
	}
	if err := c.CancelJobRun(ctx, run.ID); err != nil {
		t.Errorf("cancel: %v", err)
	}
	if ended, err := c.JobRun(ctx, run.ID); err != nil || ended.Status != "canceled" || ended.EndedAt == nil {
		t.Errorf("canceled run: got %+v, %v", ended, err)
	}
	if text, err := c.JobRunLog(ctx, run.ID, 0); err != nil || text == "" {
		t.Errorf("log: got %q, %v", text, err)
	}
	if text, err := c.JobRunLog(ctx, run.ID, 1); err != nil || strings.Count(text, "\n") != 1 {
		t.Errorf("log tail 1: got %q, %v", text, err)
	}

	off := false
	sched, err := c.CreateJobSchedule(ctx, "example", client.JobScheduleInput{Cron: "0 3 * * *", Enabled: &off})
	if err != nil || sched.Cron != "0 0 3 * * *" || sched.Enabled || sched.NextRunAt != nil {
		t.Fatalf("create schedule: got %+v, %v", sched, err)
	}
	if _, err := c.CreateJobSchedule(ctx, "example", client.JobScheduleInput{Cron: "bad"}); !errors.Is(err, client.ErrValidation) {
		t.Errorf("a bad cron: got %v, want ErrValidation", err)
	}
	on := true
	resumed, err := c.UpdateJobSchedule(ctx, "example", sched.ID, client.JobSchedulePatch{Enabled: &on})
	if err != nil || !resumed.Enabled || resumed.NextRunAt == nil {
		t.Errorf("resume schedule: got %+v, %v", resumed, err)
	}
	if err := c.DeleteJobSchedule(ctx, "example", sched.ID); err != nil {
		t.Errorf("delete schedule: %v", err)
	}
}

// testProfilesClient drives every profiles operation of the client.
func testProfilesClient(ctx context.Context, t *testing.T, c *client.Client) {
	t.Helper()
	list, err := c.Profiles(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "H.265 NVENC" || list[1].Name != "H.265 VAAPI" {
		t.Fatalf("profiles: got %+v, %v", list, err)
	}
	br := int64(2000000)
	in := client.ProfileInput{Name: "Client", VideoCodec: "h265", Encoder: "vaapi", Container: "mkv",
		QualityMode: "fixed_bitrate", Bitrate: &br, CopySubtitles: true}
	p, err := c.CreateProfile(ctx, in)
	if err != nil || p.ID == "" || p.H265Profile != "auto" {
		t.Fatalf("create profile: got %+v, %v", p, err)
	}
	if got, err := c.Profile(ctx, p.ID); err != nil || got.Bitrate == nil || *got.Bitrate != br {
		t.Errorf("get profile: got %+v, %v", got, err)
	}
	in.Container, in.CopySubtitles = "mp4", false
	if got, err := c.UpdateProfile(ctx, p.ID, in); err != nil || got.Container != "mp4" {
		t.Errorf("update profile: got %+v, %v", got, err)
	}
	in.CopySubtitles = true
	if _, err := c.UpdateProfile(ctx, p.ID, in); !errors.Is(err, client.ErrValidation) {
		t.Errorf("mp4 with subtitles: got %v, want ErrValidation", err)
	}
	if err := c.DeleteProfile(ctx, p.ID); err != nil {
		t.Errorf("delete profile: %v", err)
	}
	if _, err := c.Profile(ctx, p.ID); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("deleted profile: got %v, want ErrNotFound", err)
	}
}
