package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/AndresBott/videoconv/internal/jobs"
	"github.com/AndresBott/videoconv/internal/pipelines"
	fg "github.com/AndresBott/videoconv/libs/flowgraph"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// PipelinesService is what the pipelines handler needs from the internal/pipelines module.
type PipelinesService interface {
	List(ctx context.Context) ([]pipelines.Summary, error)
	Get(ctx context.Context, id string) (pipelines.Pipeline, error)
	Create(ctx context.Context, in pipelines.Input) (pipelines.Pipeline, error)
	Update(ctx context.Context, id string, in pipelines.Input) (pipelines.Pipeline, error)
	Delete(ctx context.Context, id string) error
	SetDefaults(ctx context.Context, id string, values map[string]any) error
	GetPreview(ctx context.Context, pipelineID, runID string) (pipelines.Preview, error)
	Validate(doc pipelines.Document) (pipelines.Validation, error)
	Catalogue() []pipelines.NodeType
}

// PipelineRunsService is what the pipelines handler needs from the
// internal/jobs module to run pipelines and list their runs.
type PipelineRunsService interface {
	RunPipeline(ctx context.Context, pipelineID string, props map[string]any) (jobs.Run, bool, error)
	RunPreview(ctx context.Context, pipelineID string, props map[string]any) (jobs.Run, bool, error)
	PipelineRuns(ctx context.Context, pipelineID string) ([]jobs.Run, error)
	LatestPipelineRuns(ctx context.Context) (map[string]jobs.Run, error)
	PipelineSchedules(ctx context.Context, pipelineID string) ([]jobs.Schedule, error)
	AddPipelineSchedule(ctx context.Context, pipelineID string, in jobs.ScheduleInput) (jobs.Schedule, error)
	UpdatePipelineSchedule(ctx context.Context, pipelineID, id string, p jobs.SchedulePatch) (jobs.Schedule, error)
	DeletePipelineSchedule(ctx context.Context, pipelineID, id string) error
	DeletePipelineSchedules(ctx context.Context, pipelineID string) error
}

// PipelinesHandler translates the /pipelines and /pipeline-node-types HTTP API
// into calls to the pipelines module, and a pipeline's runs into calls to the
// jobs module.
type PipelinesHandler struct {
	Pipelines PipelinesService
	Runs      PipelineRunsService
	Problems  *problemjson.Writer
	Logger    *slog.Logger
}

// pipelineRunRequest is schema PipelineRunInput.
type pipelineRunRequest struct {
	Properties map[string]any `json:"properties"`
}

// pipelineDefaultsRequest is schema PipelineDefaultsInput.
type pipelineDefaultsRequest struct {
	Properties map[string]any `json:"properties"`
}

// pipelineRequest is schemas PipelineCreate and PipelineUpdate.
type pipelineRequest struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Graph       *graphDocument `json:"graph"`
}

// pipelineValidationRequest is schema PipelineValidationInput.
type pipelineValidationRequest struct {
	Graph *graphDocument `json:"graph"`
}

// pipelineValidationResponse is schema PipelineValidation.
type pipelineValidationResponse struct {
	Valid    bool           `json:"valid"`
	Problems []graphProblem `json:"problems"`
}

// graphDocument is schema Graph.
type graphDocument struct {
	Version int         `json:"version"`
	Nodes   []graphNode `json:"nodes"`
	Edges   []graphEdge `json:"edges"`
}

type graphNode struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Position position       `json:"position"`
	Settings map[string]any `json:"settings"`
	Inputs   map[string]any `json:"inputs"`
}

type position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type graphEdge struct {
	ID   string  `json:"id"`
	From portRef `json:"from"`
	To   portRef `json:"to"`
}

type portRef struct {
	Node string `json:"node"`
	Port string `json:"port"`
}

// graphProblem is schema GraphProblem.
type graphProblem struct {
	Pointer string `json:"pointer"`
	Detail  string `json:"detail"`
}

// pipelineResponse is schema Pipeline.
type pipelineResponse struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Graph       graphDocument    `json:"graph"`
	Valid       bool             `json:"valid"`
	Problems    []graphProblem   `json:"problems"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
	LastRun     *lastRunResponse `json:"lastRun,omitempty"`
}

// lastRunResponse is schema PipelineLastRun.
type lastRunResponse struct {
	ID      string     `json:"id"`
	Status  string     `json:"status"`
	EndedAt *time.Time `json:"endedAt,omitempty"`
}

// pipelineSummaryResponse is schema PipelineSummary.
type pipelineSummaryResponse struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	NodeCount   int              `json:"nodeCount"`
	Valid       bool             `json:"valid"`
	UpdatedAt   time.Time        `json:"updatedAt"`
	LastRun     *lastRunResponse `json:"lastRun,omitempty"`
}

// pipelineScheduleListResponse is schema PipelineScheduleList.
type pipelineScheduleListResponse struct {
	Items []scheduleResponse `json:"items"`
}

type pipelineListResponse struct {
	Items []pipelineSummaryResponse `json:"items"`
}

// nodeTypeResponse is schema NodeType.
type nodeTypeResponse struct {
	ID       string                `json:"id"`
	Label    string                `json:"label"`
	Category string                `json:"category"`
	Role     string                `json:"role"`
	Inputs   []nodePortResponse    `json:"inputs"`
	Outputs  []nodePortResponse    `json:"outputs"`
	Settings []nodeSettingResponse `json:"settings"`
}

type nodePortResponse struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Type   string `json:"type"`
	Stream bool   `json:"stream"`
	// Optional is sent only when true, so the ports of older catalogues read the same.
	Optional bool `json:"optional,omitempty"`
	// Error is required, so it is sent on every port, false included.
	Error bool `json:"error"`
	// Repeat is required, so it is sent on every port, false included.
	Repeat bool `json:"repeat"`
	// TypeFrom is sent only on a port typed by a setting.
	TypeFrom string `json:"typeFrom,omitempty"`
}

type nodeSettingResponse struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Options []string `json:"options,omitempty"`
	// OptionLabels and Help are sent only when set; they are for display,
	// values stay the raw options.
	OptionLabels map[string]string `json:"optionLabels,omitempty"`
	Help         string            `json:"help,omitempty"`
	Default      any               `json:"default,omitempty"`
	Required     bool              `json:"required"`
	// Min, Max, Integer and ShowWhen are sent only when set, so a setting
	// without rules reads as before.
	Min      *float64                     `json:"min,omitempty"`
	Max      *float64                     `json:"max,omitempty"`
	Integer  bool                         `json:"integer,omitempty"`
	ShowWhen *nodeSettingShowWhenResponse `json:"showWhen,omitempty"`
}

type nodeSettingShowWhenResponse struct {
	Setting string   `json:"setting"`
	Values  []string `json:"values"`
}

type nodeTypeListResponse struct {
	Items []nodeTypeResponse `json:"items"`
}

func (req pipelineRequest) toInput() pipelines.Input {
	in := pipelines.Input{Name: req.Name, Description: req.Description}
	if req.Graph == nil {
		in.Graph = pipelines.Document{Version: pipelines.DocVersion}
		return in
	}
	in.Graph = req.Graph.toDocument()
	return in
}

func (g graphDocument) toDocument() pipelines.Document {
	doc := pipelines.Document{Version: g.Version}
	for _, n := range g.Nodes {
		doc.Nodes = append(doc.Nodes, pipelines.DocNode{
			ID: n.ID, Type: n.Type, Position: pipelines.Position{X: n.Position.X, Y: n.Position.Y},
			Settings: n.Settings, Inputs: n.Inputs,
		})
	}
	for _, e := range g.Edges {
		doc.Edges = append(doc.Edges, pipelines.DocEdge{
			ID:   e.ID,
			From: pipelines.PortRef{Node: e.From.Node, Port: e.From.Port},
			To:   pipelines.PortRef{Node: e.To.Node, Port: e.To.Port},
		})
	}
	return doc
}

func toGraphDocument(doc pipelines.Document) graphDocument {
	g := graphDocument{
		Version: doc.Version,
		Nodes:   make([]graphNode, 0, len(doc.Nodes)),
		Edges:   make([]graphEdge, 0, len(doc.Edges)),
	}
	for _, n := range doc.Nodes {
		settings, inputs := n.Settings, n.Inputs
		if settings == nil {
			settings = map[string]any{}
		}
		if inputs == nil {
			inputs = map[string]any{}
		}
		g.Nodes = append(g.Nodes, graphNode{
			ID: n.ID, Type: n.Type, Position: position{X: n.Position.X, Y: n.Position.Y},
			Settings: settings, Inputs: inputs,
		})
	}
	for _, e := range doc.Edges {
		g.Edges = append(g.Edges, graphEdge{
			ID:   e.ID,
			From: portRef{Node: e.From.Node, Port: e.From.Port},
			To:   portRef{Node: e.To.Node, Port: e.To.Port},
		})
	}
	return g
}

func toGraphProblems(probs []pipelines.Problem) []graphProblem {
	out := make([]graphProblem, 0, len(probs))
	for _, pr := range probs {
		out = append(out, graphProblem{Pointer: pr.Pointer, Detail: pr.Msg})
	}
	return out
}

func toPipelineResponse(p pipelines.Pipeline) pipelineResponse {
	return pipelineResponse{
		ID: p.ID, Name: p.Name, Description: p.Description, Graph: toGraphDocument(p.Graph),
		Valid: p.Valid, Problems: toGraphProblems(p.Problems), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// toLastRunResponse maps a pipeline's latest run; nil when it has none.
func toLastRunResponse(run jobs.Run, ok bool) *lastRunResponse {
	if !ok {
		return nil
	}
	return &lastRunResponse{ID: run.ID, Status: run.Status, EndedAt: optionalTime(run.EndedAt)}
}

// withLastRun answers the pipeline with its latest run.
func (h *PipelinesHandler) withLastRun(ctx context.Context, p pipelines.Pipeline) (pipelineResponse, error) {
	latest, err := h.Runs.LatestPipelineRuns(ctx)
	if err != nil {
		return pipelineResponse{}, err
	}
	resp := toPipelineResponse(p)
	run, ok := latest[p.ID]
	resp.LastRun = toLastRunResponse(run, ok)
	return resp, nil
}

func toNodePorts(ports []fg.Port) []nodePortResponse {
	out := make([]nodePortResponse, 0, len(ports))
	for _, p := range ports {
		out = append(out, nodePortResponse{Name: p.Name, Label: p.Label, Type: p.Type, Stream: p.Stream,
			Optional: p.Optional, Error: p.Error, Repeat: p.Repeat, TypeFrom: p.TypeFrom})
	}
	return out
}

func toNodeTypeResponse(nt pipelines.NodeType) nodeTypeResponse {
	settings := make([]nodeSettingResponse, 0, len(nt.Settings))
	for _, s := range nt.Settings {
		var showWhen *nodeSettingShowWhenResponse
		if s.ShowWhen != nil {
			showWhen = &nodeSettingShowWhenResponse{Setting: s.ShowWhen.Setting, Values: s.ShowWhen.Values}
		}
		settings = append(settings, nodeSettingResponse{
			Name: s.Name, Label: s.Label, Kind: string(s.Kind), Options: s.Options,
			OptionLabels: s.OptionLabels, Help: s.Help,
			Default: s.Default, Required: s.Required,
			Min: s.Min, Max: s.Max, Integer: s.Integer, ShowWhen: showWhen,
		})
	}
	return nodeTypeResponse{
		ID: nt.ID, Label: nt.Label, Category: nt.Category, Role: string(nt.Role),
		Inputs: toNodePorts(nt.Inputs), Outputs: toNodePorts(nt.Outputs), Settings: settings,
	}
}

// List handles GET /pipelines.
func (h *PipelinesHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Pipelines.List(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	latest, err := h.Runs.LatestPipelineRuns(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp := pipelineListResponse{Items: make([]pipelineSummaryResponse, 0, len(list))}
	for _, s := range list {
		run, ok := latest[s.ID]
		resp.Items = append(resp.Items, pipelineSummaryResponse{
			ID: s.ID, Name: s.Name, Description: s.Description, NodeCount: s.NodeCount,
			Valid: s.Valid, UpdatedAt: s.UpdatedAt, LastRun: toLastRunResponse(run, ok),
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// Create handles POST /pipelines.
func (h *PipelinesHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req pipelineRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	p, err := h.Pipelines.Create(r.Context(), req.toInput())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Location", r.URL.Path+"/"+p.ID)
	writeJSON(w, http.StatusCreated, toPipelineResponse(p))
}

// Get handles GET /pipelines/{pipelineId}.
func (h *PipelinesHandler) Get(w http.ResponseWriter, r *http.Request) {
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp, err := h.withLastRun(r.Context(), p)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// Update handles PUT /pipelines/{pipelineId}: a full replace.
func (h *PipelinesHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req pipelineRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	if req.Graph == nil {
		h.writeGraphRequired(w, r)
		return
	}
	p, err := h.Pipelines.Update(r.Context(), mux.Vars(r)["pipelineId"], req.toInput())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp, err := h.withLastRun(r.Context(), p)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// Delete handles DELETE /pipelines/{pipelineId}: the pipeline, then its
// schedules. The pipeline is gone once the first step succeeds, so a failing
// second step is logged and still a 204; the startup sweep of app/cmd removes
// the schedules left over.
func (h *PipelinesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["pipelineId"]
	if err := h.Pipelines.Delete(r.Context(), id); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.Runs.DeletePipelineSchedules(r.Context(), id); err != nil {
		h.Logger.Error("delete pipeline schedules", slog.String("pipeline", id), slog.String("error", err.Error()))
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetDefaults handles PATCH /pipelines/{pipelineId}/defaults: 204 once the
// given property defaults are stored.
func (h *PipelinesHandler) SetDefaults(w http.ResponseWriter, r *http.Request) {
	var req pipelineDefaultsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	if req.Properties == nil {
		h.Problems.WriteValidation(w, r, "invalid defaults: properties: is required",
			problemjson.FieldError{Pointer: "/properties", Detail: "is required"})
		return
	}
	if err := h.Pipelines.SetDefaults(r.Context(), mux.Vars(r)["pipelineId"], req.Properties); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Run handles POST /pipelines/{pipelineId}/runs: 202 with a new run, 200 with
// the pipeline's run already waiting or running, 422 when the pipeline has
// problems or a property would have no value or a wrong-typed one
// (pipelines.Pipeline.CheckProperties).
func (h *PipelinesHandler) Run(w http.ResponseWriter, r *http.Request) {
	h.queue(w, r, "running", h.Runs.RunPipeline)
}

// Preview handles POST /pipelines/{pipelineId}/previews: as Run, but the run
// is a preview (a run of the hidden job pipeline-preview), one per pipeline
// independent of its real runs.
func (h *PipelinesHandler) Preview(w http.ResponseWriter, r *http.Request) {
	h.queue(w, r, "previewing", h.Runs.RunPreview)
}

// queue answers a request to run the pipeline in some way: it decodes the
// PipelineRunInput body, checks the pipeline is runnable with its property
// values (checkRunnable) and queues it with enqueue: 202 with the new run and
// its Location, or 200 with the run enqueue reused. action names what the
// run does in the 422 of an invalid pipeline.
func (h *PipelinesHandler) queue(w http.ResponseWriter, r *http.Request, action string,
	enqueue func(ctx context.Context, pipelineID string, props map[string]any) (jobs.Run, bool, error),
) {
	var req pipelineRunRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	p, ok := h.checkRunnable(w, r, action, req.Properties)
	if !ok {
		return
	}
	run, reused, err := enqueue(r.Context(), p.ID, req.Properties)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if reused {
		writeJSON(w, http.StatusOK, toRunResponse(run))
		return
	}
	prefix, _, _ := strings.Cut(r.URL.Path, "/pipelines/")
	w.Header().Set("Location", prefix+"/job-runs/"+run.ID)
	writeJSON(w, http.StatusAccepted, toRunResponse(run))
}

// checkRunnable returns the pipeline of the request when it is valid and
// every property has a usable value among props and the defaults; otherwise
// it writes the 404 or 422 and returns false.
func (h *PipelinesHandler) checkRunnable(w http.ResponseWriter, r *http.Request, action string,
	props map[string]any,
) (pipelines.Pipeline, bool) {
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return pipelines.Pipeline{}, false
	}
	if !p.Valid {
		h.Problems.WriteValidation(w, r, "pipeline has problems; fix them in the editor before "+action+" it",
			problemjson.FieldError{Pointer: "/graph", Detail: "the pipeline is not valid"})
		return pipelines.Pipeline{}, false
	}
	if err := p.CheckProperties(props); err != nil {
		h.writeError(w, r, err)
		return pipelines.Pipeline{}, false
	}
	return p, true
}

// GetPreview handles GET /pipelines/{pipelineId}/previews/{runId}: the stored
// preview, a 404 while there is none (not stored yet, which happens at the end
// of the preview, or the run never reached the preview, belongs to another
// pipeline or is unknown).
func (h *PipelinesHandler) GetPreview(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	pv, err := h.Pipelines.GetPreview(r.Context(), vars["pipelineId"], vars["runId"])
	if errors.Is(err, pipelines.ErrNotFound) {
		h.Problems.Write(w, r, http.StatusNotFound, problemjson.SlugNotFound,
			"preview "+vars["runId"]+" of pipeline "+vars["pipelineId"]+" not found")
		return
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPreviewResponse(pv))
}

// ListRuns handles GET /pipelines/{pipelineId}/runs.
func (h *PipelinesHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	list, err := h.Runs.PipelineRuns(r.Context(), p.ID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp := runListResponse{Items: make([]runResponse, 0, len(list))}
	for _, run := range list {
		resp.Items = append(resp.Items, toRunResponse(run))
	}
	writeJSON(w, http.StatusOK, resp)
}

// ListSchedules handles GET /pipelines/{pipelineId}/schedules.
func (h *PipelinesHandler) ListSchedules(w http.ResponseWriter, r *http.Request) {
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	list, err := h.Runs.PipelineSchedules(r.Context(), p.ID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp := pipelineScheduleListResponse{Items: make([]scheduleResponse, 0, len(list))}
	for _, s := range list {
		resp.Items = append(resp.Items, toScheduleResponse(s))
	}
	writeJSON(w, http.StatusOK, resp)
}

// CreateSchedule handles POST /pipelines/{pipelineId}/schedules.
func (h *PipelinesHandler) CreateSchedule(w http.ResponseWriter, r *http.Request) {
	var req scheduleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	in := jobs.ScheduleInput{Cron: req.Cron, Enabled: true}
	if req.Enabled != nil {
		in.Enabled = *req.Enabled
	}
	s, err := h.Runs.AddPipelineSchedule(r.Context(), p.ID, in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Location", r.URL.Path+"/"+s.ID)
	writeJSON(w, http.StatusCreated, toScheduleResponse(s))
}

// UpdateSchedule handles PATCH /pipelines/{pipelineId}/schedules/{scheduleId}.
func (h *PipelinesHandler) UpdateSchedule(w http.ResponseWriter, r *http.Request) {
	var req schedulePatchRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	s, err := h.Runs.UpdatePipelineSchedule(r.Context(), p.ID, mux.Vars(r)["scheduleId"],
		jobs.SchedulePatch{Cron: req.Cron, Enabled: req.Enabled})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toScheduleResponse(s))
}

// DeleteSchedule handles DELETE /pipelines/{pipelineId}/schedules/{scheduleId}.
func (h *PipelinesHandler) DeleteSchedule(w http.ResponseWriter, r *http.Request) {
	p, err := h.Pipelines.Get(r.Context(), mux.Vars(r)["pipelineId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.Runs.DeletePipelineSchedule(r.Context(), p.ID, mux.Vars(r)["scheduleId"]); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeGraphRequired answers the 422 of a body without a graph.
func (h *PipelinesHandler) writeGraphRequired(w http.ResponseWriter, r *http.Request) {
	h.Problems.WriteValidation(w, r, "invalid pipeline: graph: graph is required",
		problemjson.FieldError{Pointer: "/graph", Detail: "graph is required"})
}

// Validate handles POST /pipeline-validations: the validity and problems of a
// graph, which is not stored.
func (h *PipelinesHandler) Validate(w http.ResponseWriter, r *http.Request) {
	var req pipelineValidationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	if req.Graph == nil {
		h.writeGraphRequired(w, r)
		return
	}
	v, err := h.Pipelines.Validate(req.Graph.toDocument())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pipelineValidationResponse{Valid: v.Valid, Problems: toGraphProblems(v.Problems)})
}

// NodeTypes handles GET /pipeline-node-types.
func (h *PipelinesHandler) NodeTypes(w http.ResponseWriter, _ *http.Request) {
	cat := h.Pipelines.Catalogue()
	resp := nodeTypeListResponse{Items: make([]nodeTypeResponse, 0, len(cat))}
	for _, nt := range cat {
		resp.Items = append(resp.Items, toNodeTypeResponse(nt))
	}
	writeJSON(w, http.StatusOK, resp)
}

// writeError maps every internal/pipelines error, and the internal/jobs
// errors of a pipeline's runs and schedules, onto its problem.
func (h *PipelinesHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *pipelines.ValidationError
	var jverr *jobs.ValidationError
	switch {
	case errors.Is(err, pipelines.ErrNotFound):
		h.Problems.Write(w, r, http.StatusNotFound, problemjson.SlugNotFound,
			"pipeline "+mux.Vars(r)["pipelineId"]+" not found")
	case errors.Is(err, jobs.ErrScheduleNotFound):
		h.Problems.Write(w, r, http.StatusNotFound, problemjson.SlugNotFound,
			"pipeline schedule "+mux.Vars(r)["scheduleId"]+" not found")
	case errors.Is(err, jobs.ErrTooManySchedules):
		h.Problems.Write(w, r, http.StatusUnprocessableEntity, problemjson.SlugValidationError,
			"a pipeline has at most "+strconv.Itoa(jobs.MaxSchedulesPerPipeline)+" schedules")
	case errors.As(err, &jverr):
		h.Problems.WriteValidation(w, r, jverr.Error(),
			problemjson.FieldError{Pointer: "/" + jverr.Field, Detail: jverr.Msg})
	case errors.Is(err, jobs.ErrQueueFull):
		h.Problems.Write(w, r, http.StatusTooManyRequests, SlugQueueFull, "the job queue is full, try again later")
	case errors.As(err, &verr):
		fields := make([]problemjson.FieldError, 0, len(verr.Errors))
		for _, f := range verr.Errors {
			fields = append(fields, problemjson.FieldError{Pointer: "/" + f.Field, Detail: f.Msg})
		}
		h.Problems.WriteValidation(w, r, verr.Error(), fields...)
	default:
		h.Logger.Error("pipelines handler", slog.String("path", r.URL.Path), slog.String("error", err.Error()))
		h.Problems.Write(w, r, http.StatusInternalServerError, problemjson.SlugInternal, "unexpected error")
	}
}
