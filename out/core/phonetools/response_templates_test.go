package phonetools

import (
	"encoding/json"
	"testing"
)

func TestNativeResponseTemplatesKeepAllowedResultFields(t *testing.T) {
	for _, tool := range catalog {
		t.Run(tool.Name, func(t *testing.T) {
			all := make(map[string]any, len(tool.result))
			for key := range tool.result {
				// The host's typed filter runs first. The response templates
				// must retain every allowed field without altering serialized
				// types or promoting text to a template directive.
				all[key] = `fixture {{> bad.mustache}} <&>`
				mixed := map[string]any{key: false}
				assertNativeResult(t, tool, mixed)
			}
			assertNativeResult(t, tool, all)
			assertNativeResult(t, tool, map[string]any{})
		})
	}
}

func assertNativeResult(t *testing.T, tool *Tool, input map[string]any) {
	t.Helper()
	want, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := renderResult(tool, input)
	if err != nil || string(got) != string(want) {
		t.Fatalf("native response = %q (%v), want %s", got, err, want)
	}
}
