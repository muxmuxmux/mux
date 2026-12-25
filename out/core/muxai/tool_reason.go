package muxai

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"most/core/prompts"
)

var toolReasonInstruction = prompts.MustRender("tool-runtime/includes/tool-reason.mustache", nil)

const toolReasonLimit = 240

// toolReasonSchema only decorates provider-facing object schemas with a free reason field.
func toolReasonSchema(raw json.RawMessage) (json.RawMessage, bool) {
	var schema map[string]json.RawMessage
	if json.Unmarshal(raw, &schema) != nil || string(schema["type"]) != `"object"` {
		return raw, false
	}
	for _, key := range []string{"$ref", "oneOf", "anyOf", "allOf", "patternProperties"} {
		if schema[key] != nil {
			return raw, false
		}
	}
	props := map[string]json.RawMessage{}
	if rawProps := schema["properties"]; rawProps != nil &&
		(json.Unmarshal(rawProps, &props) != nil || props == nil) {
		return raw, false
	}
	if _, exists := props["reason"]; exists {
		return raw, false
	}
	var required []string
	if r := schema["required"]; r != nil && json.Unmarshal(r, &required) != nil {
		return raw, false
	}
	props["reason"], _ = json.Marshal(map[string]any{
		"type": "string", "minLength": 1, "maxLength": toolReasonLimit,
		"description": toolReasonInstruction,
	})
	schema["properties"], _ = json.Marshal(props)
	schema["required"], _ = json.Marshal(append(required, "reason"))
	out, _ := json.Marshal(schema)
	return out, true
}

func splitToolReason(args json.RawMessage) (json.RawMessage, string) {
	var params map[string]json.RawMessage
	if json.Unmarshal(args, &params) != nil {
		return args, ""
	}
	raw, exists := params["reason"]
	if !exists {
		return args, ""
	}
	delete(params, "reason")
	clean, _ := json.Marshal(params)
	var reason string
	if json.Unmarshal(raw, &reason) != nil || !utf8.ValidString(reason) {
		return clean, ""
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > toolReasonLimit ||
		strings.ContainsAny(reason, "\r\n\u2028\u2029") ||
		strings.IndexFunc(reason, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return clean, ""
	}
	return clean, reason
}
