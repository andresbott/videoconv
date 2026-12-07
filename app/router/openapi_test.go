package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AndresBott/videoconv/internal/jobs"
	"github.com/AndresBott/videoconv/internal/pipelines"
	"github.com/AndresBott/videoconv/libs/ffprobe"
	"github.com/AndresBott/videoconv/libs/fsbrowse"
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
	jobs      *jobs.Service
	pipelines *pipelines.Service
	folders   *fsbrowse.Browser
	// filesRoot is the one root of folders, a temp dir holding the folder
	// "videos" with "b", "a" and ".hidden" in it, and the file "file.txt".
	filesRoot string
}

// holdUntilStopped is the jobs' per-note work in router tests: a run with
// notes stays running until it is canceled or the jobs shut down, so the
// tests see the same state every time.
func holdUntilStopped(ctx context.Context, _ int) error {
	<-ctx.Done()
	return ctx.Err()
}

// fakeProber stands in for ffprobe in router tests: a file whose base name
// contains "broken" fails the probe, any other holds one video track.
type fakeProber struct{}

func (fakeProber) Probe(_ context.Context, path string) (pipelines.Media, error) {
	if strings.Contains(filepath.Base(path), "broken") {
		return pipelines.Media{}, &ffprobe.Error{Path: path, Msg: "Invalid data found when processing input"}
	}
	return pipelines.Media{
		Container: strings.TrimPrefix(filepath.Ext(path), "."),
		Tracks:    []pipelines.Track{{Kind: pipelines.TrackVideo, Codec: "h264", Width: 1920, Height: 1080}},
	}, nil
}

func newDeps(t *testing.T) testDeps {
	t.Helper()
	return newDepsWith(t, nil)
}

// newDepsWith is newDeps whose jobs run pipelines through wrap(the pipelines
// module) when wrap is set.
func newDepsWith(t *testing.T, wrap func(jobs.PipelineExecutor) jobs.PipelineExecutor) testDeps {
	t.Helper()
	// closed by the helper when the test ends; GORM's logger is discarded, as a
	// miss is a normal outcome here, not log noise
	db := gormdbtest.Sqlite(t, sqlite.Driver{})
	pipelinesSvc, err := pipelines.New(db, pipelines.Cfg{Prober: fakeProber{}})
	if err != nil {
		t.Fatalf("pipelines.New: %v", err)
	}
	var exec jobs.PipelineExecutor = pipelinesSvc
	if wrap != nil {
		exec = wrap(pipelinesSvc)
	}
	jobsSvc, err := jobs.New(db, jobs.Cfg{LogDir: t.TempDir(), ExampleStep: holdUntilStopped, Pipelines: exec})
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
	filesRoot := t.TempDir()
	for _, d := range []string{"videos/b", "videos/a", "videos/.hidden"} {
		if err := os.MkdirAll(filepath.Join(filesRoot, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filesRoot, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	folders, err := fsbrowse.New(fsbrowse.Cfg{Roots: []string{filesRoot}})
	if err != nil {
		t.Fatalf("fsbrowse.New: %v", err)
	}
	return testDeps{jobs: jobsSvc, pipelines: pipelinesSvc, folders: folders, filesRoot: filesRoot}
}

func newTestRouter(t *testing.T, d testDeps, production bool) http.Handler {
	t.Helper()
	h, err := New(Cfg{Jobs: d.jobs, Pipelines: d.pipelines, Folders: d.folders, Production: production})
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
		Logger: slog.New(slog.DiscardHandler), Jobs: d.jobs, Pipelines: d.pipelines, Folders: d.folders,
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
			pl, err := deps.pipelines.Create(ctx, pipelines.Input{Name: "Contract"})
			if err != nil {
				t.Fatal(err)
			}
			draft, err := deps.pipelines.Create(ctx, pipelines.Input{Name: "Draft runs"})
			if err != nil {
				t.Fatal(err)
			}
			const pls = "/pipelines/"
			psched, err := deps.jobs.AddPipelineSchedule(ctx, pl.ID, jobs.ScheduleInput{Cron: "0 3 * * *", Enabled: true})
			if err != nil {
				t.Fatal(err)
			}
			pscheds := pls + pl.ID + "/schedules"
			const pschedSpec = "/pipelines/{pipelineId}/schedules"
			const pschedIDSpec = "/pipelines/{pipelineId}/schedules/{scheduleId}"
			const previewsSpec = "/pipelines/{pipelineId}/previews"
			const previewSpec = "/pipelines/{pipelineId}/previews/{runId}"
			const dirs = "/fs/directories?path="
			videos := filepath.Join(deps.filesRoot, "videos")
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

				// pipelines
				{name: "list pipelines", method: http.MethodGet, path: "/pipelines", specPath: "/pipelines",
					wantStatus: http.StatusOK},
				{name: "create pipeline", method: http.MethodPost, path: "/pipelines", specPath: "/pipelines",
					body: `{"name":"Draft"}`, wantStatus: http.StatusCreated},
				{name: "create pipeline empty name", method: http.MethodPost, path: "/pipelines", specPath: "/pipelines",
					body: `{"name":""}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "create pipeline unknown field", method: http.MethodPost, path: "/pipelines", specPath: "/pipelines",
					body: `{"name":"X","tenant":"x"}`, wantStatus: http.StatusBadRequest},
				{name: "get pipeline", method: http.MethodGet, path: pls + pl.ID, specPath: "/pipelines/{pipelineId}",
					wantStatus: http.StatusOK},
				{name: "get missing pipeline", method: http.MethodGet, path: pls + "missing",
					specPath: "/pipelines/{pipelineId}", wantStatus: http.StatusNotFound},
				{name: "update pipeline", method: http.MethodPut, path: pls + pl.ID, specPath: "/pipelines/{pipelineId}",
					body: userExamplePipeline, wantStatus: http.StatusOK},
				{name: "set pipeline defaults", method: http.MethodPatch, path: pls + pl.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":{"in":"/videos"}}`,
					wantStatus: http.StatusNoContent},
				{name: "remove pipeline default", method: http.MethodPatch, path: pls + pl.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":{"in":null}}`,
					wantStatus: http.StatusNoContent},
				{name: "set defaults of an invalid pipeline", method: http.MethodPatch, path: pls + draft.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":{}}`, wantStatus: http.StatusNoContent},
				{name: "set default of an unknown property", method: http.MethodPatch, path: pls + pl.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":{"nope":"x"}}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "set default of the wrong type", method: http.MethodPatch, path: pls + pl.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":{"in":3}}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "set defaults without properties", method: http.MethodPatch, path: pls + pl.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "set defaults malformed json", method: http.MethodPatch, path: pls + pl.ID + "/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":`, wantStatus: http.StatusBadRequest},
				{name: "set defaults of a missing pipeline", method: http.MethodPatch, path: pls + "missing/defaults",
					specPath: "/pipelines/{pipelineId}/defaults", body: `{"properties":{}}`, wantStatus: http.StatusNotFound},
				{name: "update pipeline ghost node", method: http.MethodPut, path: pls + pl.ID,
					specPath: "/pipelines/{pipelineId}", body: ghostEdgePipeline, wantStatus: http.StatusUnprocessableEntity},
				{name: "update pipeline without graph", method: http.MethodPut, path: pls + pl.ID,
					specPath: "/pipelines/{pipelineId}", body: `{"name":"Contract"}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "update pipeline null graph", method: http.MethodPut, path: pls + pl.ID,
					specPath: "/pipelines/{pipelineId}", body: `{"name":"Contract","graph":null}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "update pipeline unknown field", method: http.MethodPut, path: pls + pl.ID,
					specPath: "/pipelines/{pipelineId}", body: `{"name":"Contract","graph":{"version":1,"nodes":[],"edges":[]},"tenant":"x"}`,
					wantStatus: http.StatusBadRequest},
				{name: "update missing pipeline", method: http.MethodPut, path: pls + "missing",
					specPath: "/pipelines/{pipelineId}", body: `{"name":"A","graph":{"version":1,"nodes":[],"edges":[]}}`,
					wantStatus: http.StatusNotFound},
				{name: "run pipeline", method: http.MethodPost, path: pls + pl.ID + "/runs",
					specPath: "/pipelines/{pipelineId}/runs", body: inBody(t, videos),
					wantStatus: http.StatusAccepted},
				{name: "run pipeline without a property value", method: http.MethodPost, path: pls + pl.ID + "/runs",
					specPath: "/pipelines/{pipelineId}/runs", body: `{"properties":{"in":null}}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "run pipeline with a wrong-typed property value", method: http.MethodPost,
					path: pls + pl.ID + "/runs", specPath: "/pipelines/{pipelineId}/runs",
					body: `{"properties":{"in":3}}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "run invalid pipeline", method: http.MethodPost, path: pls + draft.ID + "/runs",
					specPath: "/pipelines/{pipelineId}/runs", body: `{}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "run pipeline malformed json", method: http.MethodPost, path: pls + pl.ID + "/runs",
					specPath: "/pipelines/{pipelineId}/runs", body: `{"properties":`, wantStatus: http.StatusBadRequest},
				{name: "run missing pipeline", method: http.MethodPost, path: pls + "missing/runs",
					specPath: "/pipelines/{pipelineId}/runs", body: `{}`, wantStatus: http.StatusNotFound},
				{name: "list pipeline runs", method: http.MethodGet, path: pls + pl.ID + "/runs",
					specPath: "/pipelines/{pipelineId}/runs", wantStatus: http.StatusOK},
				{name: "list runs of missing pipeline", method: http.MethodGet, path: pls + "missing/runs",
					specPath: "/pipelines/{pipelineId}/runs", wantStatus: http.StatusNotFound},
				// pipeline previews; a stored preview is checked in TestPreviewPipeline
				{name: "preview pipeline", method: http.MethodPost, path: pls + pl.ID + "/previews",
					specPath: previewsSpec, body: inBody(t, videos), wantStatus: http.StatusAccepted},
				{name: "preview pipeline without a property value", method: http.MethodPost, path: pls + pl.ID + "/previews",
					specPath: previewsSpec, body: `{"properties":{"in":null}}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "preview pipeline with a wrong-typed property value", method: http.MethodPost,
					path: pls + pl.ID + "/previews", specPath: previewsSpec, body: `{"properties":{"in":3}}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "preview invalid pipeline", method: http.MethodPost, path: pls + draft.ID + "/previews",
					specPath: previewsSpec, body: `{}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "preview pipeline malformed json", method: http.MethodPost, path: pls + pl.ID + "/previews",
					specPath: previewsSpec, body: `{"properties":`, wantStatus: http.StatusBadRequest},
				{name: "preview missing pipeline", method: http.MethodPost, path: pls + "missing/previews",
					specPath: previewsSpec, body: `{}`, wantStatus: http.StatusNotFound},
				{name: "get unknown preview", method: http.MethodGet,
					path: pls + pl.ID + "/previews/00000000-0000-0000-0000-000000000001", specPath: previewSpec,
					wantStatus: http.StatusNotFound},
				{name: "get preview of a missing pipeline", method: http.MethodGet, path: pls + "missing/previews/x",
					specPath: previewSpec, wantStatus: http.StatusNotFound},
				// pipeline schedules
				{name: "list pipeline schedules", method: http.MethodGet, path: pscheds, specPath: pschedSpec,
					wantStatus: http.StatusOK},
				{name: "list schedules of a missing pipeline", method: http.MethodGet, path: pls + "missing/schedules",
					specPath: pschedSpec, wantStatus: http.StatusNotFound},
				{name: "create pipeline schedule", method: http.MethodPost, path: pscheds, specPath: pschedSpec,
					body: `{"cron":"0 4 * * *"}`, wantStatus: http.StatusCreated},
				{name: "create disabled pipeline schedule", method: http.MethodPost, path: pscheds, specPath: pschedSpec,
					body: `{"cron":"0 0 5 * * *","enabled":false}`, wantStatus: http.StatusCreated},
				{name: "create pipeline schedule malformed json", method: http.MethodPost, path: pscheds,
					specPath: pschedSpec, body: `{"cron":`, wantStatus: http.StatusBadRequest},
				{name: "create pipeline schedule invalid cron", method: http.MethodPost, path: pscheds,
					specPath: pschedSpec, body: `{"cron":"every day"}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "create schedule of a missing pipeline", method: http.MethodPost, path: pls + "missing/schedules",
					specPath: pschedSpec, body: `{"cron":"0 4 * * *"}`, wantStatus: http.StatusNotFound},
				{name: "pause pipeline schedule", method: http.MethodPatch, path: pscheds + "/" + psched.ID,
					specPath: pschedIDSpec, body: `{"enabled":false}`, wantStatus: http.StatusOK},
				{name: "update pipeline schedule invalid cron", method: http.MethodPatch, path: pscheds + "/" + psched.ID,
					specPath: pschedIDSpec, body: `{"cron":"*/5 * * * * *"}`, wantStatus: http.StatusUnprocessableEntity},
				{name: "update pipeline schedule malformed json", method: http.MethodPatch, path: pscheds + "/" + psched.ID,
					specPath: pschedIDSpec, body: `{"cron":`, wantStatus: http.StatusBadRequest},
				{name: "update missing pipeline schedule", method: http.MethodPatch, path: pscheds + "/missing",
					specPath: pschedIDSpec, body: `{"enabled":true}`, wantStatus: http.StatusNotFound},
				{name: "update schedule of another pipeline", method: http.MethodPatch,
					path: pls + draft.ID + "/schedules/" + psched.ID, specPath: pschedIDSpec, body: `{"enabled":true}`,
					wantStatus: http.StatusNotFound},
				{name: "update schedule of a missing pipeline", method: http.MethodPatch,
					path: pls + "missing/schedules/" + psched.ID, specPath: pschedIDSpec, body: `{"enabled":true}`,
					wantStatus: http.StatusNotFound},
				{name: "delete schedule of another pipeline", method: http.MethodDelete,
					path: pls + draft.ID + "/schedules/" + psched.ID, specPath: pschedIDSpec, wantStatus: http.StatusNotFound},
				{name: "delete pipeline schedule", method: http.MethodDelete, path: pscheds + "/" + psched.ID,
					specPath: pschedIDSpec, wantStatus: http.StatusNoContent},
				{name: "delete missing pipeline schedule", method: http.MethodDelete, path: pscheds + "/" + psched.ID,
					specPath: pschedIDSpec, wantStatus: http.StatusNotFound},
				// after the run above, the pipeline carries its lastRun
				{name: "list pipelines with a last run", method: http.MethodGet, path: "/pipelines", specPath: "/pipelines",
					wantStatus: http.StatusOK},
				{name: "get pipeline with a last run", method: http.MethodGet, path: pls + pl.ID,
					specPath: "/pipelines/{pipelineId}", wantStatus: http.StatusOK},
				{name: "delete pipeline", method: http.MethodDelete, path: pls + pl.ID, specPath: "/pipelines/{pipelineId}",
					wantStatus: http.StatusNoContent},
				{name: "delete missing pipeline", method: http.MethodDelete, path: pls + pl.ID,
					specPath: "/pipelines/{pipelineId}", wantStatus: http.StatusNotFound},
				{name: "list node types", method: http.MethodGet, path: "/pipeline-node-types",
					specPath: "/pipeline-node-types", wantStatus: http.StatusOK},
				// pipeline validations
				{name: "validate valid graph", method: http.MethodPost, path: "/pipeline-validations",
					specPath: "/pipeline-validations", body: `{"graph":` + userExampleGraph + `}`, wantStatus: http.StatusOK},
				{name: "validate graph with problems", method: http.MethodPost, path: "/pipeline-validations",
					specPath: "/pipeline-validations", body: `{"graph":{"version":1,"nodes":[],"edges":[]}}`,
					wantStatus: http.StatusOK},
				{name: "validate malformed json", method: http.MethodPost, path: "/pipeline-validations",
					specPath: "/pipeline-validations", body: `{"graph":`, wantStatus: http.StatusBadRequest},
				{name: "validate unknown field", method: http.MethodPost, path: "/pipeline-validations",
					specPath: "/pipeline-validations", body: `{"graph":{"version":1,"nodes":[],"edges":[]},"name":"x"}`,
					wantStatus: http.StatusBadRequest},
				{name: "validate ghost node", method: http.MethodPost, path: "/pipeline-validations",
					specPath: "/pipeline-validations", body: `{"graph":` + ghostEdgeGraph + `}`,
					wantStatus: http.StatusUnprocessableEntity},
				{name: "validate without graph", method: http.MethodPost, path: "/pipeline-validations",
					specPath: "/pipeline-validations", body: `{}`, wantStatus: http.StatusUnprocessableEntity},

				// folders
				{name: "list roots", method: http.MethodGet, path: "/fs/directories",
					specPath: "/fs/directories", wantStatus: http.StatusOK},
				{name: "list folder", method: http.MethodGet, path: dirs + url.QueryEscape(videos) + "&hidden=true",
					specPath: "/fs/directories", wantStatus: http.StatusOK},
				{name: "list missing folder", method: http.MethodGet, path: dirs + url.QueryEscape(videos+"/nope"),
					specPath: "/fs/directories", wantStatus: http.StatusNotFound},
				{name: "list folder outside the roots", method: http.MethodGet, path: dirs + url.QueryEscape(videos+"/../.."),
					specPath: "/fs/directories", wantStatus: http.StatusUnprocessableEntity},
				{name: "list a file", method: http.MethodGet, path: dirs + url.QueryEscape(deps.filesRoot+"/file.txt"),
					specPath: "/fs/directories", wantStatus: http.StatusUnprocessableEntity},
				{name: "list folder malformed hidden", method: http.MethodGet, path: dirs + url.QueryEscape(videos) + "&hidden=yes",
					specPath: "/fs/directories", wantStatus: http.StatusBadRequest},
				{name: "list folder path twice", method: http.MethodGet, path: dirs + "/a&path=/b",
					specPath: "/fs/directories", wantStatus: http.StatusBadRequest},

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
	h, err := New(Cfg{Jobs: failingJobs{err: jobs.ErrQueueFull}, Pipelines: failingPipelines{}, Folders: failingFolders{}})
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
	h, err := New(Cfg{Jobs: failingJobs{}, Pipelines: failingPipelines{}, Folders: failingFolders{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range slices.Concat(jobsCases, pipelinesCases, foldersCases) {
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

func (f failingJobs) RunPipeline(context.Context, string, map[string]any) (jobs.Run, bool, error) {
	return jobs.Run{}, false, f.fail()
}

func (f failingJobs) RunPreview(context.Context, string, map[string]any) (jobs.Run, bool, error) {
	return jobs.Run{}, false, f.fail()
}

func (f failingJobs) PipelineRuns(context.Context, string) ([]jobs.Run, error) { return nil, f.fail() }

func (f failingJobs) LatestPipelineRuns(context.Context) (map[string]jobs.Run, error) {
	return nil, f.fail()
}

func (f failingJobs) PipelineSchedules(context.Context, string) ([]jobs.Schedule, error) {
	return nil, f.fail()
}

func (f failingJobs) AddPipelineSchedule(context.Context, string, jobs.ScheduleInput) (jobs.Schedule, error) {
	return jobs.Schedule{}, f.fail()
}

func (f failingJobs) UpdatePipelineSchedule(context.Context, string, string, jobs.SchedulePatch) (jobs.Schedule, error) {
	return jobs.Schedule{}, f.fail()
}

func (f failingJobs) DeletePipelineSchedule(context.Context, string, string) error { return f.fail() }

func (f failingJobs) DeletePipelineSchedules(context.Context, string) error { return f.fail() }

// pipelinesCases are one request to every pipelines operation, for the 500 contract.
var pipelinesCases = []contractCase{
	{method: http.MethodGet, path: "/pipelines", specPath: "/pipelines"},
	{method: http.MethodPost, path: "/pipelines", specPath: "/pipelines", body: `{"name":"A"}`},
	{method: http.MethodGet, path: "/pipelines/x", specPath: "/pipelines/{pipelineId}"},
	{method: http.MethodPut, path: "/pipelines/x", specPath: "/pipelines/{pipelineId}",
		body: `{"name":"A","graph":{"version":1,"nodes":[],"edges":[]}}`},
	{method: http.MethodDelete, path: "/pipelines/x", specPath: "/pipelines/{pipelineId}"},
	{method: http.MethodPost, path: "/pipelines/x/runs", specPath: "/pipelines/{pipelineId}/runs", body: `{}`},
	{method: http.MethodGet, path: "/pipelines/x/runs", specPath: "/pipelines/{pipelineId}/runs"},
	{method: http.MethodPost, path: "/pipelines/x/previews", specPath: "/pipelines/{pipelineId}/previews", body: `{}`},
	{method: http.MethodGet, path: "/pipelines/x/previews/r", specPath: "/pipelines/{pipelineId}/previews/{runId}"},
	{method: http.MethodPatch, path: "/pipelines/x/defaults", specPath: "/pipelines/{pipelineId}/defaults",
		body: `{"properties":{}}`},
	{method: http.MethodGet, path: "/pipelines/x/schedules", specPath: "/pipelines/{pipelineId}/schedules"},
	{method: http.MethodPost, path: "/pipelines/x/schedules", specPath: "/pipelines/{pipelineId}/schedules",
		body: `{"cron":"0 3 * * *"}`},
	{method: http.MethodPatch, path: "/pipelines/x/schedules/s", specPath: "/pipelines/{pipelineId}/schedules/{scheduleId}",
		body: `{"enabled":true}`},
	{method: http.MethodDelete, path: "/pipelines/x/schedules/s", specPath: "/pipelines/{pipelineId}/schedules/{scheduleId}"},
	{method: http.MethodPost, path: "/pipeline-validations", specPath: "/pipeline-validations",
		body: `{"graph":{"version":1,"nodes":[],"edges":[]}}`},
}

// foldersCases are one request to every folders operation, for the 500 contract.
var foldersCases = []contractCase{
	{method: http.MethodGet, path: "/fs/directories", specPath: "/fs/directories"},
}

// failingFolders lists no folder, failing like a broken disk.
type failingFolders struct{}

func (failingFolders) List(string, fsbrowse.Options) (fsbrowse.Listing, error) {
	return fsbrowse.Listing{}, errors.New("db down")
}

// TestFoldersContractDetails checks what the contract table cannot: the
// entries, the parent, the hidden filter and the pointer of a 422.
func TestFoldersContractDetails(t *testing.T) {
	deps := newDeps(t)
	r := newTestRouter(t, deps, false)
	videos := filepath.Join(deps.filesRoot, "videos")

	type listing struct {
		Path    string `json:"path"`
		Parent  string `json:"parent"`
		Entries []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"entries"`
	}
	list := func(query string) listing {
		t.Helper()
		rec := serve(r, http.MethodGet, "/fs/directories"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: got %d: %s", query, rec.Code, rec.Body.String())
		}
		var l listing
		if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	names := func(l listing) string {
		var out []string
		for _, e := range l.Entries {
			out = append(out, e.Name)
		}
		return strings.Join(out, ",")
	}

	roots := list("")
	if len(roots.Entries) != 1 || roots.Entries[0].Path != deps.filesRoot || roots.Path != "" {
		t.Errorf("roots: got %+v, want the one root %q", roots, deps.filesRoot)
	}
	l := list("?path=" + url.QueryEscape(videos))
	if names(l) != "a,b" || l.Path != videos || l.Parent != deps.filesRoot {
		t.Errorf("videos: got %+v, want a,b under parent %q", l, deps.filesRoot)
	}
	if got := names(list("?path=" + url.QueryEscape(videos) + "&hidden=true")); got != ".hidden,a,b" {
		t.Errorf("videos with hidden: got %s, want .hidden,a,b", got)
	}
	if l.Entries[0].Path != filepath.Join(videos, "a") {
		t.Errorf("entry path: got %q", l.Entries[0].Path)
	}

	rec := serve(r, http.MethodGet, "/fs/directories?path=%2Fetc", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"/path"`) {
		t.Errorf("outside: got %d %s, want a 422 pointing at /path", rec.Code, rec.Body.String())
	}

	// The web UI's folder picker goes up to the parent on this exact detail.
	file := filepath.Join(deps.filesRoot, "clip.mkv")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = serve(r, http.MethodGet, "/fs/directories?path="+url.QueryEscape(file), "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"detail":"not a folder"`) {
		t.Errorf("a file: got %d %s, want a 422 with the detail not a folder", rec.Code, rec.Body.String())
	}
}

// failingPipelines is a pipelines module whose every call fails like a broken db.
type failingPipelines struct{}

func (failingPipelines) List(context.Context) ([]pipelines.Summary, error) {
	return nil, errors.New("db down")
}

func (failingPipelines) Get(context.Context, string) (pipelines.Pipeline, error) {
	return pipelines.Pipeline{}, errors.New("db down")
}

func (failingPipelines) Create(context.Context, pipelines.Input) (pipelines.Pipeline, error) {
	return pipelines.Pipeline{}, errors.New("db down")
}

func (failingPipelines) Update(context.Context, string, pipelines.Input) (pipelines.Pipeline, error) {
	return pipelines.Pipeline{}, errors.New("db down")
}

func (failingPipelines) Delete(context.Context, string) error { return errors.New("db down") }

func (failingPipelines) SetDefaults(context.Context, string, map[string]any) error {
	return errors.New("db down")
}

func (failingPipelines) GetPreview(context.Context, string, string) (pipelines.Preview, error) {
	return pipelines.Preview{}, errors.New("db down")
}

func (failingPipelines) Validate(pipelines.Document) (pipelines.Validation, error) {
	return pipelines.Validation{}, errors.New("db down")
}

func (failingPipelines) Catalogue() []pipelines.NodeType { return nil }

// userExampleGraph is a property feeding a source, which is re-encoded at two
// bit rates, tagged high and low, each into two containers, all saved into one
// folder.
var userExampleGraph = func() string {
	node := func(id, typ string, settings, inputs string) string {
		return `{"id":"` + id + `","type":"` + typ + `","position":{"x":0,"y":0},"settings":` + settings + `,"inputs":` + inputs + `}`
	}
	edge := func(id, from, fromPort, to, toPort string) string {
		return `{"id":"` + id + `","from":{"node":"` + from + `","port":"` + fromPort + `"},"to":{"node":"` + to + `","port":"` + toPort + `"}}`
	}
	nodes := []string{
		node("in", "property", `{"name":"in","type":"path"}`, `{}`),
		node("load", "mock.load_folder", `{"extensions":["mkv","mp4"]}`, `{}`),
		node("hi", "mock.reencode", `{"qualityMode":"fixed_bitrate","bitrate":5000,"tag":"high"}`, `{}`),
		node("lo", "mock.reencode", `{"qualityMode":"fixed_bitrate","bitrate":3000,"tag":"low"}`, `{}`),
		node("hi-mp4", "mock.container", `{"container":"mp4"}`, `{}`),
		node("hi-mkv", "mock.container", `{"container":"mkv"}`, `{}`),
		node("lo-mp4", "mock.container", `{"container":"mp4"}`, `{}`),
		node("lo-mkv", "mock.container", `{"container":"mkv"}`, `{}`),
		node("save", "mock.save_folder", `{}`, `{"folder":"/out"}`),
	}
	edges := []string{
		edge("e1", "in", "value", "load", "folder"),
		edge("e2", "load", "files", "hi", "in"),
		edge("e3", "load", "files", "lo", "in"),
		edge("e4", "hi", "out", "hi-mp4", "video_1"),
		edge("e5", "hi", "out", "hi-mkv", "video_1"),
		edge("e6", "lo", "out", "lo-mp4", "video_1"),
		edge("e7", "lo", "out", "lo-mkv", "video_1"),
		edge("e8", "hi-mp4", "out", "save", "in"),
		edge("e9", "hi-mkv", "out", "save", "in"),
		edge("e10", "lo-mp4", "out", "save", "in"),
		edge("e11", "lo-mkv", "out", "save", "in"),
	}
	return `{"version":1,"nodes":[` + strings.Join(nodes, ",") + `],"edges":[` + strings.Join(edges, ",") + `]}`
}()

// userExamplePipeline is the pipeline of userExampleGraph.
var userExamplePipeline = `{"name":"Contract","description":"user example","graph":` + userExampleGraph + `}`

// ghostEdgeGraph has a wire to a node that is not in the graph.
const ghostEdgeGraph = `{"version":1,"nodes":[` +
	`{"id":"a","type":"mock.load_folder","position":{"x":0,"y":0},"settings":{},"inputs":{}}],` +
	`"edges":[{"id":"e","from":{"node":"a","port":"files"},"to":{"node":"ghost","port":"in"}}]}`

// videoFolder returns a new folder holding movie.mkv, show.mp4 and notes.srt,
// for the load-folder node of a pipeline run or previewed in these tests.
func videoFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"movie.mkv", "show.mp4", "notes.srt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// inBody is a runs or previews body setting the property "in" to folder.
func inBody(t *testing.T, folder string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"properties": map[string]any{"in": folder}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const ghostEdgePipeline = `{"name":"Contract","graph":` + ghostEdgeGraph + `}`

// TestPipelineContractDetails checks the pieces the contract table cannot:
// Location, validity, the pointer of a document-shape 422 and the catalogue size.
func TestPipelineContractDetails(t *testing.T) {
	r := newTestRouter(t, newDeps(t), false)

	rec := serve(r, http.MethodPost, "/pipelines", `{"name":"Draft"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID    string `json:"id"`
		Valid bool   `json:"valid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if want := apiV0MountPrefix + "/pipelines/" + created.ID; rec.Header().Get("Location") != want {
		t.Errorf("Location: got %q, want %q", rec.Header().Get("Location"), want)
	}
	if created.Valid {
		t.Error("an empty pipeline must not be valid")
	}

	rec = serve(r, http.MethodPut, "/pipelines/"+created.ID, userExamplePipeline)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"valid":true`) {
		t.Errorf("user example: got %d %s, want 200 valid", rec.Code, rec.Body.String())
	}

	rec = serve(r, http.MethodPut, "/pipelines/"+created.ID, ghostEdgePipeline)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"/graph/edges/0/to/node"`) {
		t.Errorf("ghost edge: got %d %s, want a 422 pointing at /graph/edges/0/to/node", rec.Code, rec.Body.String())
	}

	rec = serve(r, http.MethodGet, "/pipeline-node-types", "")
	var cat struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Items) != 15 {
		t.Errorf("catalogue: got %d node types, want 15", len(cat.Items))
	}
}

// TestValidatePipelineContractDetails checks the answers of a validation: a
// valid graph, the problems of a broken one, the pointers of a shape 422 (the
// same as a save's) and that nothing is stored.
func TestValidatePipelineContractDetails(t *testing.T) {
	deps := newDeps(t)
	r := newTestRouter(t, deps, false)
	type validation struct {
		Valid    bool `json:"valid"`
		Problems []struct {
			Pointer string `json:"pointer"`
			Detail  string `json:"detail"`
		} `json:"problems"`
	}
	validate := func(body string) (int, validation, string) {
		t.Helper()
		rec := serve(r, http.MethodPost, "/pipeline-validations", body)
		var v validation
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, v, rec.Body.String()
	}

	code, v, body := validate(`{"graph":` + userExampleGraph + `}`)
	if code != http.StatusOK || !v.Valid || len(v.Problems) != 0 || !strings.Contains(body, `"problems":[]`) {
		t.Errorf("user example: got %d %s, want 200 valid with no problems", code, body)
	}

	broken := strings.Replace(userExampleGraph, `"qualityMode":"fixed_bitrate"`, `"qualityMode":"nope"`, 1)
	code, v, body = validate(`{"graph":` + broken + `}`)
	if code != http.StatusOK || v.Valid || len(v.Problems) == 0 || v.Problems[0].Pointer != "/graph/nodes/2/settings/qualityMode" {
		t.Errorf("broken quality mode: got %d %s, want 200 with a problem on /graph/nodes/2/settings/qualityMode", code, body)
	}

	code, _, body = validate(`{"graph":` + ghostEdgeGraph + `}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, `"/graph/edges/0/to/node"`) {
		t.Errorf("ghost edge: got %d %s, want a 422 pointing at /graph/edges/0/to/node", code, body)
	}
	code, _, body = validate(`{"graph":null}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, `"pointer":"/graph"`) {
		t.Errorf("null graph: got %d %s, want a 422 pointing at /graph", code, body)
	}

	list, err := deps.pipelines.List(context.Background())
	if err != nil || len(list) != 0 {
		t.Errorf("a validation stored a pipeline: %+v, %v", list, err)
	}
}

// TestRunPipeline runs a pipeline through the API: the Location names the run,
// a second run while the first is going is coalesced, the run completes and
// is listed under the pipeline with its log.
func TestRunPipeline(t *testing.T) {
	deps := newDeps(t)
	r := newTestRouter(t, deps, false)
	rec := serve(r, http.MethodPost, "/pipelines", userExamplePipeline)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	rec = serve(r, http.MethodPost, "/pipelines/"+p.ID+"/runs", inBody(t, videoFolder(t)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
	}
	var run struct {
		ID       string `json:"id"`
		Job      string `json:"job"`
		Pipeline string `json:"pipelineId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Job != jobs.PipelineJob || run.Pipeline != p.ID {
		t.Errorf("run = %+v", run)
	}
	if want := apiV0MountPrefix + "/job-runs/" + run.ID; rec.Header().Get("Location") != want {
		t.Errorf("Location: got %q, want %q", rec.Header().Get("Location"), want)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := deps.jobs.Run(context.Background(), run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == "complete" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not complete: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec = serve(r, http.MethodGet, "/pipelines/"+p.ID+"/runs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), run.ID) {
		t.Errorf("list: %d %s", rec.Code, rec.Body.String())
	}
	rec = serve(r, http.MethodGet, "/job-runs/"+run.ID+"/log", "")
	if !strings.Contains(rec.Body.String(), "wrote /out/movie.high.mp4") {
		t.Errorf("log: %s", rec.Body.String())
	}
}

// TestRunPipelineMissingProperty checks a run with a property that has neither
// a value nor a default is a 422 naming the property, and queues nothing.
func TestRunPipelineMissingProperty(t *testing.T) {
	r := newTestRouter(t, newDeps(t), false)
	rec := serve(r, http.MethodPost, "/pipelines", userExamplePipeline)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	rec = serve(r, http.MethodPost, "/pipelines/"+p.ID+"/runs", `{"properties":{}}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"/properties/in"`) {
		t.Fatalf("run: got %d %s, want a 422 pointing at /properties/in", rec.Code, rec.Body.String())
	}
	rec = serve(r, http.MethodGet, "/pipelines/"+p.ID+"/runs", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"id"`) {
		t.Errorf("runs: got %d %s, want none", rec.Code, rec.Body.String())
	}

	// A stored default is enough.
	rec = serve(r, http.MethodPatch, "/pipelines/"+p.ID+"/defaults", `{"properties":{"in":"/videos"}}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("set default: %d %s", rec.Code, rec.Body.String())
	}
	rec = serve(r, http.MethodPost, "/pipelines/"+p.ID+"/runs", `{"properties":{}}`)
	if rec.Code != http.StatusAccepted {
		t.Errorf("run with the default: got %d %s, want 202", rec.Code, rec.Body.String())
	}
}

// TestSetPipelineDefaults checks a stored default comes back on read, without
// touching updatedAt, and that a 422 points at the property.
func TestSetPipelineDefaults(t *testing.T) {
	r := newTestRouter(t, newDeps(t), false)
	rec := serve(r, http.MethodPost, "/pipelines", userExamplePipeline)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var before struct {
		ID        string `json:"id"`
		UpdatedAt string `json:"updatedAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	rec = serve(r, http.MethodPatch, "/pipelines/"+before.ID+"/defaults", `{"properties":{"in":"/videos"}}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("set: %d %s", rec.Code, rec.Body.String())
	}
	rec = serve(r, http.MethodGet, "/pipelines/"+before.ID, "")
	if !strings.Contains(rec.Body.String(), `"default":"/videos"`) ||
		!strings.Contains(rec.Body.String(), `"updatedAt":"`+before.UpdatedAt+`"`) {
		t.Errorf("get: %s", rec.Body.String())
	}
	rec = serve(r, http.MethodPatch, "/pipelines/"+before.ID+"/defaults", `{"properties":{"in":true}}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"/properties/in"`) {
		t.Errorf("wrong type: got %d %s, want a 422 pointing at /properties/in", rec.Code, rec.Body.String())
	}
}

// listPropertyPipeline is a pipeline whose list property exts (options mkv and
// mp4, no default) is wired into load folder's optional extensions input; the
// path property in picks the folder, whose files are saved as they are.
var listPropertyPipeline = func() string {
	node := func(id, typ string, settings, inputs string) string {
		return `{"id":"` + id + `","type":"` + typ + `","position":{"x":0,"y":0},"settings":` + settings + `,"inputs":` + inputs + `}`
	}
	edge := func(id, from, fromPort, to, toPort string) string {
		return `{"id":"` + id + `","from":{"node":"` + from + `","port":"` + fromPort + `"},"to":{"node":"` + to + `","port":"` + toPort + `"}}`
	}
	nodes := []string{
		node("in", "property", `{"name":"in","type":"path"}`, `{}`),
		node("exts", "property", `{"name":"exts","type":"list","options":["mkv","mp4"]}`, `{}`),
		node("load", "mock.load_folder", `{"extensions":["mp4"]}`, `{}`),
		node("save", "mock.save_folder", `{}`, `{"folder":"/out"}`),
	}
	edges := []string{
		edge("e1", "in", "value", "load", "folder"),
		edge("e2", "exts", "value", "load", "extensions"),
		edge("e3", "load", "files", "save", "in"),
	}
	return `{"name":"List property","graph":{"version":1,"nodes":[` + strings.Join(nodes, ",") +
		`],"edges":[` + strings.Join(edges, ",") + `]}}`
}()

// createPipeline posts the pipeline body and returns the new pipeline's id.
func createPipeline(t *testing.T, r http.Handler, body string) string {
	t.Helper()
	rec := serve(r, http.MethodPost, "/pipelines", body)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"valid":true`) {
		t.Fatalf("create: got %d %s, want a valid pipeline", rec.Code, rec.Body.String())
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// validateRequestBody checks that body matches the request schema the spec
// documents for the operation; want false checks that the schema refuses it.
func validateRequestBody(t *testing.T, doc *openapi3.T, method, specPath, body string, want bool) {
	t.Helper()
	op := doc.Paths.Value(specPath).GetOperation(method)
	if op == nil || op.RequestBody == nil {
		t.Fatalf("spec has no request body for %s %s", method, specPath)
	}
	media := op.RequestBody.Value.Content.Get("application/json")
	if media == nil || media.Schema == nil {
		t.Fatalf("spec has no JSON request schema for %s %s", method, specPath)
	}
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	err := media.Schema.Value.VisitJSON(v, openapi3.EnableJSONSchema2020())
	if want && err != nil {
		t.Errorf("%s %s: the spec refuses the body %s: %v", method, specPath, body, err)
	}
	if !want && err == nil {
		t.Errorf("%s %s: the spec accepts the body %s", method, specPath, body)
	}
}

// listCase is a request carrying a list property value and its expected answer.
type listCase struct {
	name, path, specPath, body string
	wantStatus                 int
	// wantDetail is the detail on /properties/exts of a 422.
	wantDetail string
}

// checkListCases sends each case, checks its status, the field error of a 422
// and that request and response match the spec.
func checkListCases(t *testing.T, doc *openapi3.T, r http.Handler, method string, cases []listCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			validateRequestBody(t, doc, method, tc.specPath, tc.body, true)
			rec := serve(r, method, tc.path, tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status: got %d, want %d; body: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			validateResponse(t, doc, method, tc.specPath, rec)
			if tc.wantDetail == "" {
				return
			}
			want := `{"pointer":"/properties/exts","detail":"` + tc.wantDetail + `"}`
			if !strings.Contains(rec.Body.String(), want) {
				t.Errorf("body: got %s, want the field error %s", rec.Body.String(), want)
			}
		})
	}
}

// TestSetPipelineDefaultsListProperty checks a list property's default is a
// list of strings, stored when it is a non-empty pick of the options and a 422
// on /properties/exts otherwise, and that the spec takes such bodies.
func TestSetPipelineDefaultsListProperty(t *testing.T) {
	doc := loadSpec(t)
	r := newTestRouter(t, newDeps(t), false)
	id := createPipeline(t, r, listPropertyPipeline)
	path := "/pipelines/" + id + "/defaults"
	const spec = "/pipelines/{pipelineId}/defaults"

	checkListCases(t, doc, r, http.MethodPatch, []listCase{
		{name: "a pick of the options", path: path, specPath: spec, body: `{"properties":{"exts":["mkv"]}}`,
			wantStatus: http.StatusNoContent},
		{name: "an item not among the options", path: path, specPath: spec, body: `{"properties":{"exts":["mkv","avi"]}}`,
			wantStatus: http.StatusUnprocessableEntity, wantDetail: "must be one of the options: mkv, mp4"},
		{name: "an empty pick", path: path, specPath: spec, body: `{"properties":{"exts":[]}}`,
			wantStatus: http.StatusUnprocessableEntity, wantDetail: "pick at least one"},
		{name: "a string for a list", path: path, specPath: spec, body: `{"properties":{"exts":"mkv"}}`,
			wantStatus: http.StatusUnprocessableEntity, wantDetail: "must be a list value"},
	})
	rec := serve(r, http.MethodGet, "/pipelines/"+id, "")
	if !strings.Contains(rec.Body.String(), `"default":["mkv"]`) {
		t.Errorf("get: got %s, want the stored default [\"mkv\"]", rec.Body.String())
	}
	// a list holds strings only
	validateRequestBody(t, doc, http.MethodPatch, spec, `{"properties":{"exts":[1]}}`, false)
}

// TestRunPipelineListProperty checks a run or preview value of a list property
// is a non-empty pick of its options, a 422 on /properties/exts otherwise with
// nothing queued, and that a run loads only the picked extensions.
func TestRunPipelineListProperty(t *testing.T) {
	doc := loadSpec(t)
	deps := newDeps(t)
	r := newTestRouter(t, deps, false)
	id := createPipeline(t, r, listPropertyPipeline)
	folder := videoFolder(t)
	body := func(exts any) string {
		b, err := json.Marshal(map[string]any{"properties": map[string]any{"in": folder, "exts": exts}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	runs, previews := "/pipelines/"+id+"/runs", "/pipelines/"+id+"/previews"
	const runsSpec, previewsSpec = "/pipelines/{pipelineId}/runs", "/pipelines/{pipelineId}/previews"

	checkListCases(t, doc, r, http.MethodPost, []listCase{
		{name: "run with an empty pick", path: runs, specPath: runsSpec, body: body([]string{}),
			wantStatus: http.StatusUnprocessableEntity, wantDetail: "pick at least one"},
		{name: "run with an item not among the options", path: runs, specPath: runsSpec, body: body([]string{"avi"}),
			wantStatus: http.StatusUnprocessableEntity, wantDetail: "must be one of the options: mkv, mp4"},
		{name: "run without a value or a default", path: runs, specPath: runsSpec, body: body(nil),
			wantStatus: http.StatusUnprocessableEntity},
		{name: "preview with an item not among the options", path: previews, specPath: previewsSpec,
			body: body([]string{"avi"}), wantStatus: http.StatusUnprocessableEntity,
			wantDetail: "must be one of the options: mkv, mp4"},
	})
	rec := serve(r, http.MethodGet, runs, "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"id"`) {
		t.Fatalf("runs: got %d %s, want none", rec.Code, rec.Body.String())
	}

	validateRequestBody(t, doc, http.MethodPost, runsSpec, body([]string{"mkv"}), true)
	rec = serve(r, http.MethodPost, runs, body([]string{"mkv"}))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run with a pick: got %d %s, want 202", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodPost, runsSpec, rec)
	var run struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, deps.jobs, run.ID, "complete")
	log := serve(r, http.MethodGet, "/job-runs/"+run.ID+"/log", "").Body.String()
	if !strings.Contains(log, "/out/movie") || strings.Contains(log, "/out/show") {
		t.Errorf("log: got %s, want movie.mkv written and show.mp4 left out", log)
	}
}

// TestNodeTypesOptionalInput checks the catalogue marks load folder's
// extensions input optional, leaves optional out on other ports, and offers
// the list property type with its options setting.
func TestNodeTypesOptionalInput(t *testing.T) {
	doc := loadSpec(t)
	r := newTestRouter(t, newDeps(t), false)
	rec := serve(r, http.MethodGet, "/pipeline-node-types", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("node types: got %d %s", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, "/pipeline-node-types", rec)
	var cat struct {
		Items []struct {
			ID     string           `json:"id"`
			Inputs []map[string]any `json:"inputs"`
			// Settings are compared as raw JSON.
			Settings []json.RawMessage `json:"settings"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	inputs := map[string]map[string]any{}
	settings := map[string]string{}
	for _, nt := range cat.Items {
		for _, p := range nt.Inputs {
			inputs[nt.ID+"."+p["name"].(string)] = p
		}
		for _, s := range nt.Settings {
			settings[nt.ID] += string(s)
		}
	}
	if p := inputs["mock.load_folder.extensions"]; p == nil || p["optional"] != true || p["type"] != "list" {
		t.Errorf("load folder extensions: got %v, want an optional list input", p)
	}
	if p := inputs["mock.load_folder.folder"]; p == nil || p["optional"] != nil {
		t.Errorf("load folder folder: got %v, want no optional field", p)
	}
	if s := settings["property"]; !strings.Contains(s, `"list"`) || !strings.Contains(s, `"name":"options","label":"Options","kind":"textList"`) {
		t.Errorf("property settings: got %s, want the list type and the options setting", s)
	}
}

// TestNodeTypesSettingRules checks the catalogue sends a setting's range,
// whole-number flag, show-when rule, option labels and help: Re-encode H.265's
// bitrateSmall has all but labels, its maxHeight no default and no show-when,
// its encoder and h265Profile labels and no help, as has Container's
// container; Re-encode H.264's have its own defaults, encoder, profile and
// codec in the copy help, Re-encode AV1's the same with its 0–63 quality level
// and bit depth, and none has a codec setting. Settings are keyed by node type
// and name.
func TestNodeTypesSettingRules(t *testing.T) {
	doc := loadSpec(t)
	r := newTestRouter(t, newDeps(t), false)
	rec := serve(r, http.MethodGet, "/pipeline-node-types", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("node types: got %d %s", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, "/pipeline-node-types", rec)
	var cat struct {
		Items []struct {
			ID       string            `json:"id"`
			Settings []json.RawMessage `json:"settings"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{}
	for _, nt := range cat.Items {
		for _, s := range nt.Settings {
			var named struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(s, &named); err != nil {
				t.Fatal(err)
			}
			settings[nt.ID+"/"+named.Name] = string(s)
		}
	}
	want := map[string]string{
		"mock.reencode/bitrateSmall": `{"name":"bitrateSmall","label":"Bitrate below 720p (kbps)","kind":"number",` +
			`"help":"An H.265 source already at or below this bitrate is copied, not re-encoded.","default":1500,` +
			`"required":true,"min":1,"max":1000000,"integer":true,"showWhen":{"setting":"qualityMode","values":["bitrate_by_height"]}}`,
		"mock.reencode/maxHeight": `{"name":"maxHeight","label":"Max height (px)","kind":"number",` +
			`"help":"Taller sources are downscaled (in a bitrate mode, a source that would be copied fails instead); ` +
			`empty keeps the source size.","required":false,"min":144,"max":4320,"integer":true}`,
		"mock.reencode/encoder": `{"name":"encoder","label":"Encoder","kind":"select","options":["software","vaapi","nvenc"],` +
			`"optionLabels":{"nvenc":"NVENC","software":"Software (libx265)","vaapi":"VAAPI"},"default":"vaapi","required":false}`,
		"mock.reencode/h265Profile": `{"name":"h265Profile","label":"H.265 profile","kind":"select","options":["auto","main","main10"],` +
			`"optionLabels":{"auto":"Auto","main":"Main (8-bit)","main10":"Main 10 (10-bit)"},"default":"auto","required":false}`,
		"mock.reencode_h264/bitrateSmall": `{"name":"bitrateSmall","label":"Bitrate below 720p (kbps)","kind":"number",` +
			`"help":"An H.264 source already at or below this bitrate is copied, not re-encoded.","default":2200,` +
			`"required":true,"min":1,"max":1000000,"integer":true,"showWhen":{"setting":"qualityMode","values":["bitrate_by_height"]}}`,
		"mock.reencode_h264/qualityLevel": `{"name":"qualityLevel","label":"Quality level","kind":"number",` +
			`"help":"CRF/QP, 0–51. Lower is better quality and bigger files.","default":23,` +
			`"required":true,"min":0,"max":51,"integer":true,"showWhen":{"setting":"qualityMode","values":["quality_level"]}}`,
		"mock.reencode_h264/encoder": `{"name":"encoder","label":"Encoder","kind":"select","options":["software","vaapi","nvenc"],` +
			`"optionLabels":{"nvenc":"NVENC","software":"Software (libx264)","vaapi":"VAAPI"},"default":"vaapi","required":false}`,
		"mock.reencode_h264/h264Profile": `{"name":"h264Profile","label":"H.264 profile","kind":"select",` +
			`"options":["auto","baseline","main","high"],"optionLabels":{"auto":"Auto","baseline":"Baseline (8-bit)",` +
			`"high":"High (8-bit)","main":"Main (8-bit)"},"default":"auto","required":false}`,
		"mock.reencode_av1/bitrateSmall": `{"name":"bitrateSmall","label":"Bitrate below 720p (kbps)","kind":"number",` +
			`"help":"An AV1 source already at or below this bitrate is copied, not re-encoded.","default":1000,` +
			`"required":true,"min":1,"max":1000000,"integer":true,"showWhen":{"setting":"qualityMode","values":["bitrate_by_height"]}}`,
		"mock.reencode_av1/qualityLevel": `{"name":"qualityLevel","label":"Quality level","kind":"number",` +
			`"help":"CRF/QP, 0–63. Lower is better quality and bigger files.","default":35,` +
			`"required":true,"min":0,"max":63,"integer":true,"showWhen":{"setting":"qualityMode","values":["quality_level"]}}`,
		"mock.reencode_av1/encoder": `{"name":"encoder","label":"Encoder","kind":"select","options":["software","vaapi","nvenc"],` +
			`"optionLabels":{"nvenc":"NVENC (RTX 40 and newer)","software":"Software (SVT-AV1)",` +
			`"vaapi":"VAAPI (Intel Arc, AMD RDNA3 and newer)"},` +
			`"default":"vaapi","required":false}`,
		"mock.reencode_av1/bitDepth": `{"name":"bitDepth","label":"Bit depth","kind":"select","options":["auto","8bit","10bit"],` +
			`"optionLabels":{"10bit":"10-bit","8bit":"8-bit","auto":"Auto"},"default":"auto","required":false}`,
		"mock.reencode/codec":      "",
		"mock.reencode_h264/codec": "",
		"mock.reencode_av1/codec":  "",
		"mock.container/container": `{"name":"container","label":"Container","kind":"select","options":["mp4","mkv"],` +
			`"optionLabels":{"mkv":"MKV","mp4":"MP4"},"default":"mp4","required":false}`,
	}
	for name, w := range want {
		if settings[name] != w {
			t.Errorf("%s:\n got %s\nwant %s", name, settings[name], w)
		}
	}
}

// nodeTypePorts is a catalogue entry with its ports as raw maps, so a test can
// tell an absent field from a false one.
type nodeTypePorts struct {
	ID      string           `json:"id"`
	Inputs  []map[string]any `json:"inputs"`
	Outputs []map[string]any `json:"outputs"`
}

// fetchNodeTypePorts gets the catalogue through the router, checks the answer
// against the spec and returns the ports of each node type; an empty catalogue
// fails the test.
func fetchNodeTypePorts(t *testing.T) []nodeTypePorts {
	t.Helper()
	doc := loadSpec(t)
	r := newTestRouter(t, newDeps(t), false)
	rec := serve(r, http.MethodGet, "/pipeline-node-types", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("node types: got %d %s", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, "/pipeline-node-types", rec)
	var cat struct {
		Items []nodeTypePorts `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Items) == 0 {
		t.Fatal("node types: empty catalogue")
	}
	return cat.Items
}

// TestNodeTypesErrorOutput checks the catalogue sends error on every port:
// true only on load folder's failed output, which follows its files output.
func TestNodeTypesErrorOutput(t *testing.T) {
	for _, nt := range fetchNodeTypePorts(t) {
		if nt.ID == "mock.load_folder" {
			var got []string
			for _, p := range nt.Outputs {
				got = append(got, fmt.Sprintf("%v:%v", p["name"], p["error"]))
			}
			if want := []string{"files:false", "failed:true"}; !slices.Equal(got, want) {
				t.Errorf("load folder outputs: got %v, want %v", got, want)
			}
		}
		for _, p := range append(slices.Clone(nt.Inputs), nt.Outputs...) {
			if nt.ID == "mock.load_folder" && p["name"] == "failed" {
				continue
			}
			if v, ok := p["error"]; !ok || v != false {
				t.Errorf("%s port %v: got error %v (present %v), want false", nt.ID, p["name"], v, ok)
			}
		}
	}
}

// TestNodeTypesRepeatableInputs checks the catalogue sends repeat on every
// port, true only on the repeatable stream inputs in repeatable, and that the
// answer matches the spec, where repeat is required.
func TestNodeTypesRepeatableInputs(t *testing.T) {
	// repeatable holds "<type id>.<input name>" of every repeatable input.
	repeatable := map[string]bool{
		"mock.container.video": true, "mock.container.audio": true, "mock.container.subtitle": true,
		"mock.merge.in": true,
	}
	found := 0
	for _, nt := range fetchNodeTypePorts(t) {
		for _, p := range nt.Inputs {
			want := repeatable[fmt.Sprintf("%s.%v", nt.ID, p["name"])]
			if want {
				found++
			}
			if v, ok := p["repeat"]; !ok || v != want {
				t.Errorf("%s input %v: got repeat %v (present %v), want %v", nt.ID, p["name"], v, ok, want)
			}
		}
		for _, p := range nt.Outputs {
			if v, ok := p["repeat"]; !ok || v != false {
				t.Errorf("%s output %v: got repeat %v (present %v), want false", nt.ID, p["name"], v, ok)
			}
		}
	}
	if found != len(repeatable) {
		t.Errorf("found %d of the %d repeatable inputs", found, len(repeatable))
	}
}

// TestNodeTypesTypeFrom checks the catalogue sends typeFrom "type" on the
// Merge node's in and out ports and leaves it out on every other port, and
// that the answer matches the spec.
func TestNodeTypesTypeFrom(t *testing.T) {
	// typed holds "<type id>.<in|out>.<port name>" of every port typed by a setting.
	typed := map[string]bool{"mock.merge.in.in": true, "mock.merge.out.out": true}
	found := 0
	for _, nt := range fetchNodeTypePorts(t) {
		for side, ports := range map[string][]map[string]any{"in": nt.Inputs, "out": nt.Outputs} {
			for _, p := range ports {
				v, ok := p["typeFrom"]
				if typed[fmt.Sprintf("%s.%s.%v", nt.ID, side, p["name"])] {
					found++
					if v != "type" {
						t.Errorf("%s %s port %v: got typeFrom %v, want type", nt.ID, side, p["name"], v)
					}
				} else if ok {
					t.Errorf("%s %s port %v: got typeFrom %v, want none", nt.ID, side, p["name"], v)
				}
			}
		}
	}
	if found != len(typed) {
		t.Errorf("found %d of the %d typed ports", found, len(typed))
	}
}

// heldPreviews holds every preview until release is closed or its run is
// stopped, then hands it to the pipelines module, so a stopped preview is
// stored as canceled.
type heldPreviews struct {
	jobs.PipelineExecutor
	release chan struct{}
}

func (h heldPreviews) Preview(ctx context.Context, runID, pipelineID string, props map[string]any, log *slog.Logger) error {
	select {
	case <-ctx.Done():
	case <-h.release:
	}
	return h.PipelineExecutor.Preview(ctx, runID, pipelineID, props, log)
}

// waitRunStatus polls the run until it has the status.
func waitRunStatus(t *testing.T, js *jobs.Service, id, status string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := js.Run(context.Background(), id)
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

// TestPreviewPipeline previews a pipeline through the API: the Location names
// the run, a second preview while the first is going is coalesced, a real run
// goes alongside, the preview is readable once its run ended and only under
// its pipeline, and it is no run of the pipeline.
func TestPreviewPipeline(t *testing.T) {
	doc := loadSpec(t)
	release := make(chan struct{})
	deps := newDepsWith(t, func(e jobs.PipelineExecutor) jobs.PipelineExecutor {
		return heldPreviews{PipelineExecutor: e, release: release}
	})
	r := newTestRouter(t, deps, false)
	const previewsSpec = "/pipelines/{pipelineId}/previews"
	const previewSpec = "/pipelines/{pipelineId}/previews/{runId}"
	rec := serve(r, http.MethodPost, "/pipelines", userExamplePipeline)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	other, err := deps.pipelines.Create(context.Background(), pipelines.Input{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}

	folder := videoFolder(t)
	rec = serve(r, http.MethodPost, "/pipelines/"+p.ID+"/previews", inBody(t, folder))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodPost, previewsSpec, rec)
	var run struct {
		ID       string `json:"id"`
		Job      string `json:"job"`
		Pipeline string `json:"pipelineId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Job != jobs.PreviewJob || run.Pipeline != p.ID {
		t.Errorf("run = %+v", run)
	}
	if want := apiV0MountPrefix + "/job-runs/" + run.ID; rec.Header().Get("Location") != want {
		t.Errorf("Location: got %q, want %q", rec.Header().Get("Location"), want)
	}

	rec = serve(r, http.MethodPost, "/pipelines/"+p.ID+"/previews", `{"properties":{"in":"/elsewhere"}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), run.ID) {
		t.Fatalf("second preview: got %d %s, want 200 with %s", rec.Code, rec.Body.String(), run.ID)
	}
	validateResponse(t, doc, http.MethodPost, previewsSpec, rec)

	// a real run of the pipeline is not held up by its preview
	rec = serve(r, http.MethodPost, "/pipelines/"+p.ID+"/runs", inBody(t, folder))
	if rec.Code != http.StatusAccepted || strings.Contains(rec.Body.String(), run.ID) {
		t.Fatalf("run: got %d %s, want 202 with a run of its own", rec.Code, rec.Body.String())
	}

	rec = serve(r, http.MethodGet, "/pipelines/"+p.ID+"/previews/"+run.ID, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("before the end: got %d %s, want 404", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, previewSpec, rec)
	if !strings.Contains(rec.Body.String(), "preview "+run.ID+" of pipeline "+p.ID+" not found") {
		t.Errorf("404 detail: %s", rec.Body.String())
	}

	close(release)
	waitRunStatus(t, deps.jobs, run.ID, "complete")
	rec = serve(r, http.MethodGet, "/pipelines/"+p.ID+"/previews/"+run.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, previewSpec, rec)
	var got struct {
		RunID      string `json:"runId"`
		PipelineID string `json:"pipelineId"`
		Status     string `json:"status"`
		Inputs     []struct {
			Path  string `json:"path"`
			Media struct {
				Tracks []struct {
					Kind  string `json:"kind"`
					Codec string `json:"codec"`
				} `json:"tracks"`
			} `json:"media"`
		} `json:"inputs"`
		Outputs []struct {
			Path   string `json:"path"`
			Source string `json:"source"`
			Media  struct {
				Container string `json:"container"`
			} `json:"media"`
		} `json:"outputs"`
		InputsTotal  int  `json:"inputsTotal"`
		OutputsTotal int  `json:"outputsTotal"`
		Truncated    bool `json:"truncated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.RunID != run.ID || got.PipelineID != p.ID || got.Status != "complete" || got.Truncated {
		t.Errorf("preview = %s", rec.Body.String())
	}
	if len(got.Inputs) == 0 || got.InputsTotal != len(got.Inputs) || len(got.Inputs[0].Media.Tracks) == 0 {
		t.Errorf("inputs = %+v, total %d", got.Inputs, got.InputsTotal)
	}
	for _, in := range got.Inputs {
		if filepath.Dir(in.Path) != folder || filepath.Ext(in.Path) == ".srt" {
			t.Errorf("input %s: want a video in %s", in.Path, folder)
		}
	}
	// each input re-encoded in two qualities, each into two containers
	if len(got.Outputs) != 4*len(got.Inputs) || got.OutputsTotal != len(got.Outputs) {
		t.Errorf("outputs = %+v, total %d", got.Outputs, got.OutputsTotal)
	}
	found := false
	for _, o := range got.Outputs {
		if o.Path == "/out/movie.high.mp4" {
			found = o.Source != "" && o.Media.Container == "mp4"
		}
	}
	if !found {
		t.Errorf("no /out/movie.high.mp4 with its source in %+v", got.Outputs)
	}

	// only under its own pipeline, and listed in the pipeline's runs as a
	// run of pipeline-preview
	rec = serve(r, http.MethodGet, "/pipelines/"+other.ID+"/previews/"+run.ID, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("under another pipeline: got %d, want 404", rec.Code)
	}
	rec = serve(r, http.MethodGet, "/pipelines/"+p.ID+"/runs", "")
	validateResponse(t, doc, http.MethodGet, "/pipelines/{pipelineId}/runs", rec)
	var runs struct {
		Items []struct {
			ID  string `json:"id"`
			Job string `json:"job"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, it := range runs.Items {
		listed = listed || (it.ID == run.ID && it.Job == "pipeline-preview")
	}
	if rec.Code != http.StatusOK || !listed {
		t.Errorf("runs: got %d %s, want the preview listed", rec.Code, rec.Body.String())
	}
	rec = serve(r, http.MethodGet, "/job-runs/"+run.ID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"job":"pipeline-preview"`) {
		t.Errorf("job run: got %d %s", rec.Code, rec.Body.String())
	}
}

// failedWiredPipeline loads the folder of the property "in" and saves its files
// into /out and the files that fail the probe into /failed, through
// load folder's error output failed.
var failedWiredPipeline = `{"name":"Failed wired","graph":{"version":1,"nodes":[` +
	`{"id":"in","type":"property","position":{"x":0,"y":0},"settings":{"name":"in","type":"path"},"inputs":{}},` +
	`{"id":"load","type":"mock.load_folder","position":{"x":0,"y":0},"settings":{"extensions":["mkv","mp4"]},"inputs":{}},` +
	`{"id":"save","type":"mock.save_folder","position":{"x":0,"y":0},"settings":{},"inputs":{"folder":"/out"}},` +
	`{"id":"aside","type":"mock.save_folder","position":{"x":0,"y":0},"settings":{},"inputs":{"folder":"/failed"}}],` +
	`"edges":[` +
	`{"id":"e1","from":{"node":"in","port":"value"},"to":{"node":"load","port":"folder"}},` +
	`{"id":"e2","from":{"node":"load","port":"files"},"to":{"node":"save","port":"in"}},` +
	`{"id":"e3","from":{"node":"load","port":"failed"},"to":{"node":"aside","port":"in"}}]}}`

// TestPreviewHandledError previews a pipeline whose failed output is wired
// over a folder holding a file the fake prober fails: the preview completes,
// matches the spec, and its error is handled and names the probe.
func TestPreviewHandledError(t *testing.T) {
	doc := loadSpec(t)
	deps := newDeps(t)
	r := newTestRouter(t, deps, false)
	id := createPipeline(t, r, failedWiredPipeline)
	folder := t.TempDir()
	for _, name := range []string{"broken.mkv", "movie.mkv"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	rec := serve(r, http.MethodPost, "/pipelines/"+id+"/previews", inBody(t, folder))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	var run struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, deps.jobs, run.ID, "complete")

	rec = serve(r, http.MethodGet, "/pipelines/"+id+"/previews/"+run.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, "/pipelines/{pipelineId}/previews/{runId}", rec)
	var got struct {
		Status string           `json:"status"`
		Errors []map[string]any `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "complete" || len(got.Errors) != 1 {
		t.Fatalf("preview: got %s, want complete with one error", rec.Body.String())
	}
	e := got.Errors[0]
	if msg, _ := e["message"].(string); e["handled"] != true ||
		!strings.HasPrefix(msg, filepath.Join(folder, "broken.mkv")+": ffprobe: ") {
		t.Errorf("error: got %v, want handled with an ffprobe message", e)
	}
}

// TestCanceledPreview checks a preview stopped while running is stored and
// answered as canceled.
func TestCanceledPreview(t *testing.T) {
	doc := loadSpec(t)
	deps := newDepsWith(t, func(e jobs.PipelineExecutor) jobs.PipelineExecutor {
		return heldPreviews{PipelineExecutor: e, release: make(chan struct{})}
	})
	r := newTestRouter(t, deps, false)
	ctx := context.Background()
	p, err := deps.pipelines.Create(ctx, pipelines.Input{Name: "Held"})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(r, http.MethodPut, "/pipelines/"+p.ID, userExamplePipeline)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	run, _, err := deps.jobs.RunPreview(ctx, p.ID, map[string]any{"in": videoFolder(t)})
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, deps.jobs, run.ID, "running")
	if rec := serve(r, http.MethodPost, "/job-runs/"+run.ID+"/cancel", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body.String())
	}
	waitRunStatus(t, deps.jobs, run.ID, "canceled")
	rec = serve(r, http.MethodGet, "/pipelines/"+p.ID+"/previews/"+run.ID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"canceled"`) {
		t.Fatalf("get: got %d %s, want 200 canceled", rec.Code, rec.Body.String())
	}
	validateResponse(t, doc, http.MethodGet, "/pipelines/{pipelineId}/previews/{runId}", rec)
}
