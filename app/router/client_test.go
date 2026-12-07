package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AndresBott/videoconv/libs/client"
)

// TestClientAgainstRouter runs libs/client against the real router: the two
// share no types, so this is where a drift between them shows up.
func TestClientAgainstRouter(t *testing.T) {
	deps := newDeps(t)
	r := newTestRouter(t, deps, false)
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
	testPipelinesClient(ctx, t, c, videoFolder(t))
	testListPropertyClient(ctx, t, c)
	testErrorOutputClient(ctx, t, c)
	testFoldersClient(ctx, t, c, deps.filesRoot)
}

// testListPropertyClient reads load folder's optional extensions input from
// the catalogue and sets the default of a list property wired into it through
// the client: a pick of the options is stored, an empty pick refused.
func testListPropertyClient(ctx context.Context, t *testing.T, c *client.Client) {
	t.Helper()
	types, err := c.PipelineNodeTypes(ctx)
	if err != nil {
		t.Fatalf("node types: %v", err)
	}
	optional := map[string]bool{}
	for _, nt := range types {
		if nt.ID == "mock.load_folder" {
			for _, p := range nt.Inputs {
				optional[p.Name] = p.Optional
			}
		}
	}
	if !optional["extensions"] || optional["folder"] {
		t.Errorf("load folder inputs optional: got %v, want extensions only", optional)
	}

	graph := &client.Graph{Version: 1,
		Nodes: []client.GraphNode{
			{ID: "in", Type: "property", Settings: map[string]any{"name": "in", "type": "path"}},
			{ID: "exts", Type: "property", Settings: map[string]any{"name": "exts", "type": "list", "options": []string{"mkv", "mp4"}}},
			{ID: "load", Type: "mock.load_folder", Settings: map[string]any{"extensions": []string{"mp4"}}},
			{ID: "save", Type: "mock.save_folder", Inputs: map[string]any{"folder": "/out"}},
		},
		Edges: []client.GraphEdge{
			{ID: "e1", From: client.PortRef{Node: "in", Port: "value"}, To: client.PortRef{Node: "load", Port: "folder"}},
			{ID: "e2", From: client.PortRef{Node: "exts", Port: "value"}, To: client.PortRef{Node: "load", Port: "extensions"}},
			{ID: "e3", From: client.PortRef{Node: "load", Port: "files"}, To: client.PortRef{Node: "save", Port: "in"}},
		}}
	p, err := c.CreatePipeline(ctx, client.PipelineInput{Name: "List property", Graph: graph})
	if err != nil || !p.Valid {
		t.Fatalf("create: got %+v, %v; want a valid pipeline", p, err)
	}
	if err := c.SetPipelineDefaults(ctx, p.ID, map[string]any{"exts": []string{"mkv"}}); err != nil {
		t.Errorf("set a list default: %v", err)
	}
	got, err := c.Pipeline(ctx, p.ID)
	if def, _ := got.Graph.Nodes[1].Settings["default"].([]any); err != nil || len(def) != 1 || def[0] != "mkv" {
		t.Errorf("list default not stored: got %+v, %v", got.Graph.Nodes[1].Settings, err)
	}
	if err := c.SetPipelineDefaults(ctx, p.ID, map[string]any{"exts": []string{}}); !errors.Is(err, client.ErrValidation) {
		t.Errorf("empty list default: got %v, want ErrValidation", err)
	}
	if err := c.DeletePipeline(ctx, p.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// testErrorOutputClient reads load folder's error output failed from the
// catalogue, then previews a pipeline that wires it over a folder holding a file
// the fake prober fails, and reads that failure as handled, through the client.
func testErrorOutputClient(ctx context.Context, t *testing.T, c *client.Client) {
	t.Helper()
	types, err := c.PipelineNodeTypes(ctx)
	if err != nil {
		t.Fatalf("node types: %v", err)
	}
	var outputs []string
	for _, nt := range types {
		if nt.ID == "mock.load_folder" {
			for _, p := range nt.Outputs {
				outputs = append(outputs, fmt.Sprintf("%s:%v", p.Name, p.Error))
			}
		}
	}
	if want := []string{"files:false", "failed:true"}; !slices.Equal(outputs, want) {
		t.Errorf("load folder outputs: got %v, want %v", outputs, want)
	}

	var in client.PipelineInput
	if err := json.Unmarshal([]byte(failedWiredPipeline), &in); err != nil {
		t.Fatal(err)
	}
	p, err := c.CreatePipeline(ctx, in)
	if err != nil || !p.Valid {
		t.Fatalf("create: got %+v, %v; want a valid pipeline", p, err)
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "broken.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	run, _, err := c.PreviewPipeline(ctx, p.ID, map[string]any{"in": folder})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	waitClientRun(ctx, t, c, run.ID, "complete")
	pv, err := c.PipelinePreview(ctx, p.ID, run.ID)
	if err != nil || len(pv.Errors) != 1 || !pv.Errors[0].Handled {
		t.Errorf("preview errors: got %+v, %v; want one handled failure", pv.Errors, err)
	}
	if err := c.DeletePipeline(ctx, p.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// waitClientRun polls the run through the client until it has the status.
func waitClientRun(ctx context.Context, t *testing.T, c *client.Client, id, status string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := c.JobRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == status {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not end %s: %+v", status, got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// testFoldersClient lists the roots, a folder with its hidden one, and the
// refusals, through the client.
func testFoldersClient(ctx context.Context, t *testing.T, c *client.Client, root string) {
	t.Helper()
	roots, err := c.Directories(ctx, "", false)
	if err != nil || len(roots.Entries) != 1 || roots.Entries[0].Path != root {
		t.Fatalf("roots: got %+v, %v; want %q", roots, err, root)
	}
	videos := filepath.Join(root, "videos")
	l, err := c.Directories(ctx, videos, true)
	if err != nil || l.Parent != root || len(l.Entries) != 3 || l.Entries[0].Name != ".hidden" {
		t.Errorf("videos: got %+v, %v", l, err)
	}
	if _, err := c.Directories(ctx, filepath.Join(videos, "nope"), false); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("missing folder: got %v, want ErrNotFound", err)
	}
	if _, err := c.Directories(ctx, filepath.Dir(root), false); !errors.Is(err, client.ErrValidation) {
		t.Errorf("outside the roots: got %v, want ErrValidation", err)
	}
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

// testPipelinesClient drives every pipelines operation of the client; runs
// and previews load the videos of folder.
func testPipelinesClient(ctx context.Context, t *testing.T, c *client.Client, folder string) {
	t.Helper()
	types, err := c.PipelineNodeTypes(ctx)
	if err != nil || len(types) != 5 {
		t.Fatalf("node types: got %d, %v; want 5", len(types), err)
	}
	p, err := c.CreatePipeline(ctx, client.PipelineInput{Name: "Client pipeline"})
	if err != nil || p.ID == "" || p.Valid || len(p.Problems) == 0 {
		t.Fatalf("create draft: got %+v, %v; want an invalid pipeline", p, err)
	}
	list, err := c.Pipelines(ctx)
	if err != nil || len(list) != 1 || list[0].ID != p.ID || list[0].Valid || list[0].NodeCount != 0 {
		t.Errorf("pipelines: got %+v, %v", list, err)
	}

	node := func(id, typ string, settings, inputs map[string]any) client.GraphNode {
		return client.GraphNode{ID: id, Type: typ, Settings: settings, Inputs: inputs}
	}
	edge := func(id, from, fromPort, to, toPort string) client.GraphEdge {
		return client.GraphEdge{ID: id, From: client.PortRef{Node: from, Port: fromPort}, To: client.PortRef{Node: to, Port: toPort}}
	}
	graph := &client.Graph{Version: 1,
		Nodes: []client.GraphNode{
			node("in", "property", map[string]any{"name": "in", "type": "path"}, map[string]any{}),
			node("load", "mock.load_folder", map[string]any{"extensions": []any{"mkv", "mp4"}}, map[string]any{}),
			node("box", "mock.container", map[string]any{}, map[string]any{}),
			node("save", "mock.save_folder", map[string]any{}, map[string]any{"folder": "/out"}),
		},
		Edges: []client.GraphEdge{
			edge("e1", "in", "value", "load", "folder"),
			edge("e2", "load", "files", "box", "in"),
			edge("e3", "box", "out", "save", "in"),
		}}
	v, err := c.ValidatePipelineGraph(ctx, *graph)
	if err != nil || !v.Valid || v.Problems == nil || len(v.Problems) != 0 {
		t.Errorf("validate graph: got %+v, %v; want valid with no problems", v, err)
	}
	if v, err := c.ValidatePipelineGraph(ctx, client.Graph{Version: 1}); err != nil || v.Valid || len(v.Problems) == 0 {
		t.Errorf("validate empty graph: got %+v, %v; want problems", v, err)
	}
	if _, err := c.ValidatePipelineGraph(ctx, client.Graph{Version: 2}); !errors.Is(err, client.ErrValidation) {
		t.Errorf("validate graph version 2: got %v, want ErrValidation", err)
	}
	put, err := c.UpdatePipeline(ctx, p.ID, client.PipelineInput{Name: "Client pipeline", Graph: graph})
	if err != nil || !put.Valid || len(put.Problems) != 0 || len(put.Graph.Nodes) != 4 {
		t.Fatalf("update pipeline: got %+v, %v; want a valid pipeline", put, err)
	}
	if got, err := c.Pipeline(ctx, p.ID); err != nil || !got.Valid || got.Graph.Edges[2].To.Node != "save" ||
		got.Graph.Nodes[3].Inputs["folder"] != "/out" {
		t.Errorf("get pipeline: got %+v, %v", got, err)
	}
	if err := c.SetPipelineDefaults(ctx, p.ID, map[string]any{"in": "/defaults"}); err != nil {
		t.Errorf("set defaults: %v", err)
	}
	if got, err := c.Pipeline(ctx, p.ID); err != nil || got.Graph.Nodes[0].Settings["default"] != "/defaults" {
		t.Errorf("default not stored: got %+v, %v", got, err)
	}
	if err := c.SetPipelineDefaults(ctx, p.ID, map[string]any{"in": 1}); !errors.Is(err, client.ErrValidation) {
		t.Errorf("default of the wrong type: got %v, want ErrValidation", err)
	}
	if err := c.SetPipelineDefaults(ctx, "missing", nil); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("defaults of a missing pipeline: got %v, want ErrNotFound", err)
	}
	run, reused, err := c.RunPipeline(ctx, p.ID, map[string]any{"in": folder})
	if err != nil || reused || run.PipelineID != p.ID {
		t.Errorf("run pipeline: got %+v reused %v, %v", run, reused, err)
	}
	if runs, err := c.PipelineRuns(ctx, p.ID); err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Errorf("pipeline runs: got %+v, %v", runs, err)
	}
	never, err := c.CreatePipeline(ctx, client.PipelineInput{Name: "Never run"})
	if err != nil {
		t.Fatal(err)
	}
	// the example job's runs (testJobsClient) belong to no pipeline
	list, err = c.Pipelines(ctx)
	if err != nil || len(list) != 2 || list[0].ID != p.ID || list[0].LastRun == nil || list[0].LastRun.ID != run.ID ||
		list[1].ID != never.ID || list[1].LastRun != nil {
		t.Errorf("pipelines with last run: got %+v, %v", list, err)
	}
	if got, err := c.Pipeline(ctx, p.ID); err != nil || got.LastRun == nil || got.LastRun.ID != run.ID {
		t.Errorf("pipeline last run: got %+v, %v", got, err)
	}
	if got, err := c.Pipeline(ctx, never.ID); err != nil || got.LastRun != nil {
		t.Errorf("never-run pipeline: got %+v, %v", got, err)
	}
	if _, err := c.PipelineRuns(ctx, "missing"); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("runs of a missing pipeline: got %v, want ErrNotFound", err)
	}
	if _, err := c.UpdatePipeline(ctx, p.ID, client.PipelineInput{Name: "x", Graph: &client.Graph{Version: 2}}); !errors.Is(err, client.ErrValidation) {
		t.Errorf("graph version 2: got %v, want ErrValidation", err)
	}
	testPipelineSchedulesClient(ctx, t, c, p.ID, never.ID)
	testPipelinePreviewsClient(ctx, t, c, folder, p.ID, never.ID, run.ID)
	if err := c.DeletePipeline(ctx, p.ID); err != nil {
		t.Errorf("delete pipeline: %v", err)
	}
	if _, err := c.Pipeline(ctx, p.ID); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("deleted pipeline: got %v, want ErrNotFound", err)
	}
}

// testPipelineSchedulesClient drives the schedule operations of a pipeline
// through the client; the pipelines exist and have no schedules yet.
func testPipelineSchedulesClient(ctx context.Context, t *testing.T, c *client.Client, id, other string) {
	t.Helper()
	off, on := false, true
	sched, err := c.CreatePipelineSchedule(ctx, id, client.JobScheduleInput{Cron: "0 3 * * *", Enabled: &off})
	if err != nil || sched.ID == "" || sched.Enabled || sched.Cron != "0 0 3 * * *" {
		t.Fatalf("create pipeline schedule: got %+v, %v", sched, err)
	}
	if _, err := c.CreatePipelineSchedule(ctx, id, client.JobScheduleInput{Cron: "bad"}); !errors.Is(err, client.ErrValidation) {
		t.Errorf("bad cron: got %v, want ErrValidation", err)
	}
	if _, err := c.CreatePipelineSchedule(ctx, "missing", client.JobScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("schedule of a missing pipeline: got %v, want ErrNotFound", err)
	}
	resumed, err := c.UpdatePipelineSchedule(ctx, id, sched.ID, client.JobSchedulePatch{Enabled: &on})
	if err != nil || !resumed.Enabled || resumed.NextRunAt == nil {
		t.Errorf("resume pipeline schedule: got %+v, %v", resumed, err)
	}
	if _, err := c.UpdatePipelineSchedule(ctx, other, sched.ID, client.JobSchedulePatch{Enabled: &on}); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("schedule under another pipeline: got %v, want ErrNotFound", err)
	}
	if list, err := c.PipelineSchedules(ctx, id); err != nil || len(list) != 1 || list[0].ID != sched.ID {
		t.Errorf("pipeline schedules: got %+v, %v", list, err)
	}
	if list, err := c.PipelineSchedules(ctx, other); err != nil || len(list) != 0 {
		t.Errorf("schedules of the other pipeline: got %+v, %v; want none", list, err)
	}
	if err := c.DeletePipelineSchedule(ctx, id, sched.ID); err != nil {
		t.Errorf("delete pipeline schedule: %v", err)
	}
	if err := c.DeletePipelineSchedule(ctx, id, sched.ID); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("delete twice: got %v, want ErrNotFound", err)
	}
}

// testPipelinePreviewsClient previews the valid pipeline id on folder through
// the client and reads the result once the run ended; other is an invalid
// pipeline and lastRun the latest real run of id, which a preview leaves alone.
func testPipelinePreviewsClient(ctx context.Context, t *testing.T, c *client.Client, folder, id, other, lastRun string) {
	t.Helper()
	run, reused, err := c.PreviewPipeline(ctx, id, map[string]any{"in": folder})
	if err != nil || reused || run.Job != "pipeline-preview" || run.PipelineID != id {
		t.Fatalf("preview pipeline: got %+v reused %v, %v", run, reused, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := c.JobRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == "complete" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("preview did not complete: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
	pv, err := c.PipelinePreview(ctx, id, run.ID)
	if err != nil || pv.RunID != run.ID || pv.Status != "complete" || len(pv.Inputs) == 0 ||
		len(pv.Outputs) != len(pv.Inputs) || pv.Outputs[0].Source == "" || len(pv.Inputs[0].Media.Tracks) == 0 {
		t.Errorf("preview: got %+v, %v", pv, err)
	}
	if _, err := c.PipelinePreview(ctx, other, run.ID); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("preview under another pipeline: got %v, want ErrNotFound", err)
	}
	if _, _, err := c.PreviewPipeline(ctx, other, nil); !errors.Is(err, client.ErrValidation) {
		t.Errorf("preview of an invalid pipeline: got %v, want ErrValidation", err)
	}
	if _, _, err := c.PreviewPipeline(ctx, "missing", nil); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("preview of a missing pipeline: got %v, want ErrNotFound", err)
	}
	if got, err := c.Pipeline(ctx, id); err != nil || got.LastRun == nil || got.LastRun.ID != lastRun {
		t.Errorf("a preview became the last run: got %+v, %v", got.LastRun, err)
	}
	// but the pipeline's runs list it, newest first, told apart by its job
	if runs, err := c.PipelineRuns(ctx, id); err != nil || len(runs) == 0 || runs[0].ID != run.ID ||
		runs[0].Job != "pipeline-preview" {
		t.Errorf("pipeline runs: got %+v, %v", runs, err)
	}
}
