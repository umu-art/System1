package validator

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"s1_workflow_validator_api/models"
	"system1/scenario/internal/expressions"
	"system1/scenario/internal/workflowhttp"
)

func (h *handler) PreviewWorkflowExpressions(c echo.Context) error {
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, 256*1024)
	var checks []models.WorkflowExpressionCase
	if err := workflowhttp.ReadJSON(c, &checks); err != nil {
		return err
	}
	if len(checks) < 1 || len(checks) > 6 {
		return echo.NewHTTPError(http.StatusBadRequest, "Provide between one and six CEL cases")
	}
	results := make([]map[string]any, 0, len(checks))
	for _, check := range checks {
		if strings.TrimSpace(check.Expression) == "" || len(check.Expression) > 2048 || check.Variables == nil {
			return echo.NewHTTPError(http.StatusBadRequest, "An expression and its variable maps are required")
		}
		result, err := expressions.Eval(check.Expression, expressions.Numbers(check.Variables).(map[string]any))
		if err != nil {
			results = append(results, map[string]any{"error": err.Error()})
			continue
		}
		results = append(results, map[string]any{"result": result})
	}
	return c.JSON(http.StatusOK, results)
}

func (h *handler) ValidateWorkflowBlockExpressions(c echo.Context) error {
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, 1024*1024)
	var blocks []models.WorkflowBlockDto
	if err := workflowhttp.ReadJSON(c, &blocks); err != nil {
		return err
	}
	if len(blocks) < 1 || len(blocks) > 200 {
		return echo.NewHTTPError(http.StatusBadRequest, "Provide between one and 200 blocks")
	}
	issues := make([]string, 0)
	for _, block := range blocks {
		var metadata map[string]any
		if err := json.Unmarshal([]byte(block.Metadata), &metadata); err != nil || metadata == nil {
			return echo.NewHTTPError(http.StatusBadRequest, "Block metadata must contain a JSON object")
		}
		if err := expressions.Validate(block.Type, metadata); err != nil {
			issues = append(issues, fmt.Sprintf("%s: %v", block.Id, err))
		}
	}
	return c.JSON(http.StatusOK, issues)
}
