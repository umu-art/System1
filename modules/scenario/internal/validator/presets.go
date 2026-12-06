package validator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"s1_workflow_validator_api/models"
	"system1/scenario/internal/components"
)

// Only the compiled copy contains the definition. Authoring blocks keep the pinned reference.
func (h *handler) expandPresets(ctx context.Context, tx pgx.Tx, graph components.Graph) (map[string]string, error) {
	ids := map[string]string{}
	cache := map[versionKey]json.RawMessage{}
	budget := 10000
	var resolve func(string, string, json.RawMessage, int) (string, json.RawMessage, error)
	resolve = func(id, kind string, raw json.RawMessage, depth int) (string, json.RawMessage, error) {
		budget--
		if depth > 16 || budget < 0 {
			return "", nil, validationError("Preset graph limit exceeded")
		}
		if kind != "preset" && !components.IsInstance(kind, raw) {
			return kind, raw, nil
		}
		var meta map[string]json.RawMessage
		if err := json.Unmarshal(raw, &meta); err != nil {
			return "", nil, err
		}
		if kind == "preset" {
			var ref struct {
				PresetType string
				Version    int
			}
			if err := json.Unmarshal(raw, &ref); err != nil {
				return "", nil, err
			}
			key := versionKey{ref.PresetType, ref.Version}
			definition, ok := cache[key]
			if !ok {
				err := tx.QueryRow(ctx, "SELECT definition FROM workflow_validator.preset_versions WHERE preset_type=$1 AND version=$2", key.Name, key.Version).Scan(&definition)
				if errors.Is(err, pgx.ErrNoRows) {
					return "", nil, validationError(fmt.Sprintf("Unknown preset %s@%d", key.Name, key.Version))
				}
				if err != nil {
					return "", nil, err
				}
				cache[key] = definition
			}
			meta["definition"] = definition
			delete(meta, "presetType")
			delete(meta, "version")
			ids[id] = fmt.Sprintf("%s@%d", key.Name, key.Version)
			kind = "component"
		}
		var def map[string]json.RawMessage
		if err := json.Unmarshal(meta["definition"], &def); err != nil {
			return "", nil, err
		}
		var children []struct {
			ID       string          `json:"id"`
			Type     string          `json:"type"`
			Metadata json.RawMessage `json:"metadata"`
		}
		if err := json.Unmarshal(def["blocks"], &children); err != nil {
			return "", nil, err
		}
		for i := range children {
			n := &children[i]
			t, m, err := resolve(id+"/"+n.ID, n.Type, n.Metadata, depth+1)
			if err != nil {
				return "", nil, err
			}
			n.Type, n.Metadata = t, m
		}
		def["blocks"] = components.Encode(children)
		meta["definition"] = components.Encode(def)
		return kind, components.Encode(meta), nil
	}
	for id, b := range graph {
		t, m, err := resolve(id, b.Type, b.Metadata, 0)
		if err != nil {
			return nil, err
		}
		b.Type, b.Metadata = t, m
		graph[id] = b
	}
	return ids, nil
}

func (h *handler) presetManifest(ctx context.Context) ([]models.WorkflowManifestTypeDto, error) {
	rows, err := h.db.Query(ctx, "SELECT definition FROM workflow_validator.preset_versions ORDER BY preset_type,version")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	public := []map[string]any{}
	for rows.Next() {
		var d map[string]any
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		delete(d, "blocks")
		delete(d, "entry")
		for _, section := range []string{"settings", "outputs"} {
			fields, _ := d[section].(map[string]any)
			for key, value := range fields {
				if _, shorthand := value.(string); shorthand && section == "outputs" {
					fields[key] = map[string]string{"type": "any"}
					continue
				}
				if f, ok := value.(map[string]any); ok {
					delete(f, "block")
					delete(f, "field")
					delete(f, "from")
				}
			}
		}
		public = append(public, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	entries := slices.Clone(h.catalog.manifest.BlockTypes)
	for i, e := range entries {
		if e.Type == "preset" {
			var schema map[string]any
			if err := json.Unmarshal([]byte(e.Schema), &schema); err != nil {
				return nil, err
			}
			schema["x-s1-presets"] = public
			entries[i].Schema = string(components.Encode(schema))
		}
	}
	return entries, nil
}
