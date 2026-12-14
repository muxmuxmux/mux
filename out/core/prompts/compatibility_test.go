package prompts

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// Fixtures pin the original cc2a88cc inputs and the deliberate Calendar tool
// split in f10bb6670. The interactive fixtures omit gated Calendar guidance.
func TestMuxPromptBytesMatchPreviousModelAndMCPInputs(t *testing.T) {
	fixtures := []struct {
		name   string
		data   map[string]any
		digest string
	}{
		{"includes/muxai/base.mustache", nil, "c4177f9bfd34a483eab87a7a22a35cf778c24576cfc103a1d3cbb8740a9af082"},
		{"muxai/interactive/request.mustache", map[string]any{"newline": "\n"}, "968840890588e1d5061ce720a53eeec9fe76222491e8a281e86e75458253f536"},
		{"muxai/interactive/request.mustache", map[string]any{"newline": "\n", "targeted": true}, "8c1ea2f8df4a180f3ed54fed765e998c8b64307ea8d84e315f343fc3fe174e2f"},
		{"muxai/interactive/includes/followup-inspection.mustache", map[string]any{"newline": "\n", "targeted": true}, "41e7cd43d0e03efdf76ebe595279a0d648e1e9a31502567e5a6d7a748c02407e"},
		{"muxai/rule/request.mustache", map[string]any{"paragraph": "\n\n"}, "f58816aee47c43a915dc4b9c5418ee379f270d42c450e7ee841421f18c4ae631"},
		{"muxai/clock/request.mustache", map[string]any{"instructions": "fixture {{verbatim}}", "weekday": "Thursday", "local_time": "2026-12-03 08:00", "zone": "America/Toronto", "offset": "-05:00"}, "319cc550f91b1c0817448b3dfe0b63c0746b498e23d8e248ce88e88dd32f1c46"},
		{"muxai/compaction/request.mustache", nil, "acb7fa120c49bfd8370e260a3df2d2da78b2defc4d1a1ca449ec78d40b1a5bad"},
		{"muxai/compaction/request-user.mustache", nil, "f8fb2a6df8242b5ea54505a33543795b2b78be68162e16e80ff1dc7d9a68d38b"},
		{"muxai/interactive/includes/followup-active-index.mustache", map[string]any{"json": `[{"id":1,"title":"Fixture {{instruction}} <&>","summary":"Check it"}]`}, "ab088c8eb48452e74abd672214099dada0f573a04930f8699274d4f3e0c72e09"},
		{"mcp/client-initialization/request.mustache", nil, "8cbb5cd98e79da3ea704aaa6e30fe1da8868a57a50a3fe2722f5ea5bd590467e"},
	}
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			got, err := Render(f.name, f.data)
			if err != nil {
				t.Fatal(err)
			}
			if digest := fmt.Sprintf("%x", sha256.Sum256([]byte(got))); digest != f.digest {
				t.Fatalf("prompt digest = %s, want %s", digest, f.digest)
			}
		})
	}
}
