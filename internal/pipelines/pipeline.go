// Package pipelines holds the pipeline document, the catalogue of node types
// and the running of a document through the flowgraph engine.
package pipelines

import (
	"errors"
	"time"
)

// DocVersion is the only supported document version.
const DocVersion = 1

// Position is where a node sits on the canvas.
type Position struct{ X, Y float64 }

// DocNode is a node of a stored pipeline graph.
type DocNode struct {
	ID, Type         string
	Position         Position
	Settings, Inputs map[string]any
}

// PortRef names a port of a node.
type PortRef struct{ Node, Port string }

// DocEdge is a wire of a stored pipeline graph.
type DocEdge struct {
	ID       string
	From, To PortRef
}

// Document is the stored graph of a pipeline.
type Document struct {
	Version int
	Nodes   []DocNode
	Edges   []DocEdge
}

// Problem is a broken graph rule. Pointer carries the /graph prefix.
type Problem struct{ Pointer, Msg string }

// Input is what a client supplies to create or replace a pipeline.
type Input struct {
	Name, Description string
	Graph             Document
}

// Pipeline is a stored pipeline. Valid and Problems are computed on read.
type Pipeline struct {
	ID string
	Input
	Valid     bool
	Problems  []Problem
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Validation is the answer of Validate for a graph that is not stored.
type Validation struct {
	Valid    bool
	Problems []Problem
}

// Summary is a pipeline as listed.
type Summary struct {
	ID, Name, Description string
	NodeCount             int
	Valid                 bool
	UpdatedAt             time.Time
}

// FieldError is one invalid field. Field is a JSON pointer without the
// leading slash, e.g. "name" or "graph/edges/2".
type FieldError struct{ Field, Msg string }

// ValidationError lists the invalid fields of an input.
type ValidationError struct{ Errors []FieldError }

func (e *ValidationError) Error() string {
	s := "invalid pipeline"
	for i, fe := range e.Errors {
		if i == 0 {
			s += ": "
		} else {
			s += "; "
		}
		s += fe.Field + ": " + fe.Msg
	}
	return s
}

// ErrNotFound is returned when a pipeline does not exist.
var ErrNotFound = errors.New("pipeline not found")
