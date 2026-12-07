package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// PipelineInput is the writable part of a pipeline. POST may omit Graph (an
// empty one is stored); PUT requires it.
type PipelineInput struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Graph       *Graph `json:"graph,omitempty"`
}

// Pipeline is a stored pipeline with its graph and the problems found on read.
type Pipeline struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Graph       Graph          `json:"graph"`
	Valid       bool           `json:"valid"`
	Problems    []GraphProblem `json:"problems"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	// LastRun is the pipeline's latest run; nil when it never ran or its runs
	// left the server's history.
	LastRun *PipelineLastRun `json:"lastRun,omitempty"`
}

// PipelineSummary is a pipeline as listed, without its graph.
type PipelineSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	NodeCount   int       `json:"nodeCount"`
	Valid       bool      `json:"valid"`
	UpdatedAt   time.Time `json:"updatedAt"`
	// LastRun is the pipeline's latest run; nil when it never ran or its runs
	// left the server's history.
	LastRun *PipelineLastRun `json:"lastRun,omitempty"`
}

// PipelineLastRun is a pipeline's latest run, in short; follow it with JobRun.
type PipelineLastRun struct {
	ID string `json:"id"`
	// Status is waiting, running, complete, failed, panicked, canceled or cancel_error.
	Status string `json:"status"`
	// EndedAt is nil until the run ends.
	EndedAt *time.Time `json:"endedAt,omitempty"`
}

// PipelinePreview is what a preview run found: the input files and the files
// the pipeline would write, with their media. Each list holds at most 1000
// entries; InputsTotal and OutputsTotal count what was found, and Truncated
// tells that a list was cut.
type PipelinePreview struct {
	RunID      string `json:"runId"`
	PipelineID string `json:"pipelineId"`
	// Status is complete, failed or canceled.
	Status string `json:"status"`
	// Error is why a failed preview failed; empty otherwise.
	Error        string             `json:"error,omitempty"`
	CreatedAt    time.Time          `json:"createdAt"`
	Inputs       []PreviewFile      `json:"inputs"`
	Outputs      []PreviewFile      `json:"outputs"`
	InputsTotal  int                `json:"inputsTotal"`
	OutputsTotal int                `json:"outputsTotal"`
	Truncated    bool               `json:"truncated"`
	Errors       []PreviewItemError `json:"errors"`
}

// PreviewFile is an input file a preview found, or a file it would write.
type PreviewFile struct {
	Path string `json:"path"`
	// Source is the input an output comes from; empty on inputs.
	Source string    `json:"source,omitempty"`
	Media  MediaInfo `json:"media"`
}

// MediaInfo describes a video file; predicted for an output.
type MediaInfo struct {
	Container       string  `json:"container"`
	DurationSeconds float64 `json:"durationSeconds"`
	SizeBytes       int64   `json:"sizeBytes"`
	// BitRate is in bits per second, every track together.
	BitRate int64        `json:"bitRate"`
	Tracks  []MediaTrack `json:"tracks"`
}

// MediaTrack is one stream of a file; the fields that do not apply to its
// Kind (video, audio or subtitle) are zero.
type MediaTrack struct {
	Index    int    `json:"index"`
	Kind     string `json:"kind"`
	Codec    string `json:"codec"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	// BitRate is in bits per second.
	BitRate    int64   `json:"bitRate,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	FrameRate  float64 `json:"frameRate,omitempty"`
	Channels   int     `json:"channels,omitempty"`
	SampleRate int     `json:"sampleRate,omitempty"`
}

// PreviewItemError is a node failure on one item of a preview; Item is -1
// when the source itself failed.
type PreviewItemError struct {
	Source  string `json:"source"`
	Item    int    `json:"item"`
	Node    string `json:"node"`
	Message string `json:"message"`
	// Handled is true when the item continued on a wired error output, so
	// this failure does not fail the run.
	Handled bool `json:"handled"`
}

// Graph is the pipeline document; Version must be 1.
type Graph struct {
	Version int         `json:"version"`
	Nodes   []GraphNode `json:"nodes"`
	Edges   []GraphEdge `json:"edges"`
}

// GraphNode is one node of a graph. Nil Settings and Inputs are sent as {}.
type GraphNode struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Position Position `json:"position"`
	// Settings holds the setting values by name.
	Settings map[string]any `json:"settings"`
	// Inputs holds the inline values of value inputs by port name.
	Inputs map[string]any `json:"inputs"`
}

// MarshalJSON sends nil Settings and Inputs as empty objects.
func (n GraphNode) MarshalJSON() ([]byte, error) {
	type plain GraphNode
	if n.Settings == nil {
		n.Settings = map[string]any{}
	}
	if n.Inputs == nil {
		n.Inputs = map[string]any{}
	}
	return json.Marshal(plain(n))
}

// MarshalJSON sends nil Nodes and Edges as empty arrays.
func (g Graph) MarshalJSON() ([]byte, error) {
	type plain Graph
	if g.Nodes == nil {
		g.Nodes = []GraphNode{}
	}
	if g.Edges == nil {
		g.Edges = []GraphEdge{}
	}
	return json.Marshal(plain(g))
}

// Position is where a node sits on the canvas.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// GraphEdge wires an output port to an input port.
type GraphEdge struct {
	ID   string  `json:"id"`
	From PortRef `json:"from"`
	To   PortRef `json:"to"`
}

// PortRef names a port of a node.
type PortRef struct {
	Node string `json:"node"`
	// Port is the name of a port of the node's type; for a repeatable input
	// (NodePort.Repeat), the name of one of its instances, <name>_<n>.
	Port string `json:"port"`
}

// PipelineValidation is the validity of a graph that was not stored.
type PipelineValidation struct {
	Valid    bool           `json:"valid"`
	Problems []GraphProblem `json:"problems"`
}

// GraphProblem is a broken graph rule; a pipeline with one is still saved.
type GraphProblem struct {
	// Pointer is a JSON pointer into the pipeline; /graph is the whole graph.
	Pointer string `json:"pointer"`
	Detail  string `json:"detail"`
}

// NodeType is an entry of the node catalogue.
type NodeType struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Category groups the node in a palette.
	Category string `json:"category"`
	// Role is source, transform, sink or property.
	Role     string        `json:"role"`
	Inputs   []NodePort    `json:"inputs"`
	Outputs  []NodePort    `json:"outputs"`
	Settings []NodeSetting `json:"settings"`
}

// NodePort is an input or output of a node type.
type NodePort struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Type is file, video, audio or subtitle for a stream, or text, number,
	// bool, path or list (a list of strings) for a value.
	Type   string `json:"type"`
	Stream bool   `json:"stream"`
	// Optional is only set on an optional input. On a value input it shadows
	// the node's setting of the same name: unwired, the setting applies;
	// wired, the wired value replaces it for the run. It takes no inline
	// value. On a repeatable stream input it means the group may have no
	// wired instance.
	Optional bool `json:"optional,omitempty"`
	// Error is true only on an error output: a stream output where the node
	// sends the items it fails. Wired, such a failure is handled and does not
	// fail the run; unwired, it fails the run.
	Error bool `json:"error"`
	// Repeat is true only on a repeatable stream input: a group a graph wires
	// as instances named <Name>_<n> (n a whole number from 1, no leading
	// zero), each of the group's type and taking at most one wire.
	Repeat bool `json:"repeat"`
	// TypeFrom is set only on a stream port typed by a setting: the name of a
	// select setting of the node type whose value, for each node, is the
	// port's type (its default when the stored value is not an option). Type
	// is the port's type with that default.
	TypeFrom string `json:"typeFrom,omitempty"`
}

// NodeSetting describes a setting of a node type.
type NodeSetting struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Kind is text, number, bool, path, select, textList (a list of strings),
	// multiSelect (a list of strings, each one of Options) or value. A value
	// setting (a property's default) has the type the property's type setting
	// chooses: text, number, bool, path or list, the last a non-empty list of
	// strings, each one of the property's options setting (a textList).
	Kind string `json:"kind"`
	// Options are the allowed values of a select or multiSelect.
	Options []string `json:"options,omitempty"`
	// OptionLabels maps an option of a select to the text the editor shows
	// for it; nil when the setting has none. An option without a label shows
	// as itself; values are always the options, never their labels. Map order
	// means nothing: Options gives the order.
	OptionLabels map[string]string `json:"optionLabels,omitempty"`
	// Help is a short text the editor shows under the setting's field; "" is none.
	Help string `json:"help,omitempty"`
	// Default depends on Kind; nil when there is none.
	Default  any  `json:"default,omitempty"`
	Required bool `json:"required"`
	// Min and Max bound a number setting, both inclusive; nil is no bound.
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
	// Integer makes a number setting a whole number.
	Integer bool `json:"integer,omitempty"`
	// ShowWhen is nil when the setting is always active.
	ShowWhen *NodeSettingShowWhen `json:"showWhen,omitempty"`
}

// NodeSettingShowWhen makes a setting active only while the select setting
// named Setting holds one of Values (its stored value, else its default). An
// inactive setting is not required, not checked, not passed to the node when
// it runs and hidden by the editor.
type NodeSettingShowWhen struct {
	Setting string   `json:"setting"`
	Values  []string `json:"values"`
}

// Pipelines returns a summary of every pipeline, ordered by name.
func (c *Client) Pipelines(ctx context.Context) ([]PipelineSummary, error) {
	var out struct {
		Items []PipelineSummary `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/pipelines", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// Pipeline returns one pipeline; an unknown one is ErrNotFound.
func (c *Client) Pipeline(ctx context.Context, id string) (Pipeline, error) {
	var out Pipeline
	err := c.do(ctx, http.MethodGet, pipelinePath(id), nil, http.StatusOK, &out)
	return out, err
}

// CreatePipeline adds a pipeline; a broken name, description or document
// shape (a duplicate name included) is ErrValidation. Graph rule problems are
// not an error: they come back in Pipeline.Problems.
func (c *Client) CreatePipeline(ctx context.Context, in PipelineInput) (Pipeline, error) {
	var out Pipeline
	err := c.do(ctx, http.MethodPost, "/pipelines", in, http.StatusCreated, &out)
	return out, err
}

// UpdatePipeline replaces a pipeline; in.Graph is required. A missing
// pipeline is ErrNotFound, a broken rule ErrValidation.
func (c *Client) UpdatePipeline(ctx context.Context, id string, in PipelineInput) (Pipeline, error) {
	var out Pipeline
	err := c.do(ctx, http.MethodPut, pipelinePath(id), in, http.StatusOK, &out)
	return out, err
}

// DeletePipeline deletes a pipeline; a missing one is ErrNotFound.
func (c *Client) DeletePipeline(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, pipelinePath(id), nil, http.StatusNoContent, nil)
}

// PipelineNodeTypes returns the catalogue of node types.
func (c *Client) PipelineNodeTypes(ctx context.Context) ([]NodeType, error) {
	var out struct {
		Items []NodeType `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/pipeline-node-types", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// ValidatePipelineGraph checks g as saving a pipeline would and stores
// nothing. A broken document shape is ErrValidation; any other broken rule
// comes back in PipelineValidation.Problems.
func (c *Client) ValidatePipelineGraph(ctx context.Context, g Graph) (PipelineValidation, error) {
	var out PipelineValidation
	body := struct {
		Graph Graph `json:"graph"`
	}{Graph: g}
	err := c.do(ctx, http.MethodPost, "/pipeline-validations", body, http.StatusOK, &out)
	return out, err
}

// RunPipeline queues a run of the pipeline with property values by name; a
// property left out uses its default. A list property takes a []string (or
// []any of strings) holding at least one of its options. When a run of the
// pipeline is waiting or running already, it returns that run with reused
// true. A missing pipeline is ErrNotFound; one with problems, or a property
// with neither a value nor a default or with a value of the wrong type, an
// empty list or a list item not among the options, ErrValidation; a full
// queue ErrQueueFull. Follow the run with JobRun and JobRunLog.
func (c *Client) RunPipeline(ctx context.Context, id string, props map[string]any) (run JobRun, reused bool, err error) {
	if props == nil {
		props = map[string]any{}
	}
	body := struct {
		Properties map[string]any `json:"properties"`
	}{props}
	status, err := c.call(ctx, http.MethodPost, pipelinePath(id)+"/runs", body, &run, http.StatusAccepted, http.StatusOK)
	return run, status == http.StatusOK, err
}

// PreviewPipeline queues a preview (a dry run that writes nothing) of the
// pipeline with property values by name, checked like RunPipeline's and with
// its errors. When a preview of the pipeline is waiting or running already, it
// returns that run with reused true; a real run of the pipeline does not
// count. Follow the run with JobRun, then read the result with
// PipelinePreview once it ended.
func (c *Client) PreviewPipeline(ctx context.Context, id string, props map[string]any) (run JobRun, reused bool, err error) {
	if props == nil {
		props = map[string]any{}
	}
	body := struct {
		Properties map[string]any `json:"properties"`
	}{props}
	status, err := c.call(ctx, http.MethodPost, pipelinePath(id)+"/previews", body, &run, http.StatusAccepted, http.StatusOK)
	return run, status == http.StatusOK, err
}

// PipelinePreview returns what the preview run runID of the pipeline found.
// It is ErrNotFound until the preview has been stored (at its end, possibly
// before its run shows as ended), for an unknown run or one of another
// pipeline, and for a run that ended before previewing anything.
func (c *Client) PipelinePreview(ctx context.Context, id, runID string) (PipelinePreview, error) {
	var out PipelinePreview
	err := c.do(ctx, http.MethodGet, pipelinePath(id)+"/previews/"+url.PathEscape(runID), nil, http.StatusOK, &out)
	return out, err
}

// SetPipelineDefaults stores values as the defaults of the named properties of
// the pipeline; a nil value removes a property's default, a property left out
// keeps its own. A list property takes a []string holding at least one of its
// options. A missing pipeline is ErrNotFound; an unknown property name, a
// value of the wrong type, an empty list or a list item not among the options
// is ErrValidation, and then nothing is stored.
func (c *Client) SetPipelineDefaults(ctx context.Context, id string, values map[string]any) error {
	if values == nil {
		values = map[string]any{}
	}
	body := struct {
		Properties map[string]any `json:"properties"`
	}{values}
	return c.do(ctx, http.MethodPatch, pipelinePath(id)+"/defaults", body, http.StatusNoContent, nil)
}

// PipelineRuns returns the runs of the pipeline, newest first: its real runs
// (Job "pipeline") and its previews (Job "pipeline-preview"); a missing
// pipeline is ErrNotFound.
func (c *Client) PipelineRuns(ctx context.Context, id string) ([]JobRun, error) {
	var out struct {
		Items []JobRun `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, pipelinePath(id)+"/runs", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// PipelineSchedules returns the cron schedules of the pipeline, oldest first;
// a missing pipeline is ErrNotFound.
func (c *Client) PipelineSchedules(ctx context.Context, id string) ([]JobSchedule, error) {
	var out struct {
		Items []JobSchedule `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, pipelinePath(id)+"/schedules", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// CreatePipelineSchedule adds a schedule that runs the pipeline with its
// stored defaults. A missing pipeline is ErrNotFound; a bad cron expression,
// or one schedule too many, ErrValidation.
func (c *Client) CreatePipelineSchedule(ctx context.Context, id string, in JobScheduleInput) (JobSchedule, error) {
	var out JobSchedule
	err := c.do(ctx, http.MethodPost, pipelinePath(id)+"/schedules", in, http.StatusCreated, &out)
	return out, err
}

// UpdatePipelineSchedule changes one of the pipeline's schedules; a missing
// pipeline or schedule, or one of another pipeline, is ErrNotFound.
func (c *Client) UpdatePipelineSchedule(ctx context.Context, id, scheduleID string, p JobSchedulePatch) (JobSchedule, error) {
	var out JobSchedule
	err := c.do(ctx, http.MethodPatch, pipelineSchedulePath(id, scheduleID), p, http.StatusOK, &out)
	return out, err
}

// DeletePipelineSchedule deletes one of the pipeline's schedules; a missing
// pipeline or schedule, or one of another pipeline, is ErrNotFound.
func (c *Client) DeletePipelineSchedule(ctx context.Context, id, scheduleID string) error {
	return c.do(ctx, http.MethodDelete, pipelineSchedulePath(id, scheduleID), nil, http.StatusNoContent, nil)
}

func pipelinePath(id string) string { return "/pipelines/" + url.PathEscape(id) }

func pipelineSchedulePath(id, scheduleID string) string {
	return pipelinePath(id) + "/schedules/" + url.PathEscape(scheduleID)
}
