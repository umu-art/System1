package validator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"system1/scenario/internal/components"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_workflow_validator_api/models"

	"system1/scenario/internal/workflowhttp"
)

type validationError string

func (err validationError) Error() string { return string(err) }

func blockResponse(c echo.Context, err error, status int) error {
	var invalid validationError
	if errors.As(err, &invalid) {
		return c.JSON(http.StatusUnprocessableEntity, models.ValidationErrorDto{
			Error: "VALIDATION_ERROR", Message: invalid.Error(), Metadata: "{}",
		})
	}
	if err != nil {
		return err
	}
	return c.NoContent(status)
}

func (h *handler) GetWorkflowManifest(c echo.Context) error {
	manifest := h.catalog.manifest
	if h.db != nil {
		types, err := h.presetManifest(c.Request().Context())
		if err != nil {
			return err
		}
		manifest.BlockTypes = types
	}
	if raw := c.QueryParam("serviceId"); raw != "" {
		service, err := workflowhttp.UUID(raw, "serviceId")
		if err != nil {
			return err
		}
		ctx := c.Request().Context()
		rows, err := h.db.Query(ctx, `SELECT v.definition::text FROM workflow_validator.component_versions v
  JOIN owners.services s ON s.id=v.service_id WHERE s.id=$1 AND s.owner_id=$2 AND NOT s.removed ORDER BY v.name,v.version`, service, workflowhttp.TemporaryUserID(ctx))
		if err != nil {
			return err
		}
		manifest.Components, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
	}
	return c.JSON(http.StatusOK, manifest)
}

func (h *handler) GetWorkflowBlock(c echo.Context) error {
	workflowID, blockID, err := blockIdentifiers(c)
	if err != nil {
		return err
	}
	block, err := scanBlock(h.db.QueryRow(c.Request().Context(), `
		SELECT b.id, b.type, b.metadata::text FROM workflow_validator.blocks b
		JOIN workflow_validator.workflows w ON w.id = b.workflow_id
		JOIN owners.services s ON s.id = w.service_id
		WHERE w.id = $1 AND b.id = $2 AND s.owner_id = $3 AND NOT s.removed`,
		workflowID, blockID, workflowhttp.TemporaryUserID(c.Request().Context())))
	if errors.Is(err, pgx.ErrNoRows) {
		return echo.NewHTTPError(http.StatusNotFound, "Block not found")
	}
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, block)
}

func (h *handler) ListWorkflowBlocks(c echo.Context) error {
	workflowID, err := workflowhttp.UUID(c.Param("workflowId"), "workflowId")
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	var result models.WorkflowBlockListDto
	if err := h.withWorkflow(ctx, workflowID, func(tx pgx.Tx, serviceID string) error {
		var err error
		result.ServiceId = serviceID
		result.Blocks, err = listBlocks(ctx, tx, workflowID)
		return err
	}); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, result)
}

func (h *handler) UpsertWorkflowBlockBatch(c echo.Context) error {
	workflowID, err := workflowhttp.UUID(c.Param("workflowId"), "workflowId")
	if err != nil {
		return err
	}
	var body models.UpsertWorkflowBlocksRequest
	if err := workflowhttp.ReadJSON(c, &body); err != nil {
		return err
	}
	err = h.saveBlocks(c.Request().Context(), workflowID, body.Blocks, false)
	return blockResponse(c, err, http.StatusNoContent)
}

func (h *handler) UpdateWorkflowBlock(c echo.Context) error {
	workflowID, blockID, err := blockIdentifiers(c)
	if err != nil {
		return err
	}
	var body models.UpdateWorkflowBlockRequest
	if err := workflowhttp.ReadJSON(c, &body); err != nil {
		return err
	}
	block := models.WorkflowBlockDto{Id: blockID, Type: body.Type, Metadata: body.Metadata}
	if err := h.saveBlocks(c.Request().Context(), workflowID, []models.WorkflowBlockDto{block}, true); err != nil {
		return blockResponse(c, err, http.StatusOK)
	}
	return c.JSON(http.StatusOK, block)
}

func (h *handler) DeleteWorkflowBlock(c echo.Context) error {
	workflowID, blockID, err := blockIdentifiers(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	err = h.withWorkflow(ctx, workflowID, func(tx pgx.Tx, _ string) error {
		tag, err := tx.Exec(ctx, "DELETE FROM workflow_validator.blocks WHERE workflow_id = $1 AND id = $2", workflowID, blockID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return echo.NewHTTPError(http.StatusNotFound, "Block not found")
		}
		blocks, err := listBlocks(ctx, tx, workflowID)
		if err != nil {
			return err
		}
		for _, block := range blocks {
			targets, err := transitions(block.Metadata)
			if err != nil {
				return err
			}
			for _, target := range targets {
				if target == blockID {
					return validationError(fmt.Sprintf("Block %q references %q", block.Id, blockID))
				}
			}
		}
		return h.compileWorkflow(ctx, tx, workflowID)
	})
	return blockResponse(c, err, http.StatusOK)
}

func (h *handler) saveBlocks(ctx context.Context, workflowID string, blocks []models.WorkflowBlockDto, replace bool) error {
	if err := h.validateBatch(blocks); err != nil {
		return err
	}
	return h.withWorkflow(ctx, workflowID, func(tx pgx.Tx, serviceID string) error {
		rows, err := tx.Query(ctx, "SELECT id FROM workflow_validator.blocks WHERE workflow_id = $1", workflowID)
		if err != nil {
			return err
		}
		persisted, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if replace && !slices.Contains(persisted, blocks[0].Id) {
			return echo.NewHTTPError(http.StatusNotFound, "Block not found")
		}
		return h.writeBlocks(ctx, tx, workflowID, serviceID, blocks, persisted)
	})
}

func (h *handler) validateBatch(blocks []models.WorkflowBlockDto) error {
	if len(blocks) == 0 {
		return validationError("At least one block is required")
	}
	seen := make(map[string]bool, len(blocks))
	for _, block := range blocks {
		if block.Id == "" || !needsResolution(block.Type, json.RawMessage(block.Metadata)) {
			if err := h.catalog.validate(block); err != nil {
				return validationError(err.Error())
			}
		}
		if seen[block.Id] {
			return validationError(fmt.Sprintf("Duplicate block id %q", block.Id))
		}
		seen[block.Id] = true
	}
	return nil
}

func (h *handler) writeBlocks(ctx context.Context, tx pgx.Tx, workflowID, serviceID string, blocks []models.WorkflowBlockDto, persisted []string) error {
	if err := h.resolveComponents(ctx, tx, serviceID, blocks); err != nil {
		return err
	}
	ids := make(map[string]bool, len(persisted)+len(blocks))
	for _, id := range persisted {
		ids[id] = true
	}
	for _, block := range blocks {
		ids[block.Id] = true
	}
	for _, block := range blocks {
		targets, err := transitions(block.Metadata)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if target != "" && !ids[target] {
				return validationError(fmt.Sprintf("Block %q references missing block %q", block.Id, target))
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_validator.blocks (workflow_id, id, type, metadata)
			VALUES ($1, $2, $3, $4::jsonb)
			ON CONFLICT (workflow_id, id)
			DO UPDATE SET type = EXCLUDED.type, metadata = EXCLUDED.metadata`,
			workflowID, block.Id, block.Type, block.Metadata); err != nil {
			return err
		}
	}
	if err := checkEntryTriggers(ctx, tx, workflowID, serviceID); err != nil {
		return err
	}
	return h.compileWorkflow(ctx, tx, workflowID)
}

func (h *handler) compileWorkflow(ctx context.Context, tx pgx.Tx, workflowID string) error {
	blocks, err := listBlocks(ctx, tx, workflowID)
	if err != nil {
		return err
	}
	graph := make(components.Graph, len(blocks))
	for _, b := range blocks {
		graph[b.Id] = components.Block{Type: b.Type, Metadata: json.RawMessage(b.Metadata)}
	}
	presetIDs, err := h.expandPresets(ctx, tx, graph)
	if err != nil {
		return err
	}
	plan, err := components.Expand(graph, h.catalog.validateNode)
	if err != nil {
		return validationError(err.Error())
	}
	for id, preset := range presetIDs {
		node := plan[id]
		node.Preset = preset
		plan[id] = node
	}
	_, err = tx.Exec(ctx, "UPDATE workflow_validator.workflows SET compiled_graph=$2 WHERE id=$1", workflowID, plan)
	return err
}

func checkEntryTriggers(ctx context.Context, tx pgx.Tx, workflowID, serviceID string) error {
	// Публикации разных графов могут одновременно занять один триггер сервиса.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('workflow.entry:' || $1, 0))", serviceID); err != nil {
		return err
	}
	var kind, command string
	err := tx.QueryRow(ctx, `
		SELECT b.type, COALESCE(b.metadata ->> 'command', '')
		FROM workflow_validator.workflows w
		JOIN workflow_validator.blocks b ON b.workflow_id = w.id
		WHERE w.service_id = $1 AND b.type IN ('command', 'wait_message') AND b.metadata ->> 'scope' = 'entry'
		GROUP BY b.type, b.metadata ->> 'command'
		HAVING count(*) > 1 AND bool_or(w.id = $2)
		ORDER BY b.type, b.metadata ->> 'command' LIMIT 1`, serviceID, workflowID).Scan(&kind, &command)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if kind == "command" {
		return validationError(fmt.Sprintf("Duplicate entry command %q in this service", command))
	}
	return validationError("Duplicate wait_message entry in this service")
}

func listBlocks(ctx context.Context, tx pgx.Tx, workflowID string) ([]models.WorkflowBlockDto, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, type, metadata::text FROM workflow_validator.blocks
		WHERE workflow_id = $1 ORDER BY id`, workflowID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.WorkflowBlockDto, error) {
		return scanBlock(row)
	})
}

func scanBlock(row pgx.Row) (models.WorkflowBlockDto, error) {
	var block models.WorkflowBlockDto
	err := row.Scan(&block.Id, &block.Type, &block.Metadata)
	return block, err
}

func blockIdentifiers(c echo.Context) (string, string, error) {
	workflowID, err := workflowhttp.UUID(c.Param("workflowId"), "workflowId")
	blockID := c.QueryParam("blockId")
	if err == nil && blockID == "" {
		err = echo.NewHTTPError(http.StatusBadRequest, "blockId is required")
	}
	return workflowID, blockID, err
}
