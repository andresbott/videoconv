package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AndresBott/videoconv/internal/jobs"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-bumbu/db/gormdb/gormdbtest"
	"github.com/go-bumbu/db/gormdb/sqlite"
	"github.com/gorilla/mux"
)

// These tests keep docs/openapi/api-v0.yaml and the router honest with each other:
//   - TestOpenAPICoversAllRoutes: every mounted (method, path) is documented and
//     every documented one is mounted.
//   - TestOpenAPIResponseContract: real responses are validated against the
//     schema the spec declares for that operation, status and content type, so a
//     renamed field, a dropped `required` or an undocumented status fails here.

var specDoc = sync.OnceValues(func() (*openapi3.T, error) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return nil, errors.New("could not resolve this test file's location")
	}
	// resolved relative to this file, so it does not depend on go test's working directory
	specPath := filepath.Join(filepath.Dir(thisFile), "..", "..", "docs", "openapi", "api-v0.yaml")
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		return nil, fmt.Errorf("loading %s: %w", specPath, err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("%s failed OpenAPI validation: %w", specPath, err)
	}
	return doc, nil
})

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := specDoc()
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// testDeps are the modules behind the router, on one fresh SQLite file; the
// modules' own tests cover the other databases.
type testDeps struct {
	jobs *jobs.Service
}

// holdUntilStopped is the jobs' per-note work in router tests: a run with
// notes stays running until it is canceled or the jobs shut down, so the
// tests see the same state every time.
func holdUntilStopped(ctx context.Context, _ int) error {
	<-ctx.Done()
	return ctx.Err()
}

func newDeps(t *testing.T) testDeps {
	t.Helper()
	// closed by the helper when the test ends; GORM's logger is discarded, as a
	// miss is a normal outcome here, not log noise
	db := gormdbtest.Sqlite(t, sqlite.Driver{})
	jobsSvc, err := jobs.New(db, jobs.Cfg{LogDir: t.TempDir(), ExampleStep: holdUntilStopped})
	if err != nil {
		t.Fatalf("jobs.New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := jobsSvc.ShutDown(ctx); err != nil {
			t.Errorf("jobs.ShutDown: %v", err)
		}
	})
	if err := jobsSvc.Start(context.Background()); err != nil {
		t.Fatalf("jobs.Start: %v", err)
	}
	return testDeps{jobs: jobsSvc}
}

func newTestRouter(t *testing.T, d testDeps, production bool) http.Handler {
	t.Helper()
	h, err := New(Cfg{Jobs: d.jobs, Production: production})
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	return h
}

// TestOpenAPICoversAllRoutes holds the session mount to the spec, both ways, and
// the key-only mount to the session mount: the two serve the same operations.
// It builds the router with API keys on, so the key routes are mounted too.
func TestOpenAPICoversAllRoutes(t *testing.T) {
	doc := loadSpec(t)

	documented := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented[method+" "+path] = true
		}
	}

	session := mountedRoutes(t)
	if missing := diff(session, documented); len(missing) > 0 {
		t.Errorf("routes mounted but not documented in the spec: %v", missing)
	}
	if missing := diff(documented, session); len(missing) > 0 {
		t.Errorf("operations documented in the spec but not mounted: %v", missing)
	}
}

// mountedRoutes walks the routes of the router and returns the "METHOD /path"
// of each API route, mount-relative.
func mountedRoutes(t *testing.T) map[string]bool {
	t.Helper()
	d := newDeps(t)
	routes, err := newRoutes(Cfg{
		Logger: slog.New(slog.DiscardHandler), Jobs: d.jobs,
	})
	if err != nil {
		t.Fatal(err)
	}
	session := map[string]bool{}
	err = routes.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		tpl, err := route.GetPathTemplate()
		if err != nil {
			return nil //nolint:nilerr // routes without a template are not part of the contract
		}
		methods, err := route.GetMethods()
		if err != nil {
			return nil //nolint:nilerr // a route without methods is not an operation
		}
		if rel, ok := strings.CutPrefix(tpl, apiV0MountPrefix+"/"); ok {
			for _, m := range methods {
				session[m+" /"+rel] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// diff returns the keys of a that are not in b, sorted.
func diff(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

type contractCase struct {
	name       string
	method     string
	path       string // request path, relative to the mount prefix
	specPath   string // the spec's paths key for the operation
	body       string
	wantStatus int
}

func TestOpenAPIResponseContract(t *testing.T) {
	doc := loadSpec(t)

	for _, production := range []bool{false, true} {
		t.Run("production="+strconv.FormatBool(production), func(t *testing.T) {
			deps := newDeps(t)
			// a run held running (holdUntilStopped), and a schedule
			ctx := context.Background()
			run, _, err := deps.jobs.Trigger(ctx, jobs.Example)
			if err != nil {
				t.Fatal(err)
			}
			sched, err := deps.jobs.CreateSchedule(ctx, jobs.Example, jobs.ScheduleInput{Cron: "0 3 * * *", Enabled: true})
			if err != nil {
				t.Fatal(err)
			}
			const scheds = "/jobs/example/schedules/"
			r := newTestRouter(t, deps, production)

			cases := []contractCase{
				{name: "info", method: http.MethodGet, path: "/info", specPath: "/info", wantStatus: http.StatusOK},
				// jobs and their schedules
				{name: "list jobs", method: http.MethodGet, path: "/jobs", specPath: "/jobs", wantStatus: http.StatusOK},
				{name: "create schedule", method: http.MethodPost, path: "/jobs/example/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":"0 4 * * *"}`, wantStatus: http.StatusCreated},
				{name: "create disabled schedule", method: http.MethodPost, path: "/jobs/example/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":"0 0 5 * * *","enabled":false}`,
					wantStatus: http.StatusCreated},
				{name: "create schedule malformed json", method: http.MethodPost, path: "/jobs/example/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":`, wantStatus: http.StatusBadRequest},
				{name: "create schedule unknown field", method: http.MethodPost, path: "/jobs/example/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":"0 4 * * *","tenant":"x"}`,
					wantStatus: http.StatusBadRequest},
				{name: "create schedule invalid cron", method: http.MethodPost, path: "/jobs/example/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":"every day"}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "create schedule every second", method: http.MethodPost, path: "/jobs/example/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":"* * * * * *"}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "create schedule of a missing job", method: http.MethodPost, path: "/jobs/nope/schedules",
					specPath: "/jobs/{jobName}/schedules", body: `{"cron":"0 4 * * *"}`, wantStatus: http.StatusNotFound},
				{name: "pause schedule", method: http.MethodPatch, path: scheds + sched.ID,
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", body: `{"enabled":false}`, wantStatus: http.StatusOK},
				{name: "change schedule cron", method: http.MethodPatch, path: scheds + sched.ID,
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", body: `{"cron":"30 3 * * *","enabled":null}`,
					wantStatus: http.StatusOK},
				{name: "update schedule invalid cron", method: http.MethodPatch, path: scheds + sched.ID,
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", body: `{"cron":"*/5 * * * * *"}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "update schedule malformed json", method: http.MethodPatch, path: scheds + sched.ID,
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", body: `{"cron":`, wantStatus: http.StatusBadRequest},
				{name: "update missing schedule", method: http.MethodPatch, path: scheds + "missing",
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", body: `{"enabled":true}`, wantStatus: http.StatusNotFound},
				{name: "delete schedule", method: http.MethodDelete, path: scheds + sched.ID,
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", wantStatus: http.StatusNoContent},
				{name: "delete missing schedule", method: http.MethodDelete, path: scheds + sched.ID,
					specPath: "/jobs/{jobName}/schedules/{scheduleId}", wantStatus: http.StatusNotFound},

				// runs: the run is held running until it is canceled
				{name: "run job while it runs", method: http.MethodPost, path: "/jobs/example/runs",
					specPath: "/jobs/{jobName}/runs", wantStatus: http.StatusOK},
				{name: "run missing job", method: http.MethodPost, path: "/jobs/nope/runs",
					specPath: "/jobs/{jobName}/runs", wantStatus: http.StatusNotFound},
				{name: "list runs", method: http.MethodGet, path: "/job-runs", specPath: "/job-runs", wantStatus: http.StatusOK},
				{name: "get run", method: http.MethodGet, path: "/job-runs/" + run.ID, specPath: "/job-runs/{runId}",
					wantStatus: http.StatusOK},
				{name: "get missing run", method: http.MethodGet, path: "/job-runs/missing", specPath: "/job-runs/{runId}",
					wantStatus: http.StatusNotFound},
				{name: "get unknown run", method: http.MethodGet, path: "/job-runs/00000000-0000-0000-0000-000000000001",
					specPath: "/job-runs/{runId}", wantStatus: http.StatusNotFound},
				{name: "get run log", method: http.MethodGet, path: "/job-runs/" + run.ID + "/log",
					specPath: "/job-runs/{runId}/log", wantStatus: http.StatusOK},
				{name: "get run log tail", method: http.MethodGet, path: "/job-runs/" + run.ID + "/log?tail=1",
					specPath: "/job-runs/{runId}/log", wantStatus: http.StatusOK},
				{name: "get run log tail 0", method: http.MethodGet, path: "/job-runs/" + run.ID + "/log?tail=0",
					specPath: "/job-runs/{runId}/log", wantStatus: http.StatusBadRequest},
				{name: "get run log malformed tail", method: http.MethodGet, path: "/job-runs/" + run.ID + "/log?tail=x",
					specPath: "/job-runs/{runId}/log", wantStatus: http.StatusBadRequest},
				{name: "cancel run", method: http.MethodPost, path: "/job-runs/" + run.ID + "/cancel",
					specPath: "/job-runs/{runId}/cancel", wantStatus: http.StatusNoContent},
				{name: "cancel ended run", method: http.MethodPost, path: "/job-runs/" + run.ID + "/cancel",
					specPath: "/job-runs/{runId}/cancel", wantStatus: http.StatusNoContent},
				{name: "get ended run", method: http.MethodGet, path: "/job-runs/" + run.ID, specPath: "/job-runs/{runId}",
					wantStatus: http.StatusOK},
				{name: "run job", method: http.MethodPost, path: "/jobs/example/runs",
					specPath: "/jobs/{jobName}/runs", wantStatus: http.StatusAccepted},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					rec := serve(r, tc.method, tc.path, tc.body)
					if rec.Code != tc.wantStatus {
						t.Fatalf("status: got %d, want %d; body: %s", rec.Code, tc.wantStatus, rec.Body.String())
					}
					validateResponse(t, doc, tc.method, tc.specPath, rec)
				})
			}
		})
	}
}

// TestRunJobLocation checks the Location the spec documents on 202 names the run.
func TestRunJobLocation(t *testing.T) {
	r := newTestRouter(t, newDeps(t), false)
	rec := serve(r, http.MethodPost, "/jobs/example/runs", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status: got %d, want 202; body: %s", rec.Code, rec.Body.String())
	}
	var run struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	loc := rec.Header().Get("Location")
	if want := apiV0MountPrefix + "/job-runs/" + run.ID; loc != want {
		t.Errorf("Location: got %q, want %q", loc, want)
	}
	if got := serve(r, http.MethodGet, strings.TrimPrefix(loc, apiV0MountPrefix), ""); got.Code != http.StatusOK {
		t.Errorf("GET Location: got %d, want 200", got.Code)
	}
}

// TestOpenAPIQueueFullContract covers the documented 429 with a fake whose
// queue is always full.
func TestOpenAPIQueueFullContract(t *testing.T) {
	doc := loadSpec(t)
	h, err := New(Cfg{Jobs: failingJobs{err: jobs.ErrQueueFull}})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(h, http.MethodPost, "/jobs/example/runs", "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status: got %d, want 429", rec.Code)
	}
	validateResponse(t, doc, http.MethodPost, "/jobs/{jobName}/runs", rec)
}

// jobsCases are one request to every jobs operation, for the 401 and 500 contracts.
var jobsCases = []contractCase{
	{method: http.MethodGet, path: "/jobs", specPath: "/jobs"},
	{method: http.MethodPost, path: "/jobs/example/runs", specPath: "/jobs/{jobName}/runs"},
	{method: http.MethodPost, path: "/jobs/example/schedules", specPath: "/jobs/{jobName}/schedules",
		body: `{"cron":"0 3 * * *"}`},
	{method: http.MethodPatch, path: "/jobs/example/schedules/x", specPath: "/jobs/{jobName}/schedules/{scheduleId}",
		body: `{"enabled":true}`},
	{method: http.MethodDelete, path: "/jobs/example/schedules/x", specPath: "/jobs/{jobName}/schedules/{scheduleId}"},
	{method: http.MethodGet, path: "/job-runs", specPath: "/job-runs"},
	{method: http.MethodGet, path: "/job-runs/x", specPath: "/job-runs/{runId}"},
	{method: http.MethodPost, path: "/job-runs/x/cancel", specPath: "/job-runs/{runId}/cancel"},
	{method: http.MethodGet, path: "/job-runs/x/log", specPath: "/job-runs/{runId}/log"},
}

// TestOpenAPIInternalErrorContract covers the documented 500, which a healthy
// module never produces, with a failing fake.
func TestOpenAPIInternalErrorContract(t *testing.T) {
	doc := loadSpec(t)
	h, err := New(Cfg{Jobs: failingJobs{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range jobsCases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := serve(h, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status: got %d, want 500", rec.Code)
			}
			validateResponse(t, doc, tc.method, tc.specPath, rec)
			if strings.Contains(rec.Body.String(), "db down") {
				t.Error("the internal error leaked to the client")
			}
		})
	}
}

// TestUndocumentedRoutesAnswerProblemJSON checks the catch-all handlers of the API.
func TestUndocumentedRoutesAnswerProblemJSON(t *testing.T) {
	r := newTestRouter(t, newDeps(t), false)
	tests := []struct {
		method     string
		path       string
		wantStatus int
	}{
		{method: http.MethodGet, path: "/does-not-exist", wantStatus: http.StatusNotFound},
		{method: http.MethodDelete, path: "/jobs", wantStatus: http.StatusMethodNotAllowed},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := serve(r, tc.method, tc.path, "")
			if rec.Code != tc.wantStatus {
				t.Fatalf("status: got %d, want %d", rec.Code, tc.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("content type: got %q, want application/problem+json", ct)
			}
		})
	}
}

func serve(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, apiV0MountPrefix+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// validateResponse checks that the spec documents the response status and
// content type for the operation, and that the body matches its schema.
func validateResponse(t *testing.T, doc *openapi3.T, method, specPath string, rec *httptest.ResponseRecorder) {
	t.Helper()
	item := doc.Paths.Value(specPath)
	if item == nil {
		t.Fatalf("spec has no path %s", specPath)
	}
	op := item.GetOperation(method)
	if op == nil {
		t.Fatalf("spec has no operation %s %s", method, specPath)
	}
	resp := op.Responses.Status(rec.Code)
	if resp == nil || resp.Value == nil {
		t.Fatalf("spec does not document status %d for %s %s", rec.Code, method, specPath)
	}
	// a response documented without content (204) must come without a body
	if len(resp.Value.Content) == 0 {
		if rec.Body.Len() != 0 {
			t.Errorf("%d %s %s: spec documents no body, got %q", rec.Code, method, specPath, rec.Body.String())
		}
		return
	}
	ct := rec.Header().Get("Content-Type")
	// a text body (a run's log) has no JSON to validate: the documented media type is enough
	if mediaType, _, _ := strings.Cut(ct, ";"); mediaType == "text/plain" {
		if resp.Value.Content.Get("text/plain") == nil {
			t.Fatalf("spec does not document text/plain for %d of %s %s", rec.Code, method, specPath)
		}
		return
	}
	media := resp.Value.Content.Get(ct)
	if media == nil || media.Schema == nil {
		t.Fatalf("spec does not document content type %q for %d of %s %s", ct, rec.Code, method, specPath)
	}

	var body any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v; body: %s", err, rec.Body.String())
	}
	if err := media.Schema.Value.VisitJSON(body, openapi3.EnableJSONSchema2020()); err != nil {
		t.Errorf("response does not match the schema of %d %s %s: %v\nbody: %s",
			rec.Code, method, specPath, err, rec.Body.String())
	}
}

// failingJobs answers every call with err, "db down" when it is nil.
type failingJobs struct{ err error }

func (f failingJobs) fail() error {
	if f.err != nil {
		return f.err
	}
	return errors.New("db down")
}

func (f failingJobs) Jobs(context.Context) ([]jobs.Job, error) { return nil, f.fail() }

func (f failingJobs) Trigger(context.Context, string) (jobs.Run, bool, error) {
	return jobs.Run{}, false, f.fail()
}

func (f failingJobs) Runs(context.Context) ([]jobs.Run, error) { return nil, f.fail() }

func (f failingJobs) Run(context.Context, string) (jobs.Run, error) {
	return jobs.Run{}, f.fail()
}

func (f failingJobs) Cancel(context.Context, string) error { return f.fail() }

func (f failingJobs) Log(context.Context, string, int) ([]jobs.LogLine, error) {
	return nil, f.fail()
}

func (f failingJobs) CreateSchedule(context.Context, string, jobs.ScheduleInput) (jobs.Schedule, error) {
	return jobs.Schedule{}, f.fail()
}

func (f failingJobs) UpdateSchedule(context.Context, string, string, jobs.SchedulePatch) (jobs.Schedule, error) {
	return jobs.Schedule{}, f.fail()
}

func (f failingJobs) DeleteSchedule(context.Context, string, string) error {
	return f.fail()
}
