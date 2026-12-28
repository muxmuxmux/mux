package api

import (
	"errors"
	"strings"

	"most/core/prompts"
	tb "most/core/toolbroker"
)

func mcpToolData(result *tb.Result, tool, outcome string, values map[string]any) error {
	data, err := prompts.JSON("tools/"+tool+"/responses/"+outcome+".mustache", values)
	if err != nil {
		return err
	}
	result.Data = data
	return nil
}

func mcpToolFailure(tool string, class tb.ErrorClass, outcome string, values map[string]any) error {
	if values == nil {
		values = make(map[string]any, 1)
	}
	values[outcome] = true
	name := "tools/" + tool + "/responses/failure.mustache"
	if group, ok := strings.CutPrefix(tool, "shared/"); ok {
		name = "tool-runtime/responses/validation/" + group + "/failure.mustache"
	}
	message, err := prompts.Render(name, values)
	if err != nil {
		return err
	}
	message = strings.TrimSuffix(message, "\n")
	if message == "" {
		return errors.New("missing tool failure wording")
	}
	return &tb.Error{Class: class, Message: message}
}

func mcpToolReview(tool string, values map[string]any) string {
	return strings.TrimSuffix(prompts.MustRender("tools/"+tool+"/responses/review.mustache", values), "\n")
}
