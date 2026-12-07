package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const pipelineJSON = `{"id":"pl1","name":"Main","description":"d","valid":false,` +
	`"problems":[{"pointer":"/graph","detail":"no source"}],` +
	`"graph":{"version":1,"nodes":[{"id":"n1","type":"mock.reencode","position":{"x":1.5,"y":2},` +
	`"settings":{"quality":"low"},"inputs":{}}],` +
	`"edges":[{"id":"e1","from":{"node":"n1","port":"out"},"to":{"node":"n2","port":"in"}}]},` +
	`"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z",` +
	`"lastRun":{"id":"r1","status":"failed","endedAt":"2026-01-02T03:05:00Z"}}`

const nodeTypesJSON = `{"items":[{"id":"mock.reencode","label":"Re-encode","category":"Video","role":"transform",` +
	`"inputs":[{"name":"in","label":"In","type":"file","stream":true}],` +
	`"outputs":[{"name":"out","label":"Out","type":"video","stream":true}],` +
	`"settings":[{"name":"quality","label":"Quality","kind":"select","options":["high","low"],` +
	`"optionLabels":{"high":"High","low":"Low"},"help":"How hard to try.","default":"high","required":false},` +
	`{"name":"n","label":"N","kind":"number","default":5,"required":true,"min":1,"max":10,"integer":true,` +
	`"showWhen":{"setting":"mode","values":["x"]}}]},` +
	`{"id":"mock.load_folder","label":"Load videos from folder","category":"Sources","role":"source",` +
	`"inputs":[{"name":"extensions","label":"Extensions","type":"list","stream":false,"optional":true},` +
	`{"name":"folder","label":"Folder","type":"path","stream":false}],` +
	`"outputs":[{"name":"files","label":"Files","type":"file","stream":true}],` +
	`"settings":[{"name":"extensions","label":"Extensions","kind":"multiSelect","options":["mkv","mp4"],"default":["mkv","mp4"],"required":true}]},` +
	`{"id":"mock.container","label":"Container","category":"Video","role":"transform",` +
	`"inputs":[{"name":"video","label":"Video","type":"video","stream":true,"repeat":true},` +
	`{"name":"audio","label":"Audio","type":"audio","stream":true,"repeat":true,"optional":true}],` +
	`"outputs":[{"name":"out","label":"Out","type":"file","stream":true}],"settings":[]}]}`

// pipelinesServer answers the pipelines paths with canned responses and
// records the last request body.
func pipelinesServer(t *testing.T, body *string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*body = string(b)
		switch r.Method + " " + r.URL.EscapedPath() {
		case "GET /api/v0/pipelines":
			writeJSON(w, http.StatusOK, `{"items":[{"id":"pl1","name":"Main","description":"d","nodeCount":3,"valid":true,"updatedAt":"2026-01-02T03:04:05Z",`+
				`"lastRun":{"id":"r1","status":"running"}},`+
				`{"id":"pl2","name":"Never","description":"","nodeCount":0,"valid":false,"updatedAt":"2026-01-02T03:04:05Z"}]}`)
		case "GET /api/v0/pipelines/pl1", "PUT /api/v0/pipelines/pl1":
			writeJSON(w, http.StatusOK, pipelineJSON)
		case "POST /api/v0/pipelines":
			if strings.Contains(*body, `"name":""`) {
				writeProblem(w, http.StatusUnprocessableEntity, "validation_error", "invalid pipeline")
				return
			}
			writeJSON(w, http.StatusCreated, pipelineJSON)
		case "DELETE /api/v0/pipelines/pl1":
			w.WriteHeader(http.StatusNoContent)
		case "GET /api/v0/pipelines/a%2Fb":
			writeProblem(w, http.StatusNotFound, "not_found", "pipeline a/b not found")
		case "POST /api/v0/pipelines/pl1/runs":
			writeJSON(w, http.StatusAccepted, `{"id":"r1","job":"pipeline","pipelineId":"pl1","status":"waiting","queuedAt":"2026-01-02T03:04:05Z"}`)
		case "POST /api/v0/pipelines/busy/runs":
			writeJSON(w, http.StatusOK, `{"id":"r0","job":"pipeline","pipelineId":"busy","status":"running","queuedAt":"2026-01-02T03:04:05Z"}`)
		case "GET /api/v0/pipelines/pl1/runs":
			writeJSON(w, http.StatusOK, `{"items":[{"id":"r1","job":"pipeline","pipelineId":"pl1","status":"complete","queuedAt":"2026-01-02T03:04:05Z"}]}`)
		case "POST /api/v0/pipelines/pl1/previews":
			writeJSON(w, http.StatusAccepted, `{"id":"v1","job":"pipeline-preview","pipelineId":"pl1","status":"waiting","queuedAt":"2026-01-02T03:04:05Z"}`)
		case "POST /api/v0/pipelines/busy/previews":
			writeJSON(w, http.StatusOK, `{"id":"v0","job":"pipeline-preview","pipelineId":"busy","status":"running","queuedAt":"2026-01-02T03:04:05Z"}`)
		case "GET /api/v0/pipelines/pl1/previews/v1":
			writeJSON(w, http.StatusOK, previewJSON)
		case "GET /api/v0/pipelines/pl1/previews/a%2Fb":
			writeProblem(w, http.StatusNotFound, "not_found", "preview a/b of pipeline pl1 not found")
		case "GET /api/v0/pipelines/gone/runs":
			writeProblem(w, http.StatusNotFound, "not_found", "pipeline gone not found")
		case "PATCH /api/v0/pipelines/pl1/defaults":
			w.WriteHeader(http.StatusNoContent)
		case "PATCH /api/v0/pipelines/bad/defaults":
			writeProblem(w, http.StatusUnprocessableEntity, "validation_error", "invalid defaults")
		case "GET /api/v0/pipelines/pl1/schedules":
			writeJSON(w, http.StatusOK, `{"items":[`+scheduleJSON+`]}`)
		case "POST /api/v0/pipelines/pl1/schedules":
			if strings.Contains(*body, `"bad"`) {
				writeProblem(w, http.StatusUnprocessableEntity, "validation_error", "invalid cron")
				return
			}
			writeJSON(w, http.StatusCreated, scheduleJSON)
		case "PATCH /api/v0/pipelines/pl1/schedules/s1":
			writeJSON(w, http.StatusOK, scheduleJSON)
		case "DELETE /api/v0/pipelines/pl1/schedules/s1":
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /api/v0/pipelines/pl1/schedules/a%2Fb":
			writeProblem(w, http.StatusNotFound, "not_found", "pipeline schedule a/b not found")
		case "GET /api/v0/pipeline-node-types":
			writeJSON(w, http.StatusOK, nodeTypesJSON)
		case "POST /api/v0/pipeline-validations":
			if strings.Contains(*body, `"version":2`) {
				writeProblem(w, http.StatusUnprocessableEntity, "validation_error", "invalid pipeline")
				return
			}
			writeJSON(w, http.StatusOK, `{"valid":false,"problems":[{"pointer":"/graph/nodes/0/settings/quality","detail":"must be one of high, low"}]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	})
}

func TestPipelines(t *testing.T) {
	var body string
	srv := httptest.NewServer(pipelinesServer(t, &body))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	list, err := c.Pipelines(ctx)
	if err != nil || len(list) != 2 || list[0].ID != "pl1" || list[0].NodeCount != 3 || !list[0].Valid {
		t.Fatalf("pipelines: got %+v, %v", list, err)
	}
	if lr := list[0].LastRun; lr == nil || lr.ID != "r1" || lr.Status != "running" || lr.EndedAt != nil {
		t.Errorf("last run: got %+v", lr)
	}
	if list[1].LastRun != nil {
		t.Errorf("never-run pipeline: got last run %+v", list[1].LastRun)
	}
	p, err := c.Pipeline(ctx, "pl1")
	if err != nil || p.ID != "pl1" || p.Valid || len(p.Problems) != 1 || p.Problems[0].Pointer != "/graph" ||
		p.Graph.Version != 1 || len(p.Graph.Nodes) != 1 || p.Graph.Nodes[0].Position.X != 1.5 ||
		p.Graph.Nodes[0].Settings["quality"] != "low" || p.Graph.Edges[0].To.Node != "n2" ||
		p.LastRun == nil || p.LastRun.Status != "failed" || p.LastRun.EndedAt == nil {
		t.Errorf("pipeline: got %+v, %v", p, err)
	}
	if _, err := c.Pipeline(ctx, "a/b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("escaped id: got %v, want ErrNotFound", err)
	}

	// a nil graph is omitted from the body
	if got, err := c.CreatePipeline(ctx, PipelineInput{Name: "N"}); err != nil || got.ID != "pl1" {
		t.Errorf("create: got %+v, %v", got, err)
	}
	if strings.Contains(body, "graph") || !strings.Contains(body, `"name":"N"`) {
		t.Errorf("create body: %s", body)
	}
	if _, err := c.CreatePipeline(ctx, PipelineInput{}); !errors.Is(err, ErrValidation) {
		t.Errorf("invalid create: got %v, want ErrValidation", err)
	}
	g := &Graph{Version: 1, Nodes: []GraphNode{{ID: "n1", Type: "mock.container"}}, Edges: []GraphEdge{}}
	if got, err := c.UpdatePipeline(ctx, "pl1", PipelineInput{Name: "N", Graph: g}); err != nil || got.ID != "pl1" {
		t.Errorf("update: got %+v, %v", got, err)
	}
	if !strings.Contains(body, `"graph":{"version":1`) || !strings.Contains(body, `"position":{"x":0,"y":0}`) {
		t.Errorf("update body: %s", body)
	}
	if err := c.DeletePipeline(ctx, "pl1"); err != nil {
		t.Errorf("delete: %v", err)
	}

	run, reused, err := c.RunPipeline(ctx, "pl1", nil)
	if err != nil || reused || run.ID != "r1" || run.PipelineID != "pl1" || body != `{"properties":{}}` {
		t.Errorf("run: got %+v reused %v, %v; body %s", run, reused, err, body)
	}
	if run, reused, err := c.RunPipeline(ctx, "busy", map[string]any{"in": "/v"}); err != nil || !reused || run.ID != "r0" ||
		body != `{"properties":{"in":"/v"}}` {
		t.Errorf("run busy: got %+v reused %v, %v; body %s", run, reused, err, body)
	}
	if runs, err := c.PipelineRuns(ctx, "pl1"); err != nil || len(runs) != 1 || runs[0].Status != "complete" {
		t.Errorf("runs: got %+v, %v", runs, err)
	}
	if _, err := c.PipelineRuns(ctx, "gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("runs of a missing pipeline: got %v", err)
	}

	if err := c.SetPipelineDefaults(ctx, "pl1", nil); err != nil || body != `{"properties":{}}` {
		t.Errorf("set no defaults: %v; body %s", err, body)
	}
	if err := c.SetPipelineDefaults(ctx, "pl1", map[string]any{"in": "/v", "n": nil}); err != nil ||
		body != `{"properties":{"in":"/v","n":null}}` {
		t.Errorf("set defaults: %v; body %s", err, body)
	}
	if err := c.SetPipelineDefaults(ctx, "bad", map[string]any{"x": 1}); !errors.Is(err, ErrValidation) {
		t.Errorf("bad defaults: got %v, want ErrValidation", err)
	}

	if err := c.SetPipelineDefaults(ctx, "pl1", map[string]any{"exts": []string{"mkv", "mp4"}}); err != nil ||
		body != `{"properties":{"exts":["mkv","mp4"]}}` {
		t.Errorf("set a list default: %v; body %s", err, body)
	}
	if _, _, err := c.RunPipeline(ctx, "pl1", map[string]any{"exts": []string{"mkv"}}); err != nil ||
		body != `{"properties":{"exts":["mkv"]}}` {
		t.Errorf("run with a list value: %v; body %s", err, body)
	}

	types, err := c.PipelineNodeTypes(ctx)
	if err != nil || len(types) != 3 || types[0].Role != "transform" || !types[0].Inputs[0].Stream ||
		types[0].Inputs[0].Optional || types[0].Settings[0].Options[1] != "low" || types[0].Settings[0].Default != "high" {
		t.Errorf("node types: got %+v, %v", types, err)
	}
	if in := types[1].Inputs; len(in) != 2 || !in[0].Optional || in[0].Type != "list" || in[1].Optional {
		t.Errorf("load folder inputs: got %+v, want extensions optional and folder not", in)
	}
	if out := types[0].Outputs; len(out) != 1 || out[0].Type != "video" {
		t.Errorf("re-encode outputs: got %+v, want one video output", out)
	}
	if types[0].Inputs[0].Repeat || types[1].Inputs[0].Repeat {
		t.Errorf("repeat: got %+v and %+v, want the re-encode and load folder inputs not repeatable",
			types[0].Inputs, types[1].Inputs)
	}
	if in := types[2].Inputs; len(in) != 2 || !in[0].Repeat || in[0].Optional || in[0].Type != "video" ||
		!in[1].Repeat || !in[1].Optional || in[1].Type != "audio" || types[2].Outputs[0].Repeat {
		t.Errorf("container ports: got %+v, want video and audio repeatable, audio optional, the output not", types[2])
	}
	if q := types[0].Settings[0]; q.Min != nil || q.Max != nil || q.Integer || q.ShowWhen != nil {
		t.Errorf("a setting without rules: got %+v", q)
	}
	if q := types[0].Settings[0]; q.OptionLabels["low"] != "Low" || q.Help != "How hard to try." {
		t.Errorf("option labels and help: got %+v", q)
	}
	if n := types[0].Settings[1]; n.OptionLabels != nil || n.Help != "" {
		t.Errorf("a setting without labels or help: got %+v", n)
	}
	if n := types[0].Settings[1]; n.Min == nil || *n.Min != 1 || n.Max == nil || *n.Max != 10 || !n.Integer ||
		n.ShowWhen == nil || n.ShowWhen.Setting != "mode" || !slices.Equal(n.ShowWhen.Values, []string{"x"}) {
		t.Errorf("setting rules: got %+v", n)
	}

	v, err := c.ValidatePipelineGraph(ctx, Graph{Version: 1})
	if err != nil || v.Valid || len(v.Problems) != 1 || v.Problems[0].Pointer != "/graph/nodes/0/settings/quality" {
		t.Errorf("validate: got %+v, %v", v, err)
	}
	if body != `{"graph":{"version":1,"nodes":[],"edges":[]}}` {
		t.Errorf("validate body: %s", body)
	}
	if _, err := c.ValidatePipelineGraph(ctx, Graph{Version: 2}); !errors.Is(err, ErrValidation) {
		t.Errorf("validate version 2: got %v, want ErrValidation", err)
	}
}

const previewJSON = `{"runId":"v1","pipelineId":"pl1","status":"failed","error":"1 item(s) failed",` +
	`"createdAt":"2026-01-02T03:04:05Z",` +
	`"inputs":[{"path":"/v/a.mkv","media":{"container":"mkv","durationSeconds":60.5,"sizeBytes":1000,"bitRate":8000000,` +
	`"tracks":[{"index":0,"kind":"video","codec":"h264","bitRate":8000000,"width":1920,"height":1080,"frameRate":23.976},` +
	`{"index":1,"kind":"audio","codec":"aac","language":"eng","channels":2,"sampleRate":48000}]}}],` +
	`"outputs":[{"path":"/out/a.mp4","source":"/v/a.mkv","media":{"container":"mp4","durationSeconds":60.5,` +
	`"sizeBytes":500,"bitRate":4000000,"tracks":[]}}],` +
	`"inputsTotal":1,"outputsTotal":2,"truncated":true,` +
	`"errors":[{"source":"load","item":-1,"node":"save","message":"boom"}]}`

func TestPipelinePreviews(t *testing.T) {
	var body string
	srv := httptest.NewServer(pipelinesServer(t, &body))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	run, reused, err := c.PreviewPipeline(ctx, "pl1", nil)
	if err != nil || reused || run.ID != "v1" || run.Job != "pipeline-preview" || body != `{"properties":{}}` {
		t.Errorf("preview: got %+v reused %v, %v; body %s", run, reused, err, body)
	}
	if run, reused, err := c.PreviewPipeline(ctx, "busy", map[string]any{"in": "/v"}); err != nil || !reused ||
		run.ID != "v0" || body != `{"properties":{"in":"/v"}}` {
		t.Errorf("preview busy: got %+v reused %v, %v; body %s", run, reused, err, body)
	}

	pv, err := c.PipelinePreview(ctx, "pl1", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if pv.RunID != "v1" || pv.PipelineID != "pl1" || pv.Status != "failed" || pv.Error == "" ||
		pv.InputsTotal != 1 || pv.OutputsTotal != 2 || !pv.Truncated || pv.CreatedAt.IsZero() {
		t.Errorf("preview: got %+v", pv)
	}
	if len(pv.Inputs) != 1 || pv.Inputs[0].Source != "" || pv.Inputs[0].Media.DurationSeconds != 60.5 ||
		len(pv.Inputs[0].Media.Tracks) != 2 || pv.Inputs[0].Media.Tracks[0].Width != 1920 ||
		pv.Inputs[0].Media.Tracks[1].Language != "eng" || pv.Inputs[0].Media.Tracks[1].Channels != 2 {
		t.Errorf("inputs: got %+v", pv.Inputs)
	}
	if len(pv.Outputs) != 1 || pv.Outputs[0].Source != "/v/a.mkv" || pv.Outputs[0].Media.Container != "mp4" {
		t.Errorf("outputs: got %+v", pv.Outputs)
	}
	if len(pv.Errors) != 1 || pv.Errors[0].Item != -1 || pv.Errors[0].Node != "save" || pv.Errors[0].Message != "boom" {
		t.Errorf("errors: got %+v", pv.Errors)
	}
	if _, err := c.PipelinePreview(ctx, "pl1", "a/b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("escaped id: got %v, want ErrNotFound", err)
	}
}

const scheduleJSON = `{"id":"s1","cron":"0 0 3 * * *","enabled":true,"nextRunAt":"2026-01-03T03:00:00Z",` +
	`"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`

func TestPipelineSchedules(t *testing.T) {
	var body string
	srv := httptest.NewServer(pipelinesServer(t, &body))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	list, err := c.PipelineSchedules(ctx, "pl1")
	if err != nil || len(list) != 1 || list[0].ID != "s1" || list[0].Cron != "0 0 3 * * *" || list[0].NextRunAt == nil {
		t.Errorf("schedules: got %+v, %v", list, err)
	}
	off := false
	if s, err := c.CreatePipelineSchedule(ctx, "pl1", JobScheduleInput{Cron: "0 3 * * *", Enabled: &off}); err != nil ||
		s.ID != "s1" || body != `{"cron":"0 3 * * *","enabled":false}` {
		t.Errorf("create: got %+v, %v; body %s", s, err, body)
	}
	if _, err := c.CreatePipelineSchedule(ctx, "pl1", JobScheduleInput{Cron: "bad"}); !errors.Is(err, ErrValidation) {
		t.Errorf("bad cron: got %v, want ErrValidation", err)
	}
	on := true
	if s, err := c.UpdatePipelineSchedule(ctx, "pl1", "s1", JobSchedulePatch{Enabled: &on}); err != nil ||
		!s.Enabled || body != `{"enabled":true}` {
		t.Errorf("update: got %+v, %v; body %s", s, err, body)
	}
	if err := c.DeletePipelineSchedule(ctx, "pl1", "s1"); err != nil {
		t.Errorf("delete: %v", err)
	}
	if err := c.DeletePipelineSchedule(ctx, "pl1", "a/b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("escaped id: got %v, want ErrNotFound", err)
	}
}

func TestGraphMarshalNormalizesNil(t *testing.T) {
	b, err := json.Marshal(Graph{Version: 1, Nodes: []GraphNode{{ID: "a", Type: "t"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"settings":{}`, `"inputs":{}`, `"edges":[]`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("%s missing in %s", want, b)
		}
	}
	b, _ = json.Marshal(Graph{Version: 1})
	if !strings.Contains(string(b), `"nodes":[]`) {
		t.Fatalf("got %s", b)
	}
}
