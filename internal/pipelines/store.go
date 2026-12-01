package pipelines

import (
	"encoding/json"
	"fmt"
	"time"
)

// pipelineRow is the persistence model of a Pipeline; private to this module.
// Column sizes mirror the validation limits.
type pipelineRow struct {
	ID          string    `gorm:"primaryKey;size:36"`
	Name        string    `gorm:"size:64;not null;uniqueIndex:idx_pipelines_name"`
	Description string    `gorm:"size:500;not null"`
	Graph       string    `gorm:"type:text;not null"`
	CreatedAt   time.Time `gorm:"not null;autoCreateTime:false"`
	UpdatedAt   time.Time `gorm:"not null;autoUpdateTime:false"`
}

// TableName pins the table, so renaming the Go type does not move data.
func (pipelineRow) TableName() string { return "pipelines" }

// The stored document is the wire shape of the API.
type docJSON struct {
	Version int        `json:"version"`
	Nodes   []nodeJSON `json:"nodes"`
	Edges   []edgeJSON `json:"edges"`
}

type posJSON struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type nodeJSON struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Position posJSON        `json:"position"`
	Settings map[string]any `json:"settings"`
	Inputs   map[string]any `json:"inputs"`
}

type portJSON struct {
	Node string `json:"node"`
	Port string `json:"port"`
}

type edgeJSON struct {
	ID   string   `json:"id"`
	From portJSON `json:"from"`
	To   portJSON `json:"to"`
}

func marshalDoc(d Document) (string, error) {
	j := docJSON{Version: d.Version, Nodes: make([]nodeJSON, len(d.Nodes)), Edges: make([]edgeJSON, len(d.Edges))}
	for i, n := range d.Nodes {
		j.Nodes[i] = nodeJSON{
			ID: n.ID, Type: n.Type, Position: posJSON{X: n.Position.X, Y: n.Position.Y},
			Settings: orEmpty(n.Settings), Inputs: orEmpty(n.Inputs),
		}
	}
	for i, e := range d.Edges {
		j.Edges[i] = edgeJSON{
			ID:   e.ID,
			From: portJSON{Node: e.From.Node, Port: e.From.Port},
			To:   portJSON{Node: e.To.Node, Port: e.To.Port},
		}
	}
	b, err := json.Marshal(j)
	if err != nil {
		return "", fmt.Errorf("encode graph: %w", err)
	}
	return string(b), nil
}

func unmarshalDoc(s string) (Document, error) {
	var j docJSON
	if err := json.Unmarshal([]byte(s), &j); err != nil {
		return Document{}, fmt.Errorf("decode graph: %w", err)
	}
	d := Document{Version: j.Version, Nodes: make([]DocNode, len(j.Nodes)), Edges: make([]DocEdge, len(j.Edges))}
	for i, n := range j.Nodes {
		d.Nodes[i] = DocNode{
			ID: n.ID, Type: n.Type, Position: Position{X: n.Position.X, Y: n.Position.Y},
			Settings: orEmpty(n.Settings), Inputs: orEmpty(n.Inputs),
		}
	}
	for i, e := range j.Edges {
		d.Edges[i] = DocEdge{
			ID:   e.ID,
			From: PortRef{Node: e.From.Node, Port: e.From.Port},
			To:   PortRef{Node: e.To.Node, Port: e.To.Port},
		}
	}
	return d, nil
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func toRow(id string, in Input, created, updated time.Time) (pipelineRow, error) {
	g, err := marshalDoc(in.Graph)
	if err != nil {
		return pipelineRow{}, err
	}
	return pipelineRow{ID: id, Name: in.Name, Description: in.Description, Graph: g, CreatedAt: created, UpdatedAt: updated}, nil
}

func (r pipelineRow) toPipeline() (Pipeline, error) {
	doc, err := unmarshalDoc(r.Graph)
	if err != nil {
		return Pipeline{}, fmt.Errorf("pipeline %s: %w", r.ID, err)
	}
	probs := problems(doc)
	return Pipeline{
		ID:       r.ID,
		Input:    Input{Name: r.Name, Description: r.Description, Graph: doc},
		Valid:    len(probs) == 0,
		Problems: probs,
		// Postgres returns the session's zone; the domain is UTC.
		CreatedAt: r.CreatedAt.UTC(),
		UpdatedAt: r.UpdatedAt.UTC(),
	}, nil
}

// dbTime is t as stored: UTC, truncated to the finest precision every
// supported database keeps.
func dbTime(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
