package validator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"s1_workflow_validator_api/models"
	"system1/scenario/internal/components"
)

type versionKey struct {
	Name    string
	Version int
}
type storedInstance struct {
	Definition json.RawMessage `json:"definition"`
	Version    int             `json:"version"`
}

// Resolve references in the transaction that publishes the workflow. Saved
// authoring blocks carry a full definition for the viewer and portable export.
func (h *handler) resolveComponents(ctx context.Context, tx pgx.Tx, service string, blocks []models.WorkflowBlockDto) error {
	definitions := map[versionKey]json.RawMessage{}
	for _, b := range blocks {
		if err := collectDefinitions(b.Type, json.RawMessage(b.Metadata), definitions, 0); err != nil {
			return validationError(err.Error())
		}
	}
	available := definitions
	definitions = map[versionKey]json.RawMessage{}
	budget := 10000
	for i, b := range blocks {
		meta, err := h.resolveNode(ctx, tx, service, b.Type, json.RawMessage(b.Metadata), available, 0, &budget)
		if err != nil {
			return err
		}
		blocks[i].Metadata = string(meta)
		if err := h.catalog.validate(blocks[i]); err != nil {
			return validationError(err.Error())
		}
		if err := collectDefinitions(b.Type, meta, definitions, 0); err != nil {
			return validationError(err.Error())
		}
	}
	keys := make([]versionKey, 0, len(definitions))
	for key := range definitions {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b versionKey) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return a.Version - b.Version
	})
	for _, key := range keys {
		tag, err := tx.Exec(ctx, `INSERT INTO workflow_validator.component_versions(service_id,name,version,definition)
    VALUES($1,$2,$3,$4::jsonb) ON CONFLICT DO NOTHING`, service, key.Name, key.Version, definitions[key])
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			err = tx.QueryRow(ctx, `SELECT definition=$4::jsonb FROM workflow_validator.component_versions WHERE service_id=$1 AND name=$2 AND version=$3`, service, key.Name, key.Version, definitions[key]).Scan(&same)
			if err != nil {
				return err
			}
			if !same {
				return validationError(fmt.Sprintf("Component %s@%d already has a different definition", key.Name, key.Version))
			}
		}
	}

	return nil
}

func (h *handler) resolveNode(ctx context.Context, tx pgx.Tx, service, kind string, meta json.RawMessage, available map[versionKey]json.RawMessage, depth int, budget *int) (json.RawMessage, error) {
	*budget = *budget - 1
	if depth > 16 || *budget < 0 {
		return nil, validationError("Component expansion limit exceeded")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(meta, &fields); err != nil {
		return nil, validationError(err.Error())
	}
	raw := fields["definition"]
	if raw == nil {
		if h.catalog.schemas[kind] != nil {
			return meta, nil
		}
		var version int
		if err := json.Unmarshal(fields["version"], &version); err != nil || version <= 0 {
			return nil, validationError(fmt.Sprintf("Unknown block type %s", kind))
		}
		key := versionKey{kind, version}
		raw = available[key]
		if raw == nil {
			err := tx.QueryRow(ctx, `SELECT definition FROM workflow_validator.component_versions WHERE service_id=$1 AND name=$2 AND version=$3`, service, kind, version).Scan(&raw)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, validationError(fmt.Sprintf("Unknown component %s@%d", kind, version))
			}
			if err != nil {
				return nil, err
			}
			available[key] = raw
		}
		delete(fields, "version")
	}
	var definition map[string]json.RawMessage
	if err := json.Unmarshal(raw, &definition); err != nil || definition == nil {
		return nil, validationError("Invalid component definition")
	}
	var nodes []map[string]json.RawMessage
	if err := json.Unmarshal(definition["blocks"], &nodes); err != nil {
		return nil, validationError("Invalid component blocks")
	}
	for _, node := range nodes {
		var child string
		if err := json.Unmarshal(node["type"], &child); err != nil {
			return nil, validationError("Invalid internal type")
		}
		resolved, err := h.resolveNode(ctx, tx, service, child, node["metadata"], available, depth+1, budget)
		if err != nil {
			return nil, err
		}
		node["metadata"] = resolved
	}
	definition["blocks"] = components.Encode(nodes)
	fields["definition"] = components.Encode(definition)
	return components.Encode(fields), nil
}

// A published reference needs the service-scoped catalog to check its interface.
func needsResolution(kind string, meta json.RawMessage) bool {
	var m struct {
		Version    int
		Definition *struct {
			Blocks []struct {
				Type     string
				Metadata json.RawMessage
			}
		}
	}
	if json.Unmarshal(meta, &m) != nil {
		return false
	}
	if m.Definition == nil {
		return m.Version > 0
	}
	for _, child := range m.Definition.Blocks {
		if needsResolution(child.Type, child.Metadata) {
			return true
		}
	}
	return false
}

func collectDefinitions(kind string, meta json.RawMessage, seen map[versionKey]json.RawMessage, depth int) error {
	if !components.IsInstance(kind, meta) {
		return nil
	}
	if depth >= 16 {
		return fmt.Errorf("component nesting limit exceeded")
	}
	var instance storedInstance
	if err := json.Unmarshal(meta, &instance); err != nil {
		return err
	}
	var d struct {
		Name    string
		Version int
		Blocks  []struct {
			Type     string
			Metadata json.RawMessage
		}
	}
	if err := json.Unmarshal(instance.Definition, &d); err != nil {
		return err
	}
	var value map[string]any
	if err := json.Unmarshal(instance.Definition, &value); err != nil {
		return err
	}
	canonical := components.Encode(value)
	key := versionKey{d.Name, d.Version}
	if prev, ok := seen[key]; ok {
		if !bytes.Equal(prev, canonical) {
			return fmt.Errorf("inconsistent definition %s@%d", key.Name, key.Version)
		}
		return nil
	}
	seen[key] = canonical
	for _, child := range d.Blocks {
		if err := collectDefinitions(child.Type, child.Metadata, seen, depth+1); err != nil {
			return err
		}
	}
	return nil
}
