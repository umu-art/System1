package validator

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"s1_workflow_validator_api/models"

	"system1/scenario/internal/components"
	"system1/scenario/internal/expressions"
)

type Catalog struct {
	manifest models.WorkflowManifestDto
	schemas  map[string]*jsonschema.Schema
}

func LoadCatalog(path string) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var document struct {
		Components struct {
			Examples map[string]struct {
				Value struct {
					BlockTypes []struct {
						Type        string
						Description string
						Schema      string
					} `yaml:"blockTypes"`
				}
			}
		}
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	entries := document.Components.Examples["workflow-block-catalog-example"].Value.BlockTypes
	if len(entries) == 0 {
		return nil, fmt.Errorf("catalog has no block types")
	}

	catalog := &Catalog{schemas: make(map[string]*jsonschema.Schema, len(entries))}
	for _, entry := range entries {
		if entry.Type == "" || catalog.schemas[entry.Type] != nil {
			return nil, fmt.Errorf("empty or duplicate catalog type %q", entry.Type)
		}
		compiler := jsonschema.NewCompiler()
		compiler.AssertFormat()
		schema, err := jsonschema.UnmarshalJSON(strings.NewReader(entry.Schema))
		if err != nil {
			return nil, fmt.Errorf("decode schema for %s: %w", entry.Type, err)
		}
		_, ok := schema.(map[string]any)
		if !ok || entry.Description == "" {
			return nil, fmt.Errorf("incomplete descriptor for %s", entry.Type)
		}
		if err := compiler.AddResource("metadata.json", schema); err != nil {
			return nil, fmt.Errorf("load schema for %s: %w", entry.Type, err)
		}
		compiled, err := compiler.Compile("metadata.json")
		if err != nil {
			return nil, fmt.Errorf("compile schema for %s: %w", entry.Type, err)
		}

		catalog.schemas[entry.Type] = compiled
		catalog.manifest.BlockTypes = append(catalog.manifest.BlockTypes, models.WorkflowManifestTypeDto{
			Type: entry.Type, Description: entry.Description, Schema: entry.Schema,
		})
	}
	return catalog, nil
}

func (c *Catalog) validate(block models.WorkflowBlockDto) error {
	_, err := components.Expand(components.Graph{block.Id: {Type: block.Type, Metadata: json.RawMessage(block.Metadata)}}, c.validateNode)
	return err
}

func (c *Catalog) validateNode(id string, node components.Block) error {
	block := models.WorkflowBlockDto{Id: id, Type: node.Type, Metadata: string(node.Metadata)}
	schema, ok := c.schemas[block.Type]
	if ok && node.Type != "component" && components.IsInstance(node.Type, node.Metadata) {
		return fmt.Errorf("reserved component name %q", node.Type)
	}
	if !ok && components.IsInstance(node.Type, node.Metadata) {
		schema, ok = c.schemas["component"]
	}
	switch {
	case block.Id == "":
		return fmt.Errorf("block id is required")
	case !ok:
		return fmt.Errorf("block %q has unknown type %q", block.Id, block.Type)
	}
	metadata, err := jsonschema.UnmarshalJSON(strings.NewReader(block.Metadata))
	if err != nil || !json.Valid([]byte(block.Metadata)) {
		return fmt.Errorf("block %q metadata is invalid JSON", block.Id)
	}
	if err := schema.Validate(metadata); err != nil {
		return fmt.Errorf("block %q metadata: %w", block.Id, err)
	}
	var meta map[string]any
	if err := json.Unmarshal(node.Metadata, &meta); err != nil {
		return err
	}
	if node.Type == "create_invoice" {
		for _, field := range []string{"secretKey", "shopId", "returnUrl"} {
			if _, exists := meta[field]; exists {
				return fmt.Errorf("block %q: configure %s in the service payment settings", block.Id, field)
			}
		}
	}
	if components.IsInstance(node.Type, node.Metadata) {
		var i components.Instance
		if err := json.Unmarshal(node.Metadata, &i); err != nil {
			return err
		}
		if _, reserved := c.schemas[i.Definition.Name]; reserved {
			return fmt.Errorf("reserved component name %q", i.Definition.Name)
		}
		for key, binding := range i.Definition.Settings {
			for _, inner := range i.Definition.Blocks {
				if inner.ID != binding.Block {
					continue
				}
				kind := inner.Type
				if components.IsInstance(kind, components.Encode(inner.Metadata)) {
					kind = "component"
				}
				schema := c.schemas[kind]
				if schema == nil {
					return fmt.Errorf("unknown internal type %s", kind)
				}
				parts := strings.Split(strings.TrimPrefix(binding.Field, "/"), "/")
				for _, part := range parts {
					part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
					for schema != nil && schema.Ref != nil {
						schema = schema.Ref
					}
					if schema == nil {
						break
					}
					if schema.Items2020 != nil {
						schema = schema.Items2020
						continue
					}
					child := schema.Properties[part]
					if child == nil {
						if dynamic, ok := schema.AdditionalProperties.(*jsonschema.Schema); ok {
							child = dynamic
						}
					}
					schema = child
				}
				if schema == nil || schema.WriteOnly {
					return fmt.Errorf("setting %s has no public target %s", key, binding.Field)
				}
			}
		}
	}
	return expressions.Validate(node.Type, meta)
}

func transitions(metadata string) ([]string, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(metadata), &fields); err != nil {
		return nil, err
	}
	var targets []string
	err := components.VisitTargets(fields, func(v string) (string, error) { targets = append(targets, v); return v, nil })
	return targets, err
}
