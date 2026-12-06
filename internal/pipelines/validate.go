package pipelines

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits of a pipeline; the store's column sizes mirror them.
const (
	MaxNameLen        = 64
	MaxDescriptionLen = 500
)

// fieldErrors collects broken rules.
type fieldErrors []FieldError

func (fe *fieldErrors) add(field, msg string) {
	*fe = append(*fe, FieldError{Field: field, Msg: msg})
}

// normalize trims the name and checks the name, the description and the
// graph (prepareGraph). Graph rules are not checked here: they are problems,
// computed on read.
func normalize(in Input) (Input, error) {
	in.Name = strings.TrimSpace(in.Name)

	var errs fieldErrors
	switch {
	case in.Name == "":
		errs.add("name", "is required")
	case utf8.RuneCountInString(in.Name) > MaxNameLen:
		errs.add("name", fmt.Sprintf("must be at most %d characters", MaxNameLen))
	}
	if utf8.RuneCountInString(in.Description) > MaxDescriptionLen {
		errs.add("description", fmt.Sprintf("must be at most %d characters", MaxDescriptionLen))
	}
	in.Graph = prepareGraph(&errs, in.Graph)

	if len(errs) > 0 {
		return in, &ValidationError{Errors: errs}
	}
	return in, nil
}

// prepareGraph turns a zero document into an empty v1 one and checks the
// document shape. Saving (normalize) and Validate both go through it, so they
// accept and refuse the same documents.
func prepareGraph(errs *fieldErrors, g Document) Document {
	if g.Version == 0 && len(g.Nodes) == 0 && len(g.Edges) == 0 {
		g.Version = DocVersion
	}
	checkShape(errs, g)
	return g
}

func checkShape(errs *fieldErrors, g Document) {
	if g.Version != DocVersion {
		errs.add("graph/version", fmt.Sprintf("must be %d", DocVersion))
	}
	ids := make(map[string]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		field := fmt.Sprintf("graph/nodes/%d/id", i)
		switch {
		case n.ID == "":
			errs.add(field, "is required")
		case ids[n.ID]:
			errs.add(field, "must be unique")
		}
		ids[n.ID] = true
	}
	edgeIDs := make(map[string]bool, len(g.Edges))
	for j, e := range g.Edges {
		field := fmt.Sprintf("graph/edges/%d/id", j)
		switch {
		case e.ID == "":
			errs.add(field, "is required")
		case edgeIDs[e.ID]:
			errs.add(field, "must be unique")
		}
		edgeIDs[e.ID] = true
		if !ids[e.From.Node] {
			errs.add(fmt.Sprintf("graph/edges/%d/from/node", j), "names a node that is not in the graph")
		}
		if !ids[e.To.Node] {
			errs.add(fmt.Sprintf("graph/edges/%d/to/node", j), "names a node that is not in the graph")
		}
	}
}
