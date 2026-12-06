package router

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/AndresBott/videoconv/app/router/handlers"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// apiV0MountPrefix is the base of the API; it matches the `servers` entry of
// docs/openapi/api-v0.yaml, whose paths are relative to it.
const apiV0MountPrefix = "/api/v0"

// apiPathPrefix is the part of the URL space that belongs to the API: an
// unknown path under it is a problem+json 404, never the web UI.
const apiPathPrefix = "/api"

// problemBaseURI namespaces the Type of every problem+json body. It is opaque,
// never fetched by clients; only the trailing slug is meaningful.
const problemBaseURI = "https://videoconv.local/probs"

const slugMethodNotAllowed = "method_not_allowed"

// newProblems returns the problem+json Writer. production masks the bodies:
// no internal detail reaches the client. Every problem carries the request id
// as its reference and is logged unmasked by logProblem, so a masked answer a
// user reports can be traced to its detail.
func newProblems(production bool, logger *slog.Logger) (*problemjson.Writer, error) {
	mode := problemjson.ModeDev
	if production {
		mode = problemjson.ModeMasked
	}
	return problemjson.New(problemjson.Cfg{
		BaseURI: problemBaseURI,
		Titles: map[string]string{
			handlers.SlugBadRequest: "Bad request",
			handlers.SlugQueueFull:  "Job queue full",
			slugMethodNotAllowed:    "Method not allowed",
		},
		Mode:      mode,
		RequestID: requestID,
		OnProblem: logProblem(logger),
	})
}

// logProblem logs every problem with its full, unmasked detail: at error for a
// 5xx, at info otherwise. The reference matches the req-id of the request log
// line and the reference in the body the client got.
func logProblem(logger *slog.Logger) func(*http.Request, problemjson.Problem) {
	return func(r *http.Request, p problemjson.Problem) {
		attrs := []slog.Attr{
			slog.Int("status", p.Status),
			slog.String("type", p.Type),
			slog.String("detail", p.Detail),
			slog.String("url", r.URL.EscapedPath()),
			slog.String("reference", p.Reference),
		}
		for _, f := range p.Errors {
			attrs = append(attrs, slog.String("field "+f.Pointer, f.Detail))
		}
		if p.Reason != "" {
			attrs = append(attrs, slog.String("reason", p.Reason))
		}
		if p.Err != nil {
			attrs = append(attrs, slog.String("error", p.Err.Error()))
		}
		level := slog.LevelInfo
		if p.Status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		logger.LogAttrs(r.Context(), level, "problem", attrs...)
	}
}

// apiMount registers each API route under /api/v0.
//
// Routes are registered on the root router with the full path instead of on a
// PathPrefix subrouter: subroutes inherit the prefix matcher, and when a later
// subroute's prefix matches, gorilla/mux drops the "method mismatch" of an
// earlier one, so a wrong method ends up as 404 instead of 405.
type apiMount struct {
	r *mux.Router
}

// handle mounts a route. The API has no authentication: videoconv is a
// single-user app, run behind your own network boundary.
func (m apiMount) handle(method, path string, h http.Handler) {
	m.r.Path(apiV0MountPrefix + path).Methods(method).Handler(h)
}

// attachApiV0 mounts the /api/v0 routes. Every route here must be documented in
// docs/openapi/api-v0.yaml; TestOpenAPICoversAllRoutes enforces it.
func attachApiV0(m apiMount, cfg Cfg, problems *problemjson.Writer, logger *slog.Logger) {
	m.handle(http.MethodGet, "/info", handlers.InfoHandler())

	jh := &handlers.JobsHandler{Jobs: cfg.Jobs, Problems: problems, Logger: logger}
	m.handle(http.MethodGet, "/jobs", http.HandlerFunc(jh.List))
	m.handle(http.MethodPost, "/jobs/{jobName}/runs", http.HandlerFunc(jh.RunJob))
	m.handle(http.MethodPost, "/jobs/{jobName}/schedules", http.HandlerFunc(jh.CreateSchedule))
	m.handle(http.MethodPatch, "/jobs/{jobName}/schedules/{scheduleId}", http.HandlerFunc(jh.UpdateSchedule))
	m.handle(http.MethodDelete, "/jobs/{jobName}/schedules/{scheduleId}", http.HandlerFunc(jh.DeleteSchedule))
	m.handle(http.MethodGet, "/job-runs", http.HandlerFunc(jh.ListRuns))
	m.handle(http.MethodGet, "/job-runs/{runId}", http.HandlerFunc(jh.GetRun))
	m.handle(http.MethodPost, "/job-runs/{runId}/cancel", http.HandlerFunc(jh.CancelRun))
	m.handle(http.MethodGet, "/job-runs/{runId}/log", http.HandlerFunc(jh.RunLog))

	ph := &handlers.ProfilesHandler{Profiles: cfg.Profiles, Problems: problems, Logger: logger}
	m.handle(http.MethodGet, "/profiles", http.HandlerFunc(ph.List))
	m.handle(http.MethodPost, "/profiles", http.HandlerFunc(ph.Create))
	m.handle(http.MethodGet, "/profiles/{profileId}", http.HandlerFunc(ph.Get))
	m.handle(http.MethodPut, "/profiles/{profileId}", http.HandlerFunc(ph.Update))
	m.handle(http.MethodDelete, "/profiles/{profileId}", http.HandlerFunc(ph.Delete))

	pl := &handlers.PipelinesHandler{Pipelines: cfg.Pipelines, Runs: cfg.Jobs, Problems: problems, Logger: logger}
	m.handle(http.MethodGet, "/pipelines", http.HandlerFunc(pl.List))
	m.handle(http.MethodPost, "/pipelines", http.HandlerFunc(pl.Create))
	m.handle(http.MethodGet, "/pipelines/{pipelineId}", http.HandlerFunc(pl.Get))
	m.handle(http.MethodPut, "/pipelines/{pipelineId}", http.HandlerFunc(pl.Update))
	m.handle(http.MethodDelete, "/pipelines/{pipelineId}", http.HandlerFunc(pl.Delete))
	m.handle(http.MethodPost, "/pipelines/{pipelineId}/runs", http.HandlerFunc(pl.Run))
	m.handle(http.MethodGet, "/pipelines/{pipelineId}/runs", http.HandlerFunc(pl.ListRuns))
	m.handle(http.MethodPost, "/pipelines/{pipelineId}/previews", http.HandlerFunc(pl.Preview))
	m.handle(http.MethodGet, "/pipelines/{pipelineId}/previews/{runId}", http.HandlerFunc(pl.GetPreview))
	m.handle(http.MethodPatch, "/pipelines/{pipelineId}/defaults", http.HandlerFunc(pl.SetDefaults))
	m.handle(http.MethodGet, "/pipelines/{pipelineId}/schedules", http.HandlerFunc(pl.ListSchedules))
	m.handle(http.MethodPost, "/pipelines/{pipelineId}/schedules", http.HandlerFunc(pl.CreateSchedule))
	m.handle(http.MethodPatch, "/pipelines/{pipelineId}/schedules/{scheduleId}", http.HandlerFunc(pl.UpdateSchedule))
	m.handle(http.MethodDelete, "/pipelines/{pipelineId}/schedules/{scheduleId}", http.HandlerFunc(pl.DeleteSchedule))
	m.handle(http.MethodGet, "/pipeline-node-types", http.HandlerFunc(pl.NodeTypes))
	m.handle(http.MethodPost, "/pipeline-validations", http.HandlerFunc(pl.Validate))

	fh := &handlers.FoldersHandler{Folders: cfg.Folders, Problems: problems, Logger: logger}
	m.handle(http.MethodGet, "/fs/directories", http.HandlerFunc(fh.List))
}

// isAPIPath reports whether the request targets the API URL space.
func isAPIPath(r *http.Request) bool {
	return r.URL.Path == apiPathPrefix || strings.HasPrefix(r.URL.Path, apiPathPrefix+"/")
}

// notFound answers unknown routes with problem+json on the API, and plain text elsewhere.
func notFound(problems *problemjson.Writer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r) {
			problems.Write(w, r, http.StatusNotFound, problemjson.SlugNotFound, "no such endpoint")
			return
		}
		http.NotFound(w, r)
	})
}

// methodNotAllowed answers a wrong method with problem+json on the API, and plain text elsewhere.
func methodNotAllowed(problems *problemjson.Writer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r) {
			problems.Write(w, r, http.StatusMethodNotAllowed, slugMethodNotAllowed, r.Method+" is not allowed on this endpoint")
			return
		}
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	})
}
