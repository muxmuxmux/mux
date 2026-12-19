package prompts

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRenderNamedPartialsAndRawData(t *testing.T) {
	files := fstest.MapFS{
		"templates/one/root.mustache":    {Data: []byte("prefix|{{> two/partial.mustache}}|{{plain}}")},
		"templates/two/partial.mustache": {Data: []byte("{{#enabled}}{{{json}}}{{/enabled}}")},
	}
	raw := `{"fixture":"<&>{{> fake.mustache}}"}`
	got, err := render(files, "one/root.mustache", map[string]any{"enabled": true, "json": raw, "plain": "<&>"})
	if err != nil || got != "prefix|"+raw+"|&lt;&amp;&gt;" {
		t.Fatalf("render = %q (%v)", got, err)
	}
}

func TestRenderRejectsInvalidNamesAndPartialFailures(t *testing.T) {
	files := fstest.MapFS{
		"templates/cycle.mustache":   {Data: []byte("{{> cycle.mustache}}")},
		"templates/missing.mustache": {Data: []byte("{{> one/missing.mustache}}")},
		"templates/escape.mustache":  {Data: []byte("{{> ../secret.mustache}}")},
		"secret.mustache":            {Data: []byte("private fixture")},
	}
	for _, name := range []string{"../secret.mustache", "cycle.mustache", "missing.mustache", "escape.mustache", "/secret.mustache"} {
		if output, err := render(files, name, nil); err == nil || output != "" {
			t.Errorf("%q did not fail closed: %q (%v)", name, output, err)
		}
	}
}

func TestEmbeddedPromptsAreAvailableWithoutSourceTree(t *testing.T) {
	t.Chdir(t.TempDir())
	got, err := Source("includes/muxai/base.mustache")
	if err != nil || !strings.HasPrefix(got, "You are mux, ") {
		t.Fatalf("packaged base missing: %v", err)
	}
	if _, err := fs.Stat(templates, "templates/includes/muxai/base.mustache"); err != nil {
		t.Fatal(err)
	}
}
