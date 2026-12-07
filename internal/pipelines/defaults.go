package pipelines

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// defaultSetting is the setting of a property node that holds its default.
const defaultSetting = "default"

// SetDefaults stores values as the defaults of the named property nodes: every
// property node with that name gets it, and a nil value removes the default.
// Properties not named keep theirs. It is allowed on a pipeline with problems
// and does not change UpdatedAt. An unknown name or a value that does not match
// the property's type (for a list, an empty one or one with an item that is
// not among the property's options) is a *ValidationError on
// "properties/<name>", and then nothing is stored.
func (s *Service) SetDefaults(ctx context.Context, id string, values map[string]any) error {
	reg, err := newRegistry(newExecEnv(false, nil))
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := s.get(tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}), id)
		if err != nil {
			return err
		}
		doc, err := unmarshalDoc(row.Graph)
		if err != nil {
			return fmt.Errorf("pipeline %s: %w", id, err)
		}
		if err := applyDefaults(reg, doc, values); err != nil {
			return err
		}
		g, err := marshalDoc(doc)
		if err != nil {
			return err
		}
		if err := tx.Model(&pipelineRow{ID: id}).Update("graph", g).Error; err != nil {
			return fmt.Errorf("update pipeline defaults: %w", err)
		}
		return nil
	})
}

// applyDefaults sets the defaults on doc's property nodes in place, or returns
// a *ValidationError, sorted by name, when any value cannot be applied.
func applyDefaults(reg *fg.Registry[video], doc Document, values map[string]any) error {
	byName := propertyNodes(reg, doc)
	names := slices.Sorted(maps.Keys(values))

	var errs fieldErrors
	for _, name := range names {
		if msg := checkDefault(reg, doc, byName[name], values[name]); msg != "" {
			errs.add(propertyField(name), msg)
		}
	}
	if len(errs) > 0 {
		return &ValidationError{Errors: errs}
	}

	for _, name := range names {
		for _, i := range byName[name] {
			if values[name] == nil {
				delete(doc.Nodes[i].Settings, defaultSetting)
			} else {
				doc.Nodes[i].Settings[defaultSetting] = values[name]
			}
		}
	}
	return nil
}

// propertyNodes returns the indexes of doc's property nodes by their name.
func propertyNodes(reg *fg.Registry[video], doc Document) map[string][]int {
	byName := map[string][]int{}
	for i, n := range doc.Nodes {
		if _, ok := reg.PropertyType(fg.Node{Type: n.Type, Settings: n.Settings}); !ok {
			continue
		}
		if name, ok := n.Settings["name"].(string); ok {
			byName[name] = append(byName[name], i)
		}
	}
	return byName
}

// checkDefault returns why val cannot be the default, or a run's value, of the
// property nodes at indexes nodes, or "" when it can: it must be of each
// node's type, and for a list a non-empty pick of the node's options.
func checkDefault(reg *fg.Registry[video], doc Document, nodes []int, val any) string {
	if len(nodes) == 0 {
		return "no property has this name"
	}
	if val == nil {
		return ""
	}
	for _, i := range nodes {
		n := fg.Node{Type: doc.Nodes[i].Type, Settings: doc.Nodes[i].Settings}
		err := reg.CheckPropertyValue(n, val)
		switch {
		case err == nil:
			continue
		case errors.Is(err, fg.ErrEmptyPick):
			return "pick at least one"
		case errors.Is(err, fg.ErrNotAnOption):
			// A blank option is no option, so the message leaves it out.
			options := slices.DeleteFunc(slices.Clone(textList(n.Settings[fg.PropertyOptionsSetting])),
				func(o string) bool { return strings.TrimSpace(o) == "" })
			return "must be one of the options: " + strings.Join(options, ", ")
		}
		vt, _ := reg.PropertyType(n)
		return fmt.Sprintf("must be a %s value", vt)
	}
	return ""
}

// propertyField is the field of a property value: a JSON pointer, without the
// leading slash, with name escaped per RFC 6901.
func propertyField(name string) string {
	return "properties/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
}
