package prompts

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Tool is the model-facing part of a tool declaration. The broker supplies
// the handler, grants, approvals, and any turn-specific schema fields.
type Tool struct {
	Description string          `json:"description"`
	Input       json.RawMessage `json:"parameters"`
}

// MustTool loads a declaration by its exact provider-facing wire name.
func MustTool(wireName string) Tool {
	name := "tools/" + wireName + "/request.mustache"
	var tool Tool
	if err := json.Unmarshal([]byte(MustRender(name, nil)), &tool); err != nil || tool.Description == "" {
		panic(fmt.Sprintf("invalid tool declaration %q", name))
	}
	var schema struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(tool.Input, &schema); err != nil || schema.Type != "object" {
		panic(fmt.Sprintf("invalid tool input schema %q", name))
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, tool.Input); err != nil {
		panic(fmt.Sprintf("invalid tool input schema %q", name))
	}
	tool.Input = compact.Bytes()
	return tool
}

// JSON renders a structured template. Bindings are individually encoded as
// JSON values before rendering. Templates insert them with triple braces and
// can test whether the caller supplied a binding using a Mustache section.
func JSON(name string, values map[string]any) (json.RawMessage, error) {
	bindings := make(map[string]any, len(values))
	for key, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encode response binding %q for %q", key, name)
		}
		bindings[key] = string(encoded)
	}
	response, err := Render(name, bindings)
	if err != nil {
		return nil, err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(response)); err != nil {
		return nil, fmt.Errorf("invalid JSON from prompt template %q", name)
	}
	return compact.Bytes(), nil
}

// MustJSON is for fixed templates whose bindings already satisfy JSON's types.
func MustJSON(name string, values map[string]any) json.RawMessage {
	result, err := JSON(name, values)
	if err != nil {
		panic(err)
	}
	return result
}
