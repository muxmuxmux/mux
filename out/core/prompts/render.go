// Package prompts renders the docs-owned templates embedded in Core.
package prompts

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/cbroglie/mustache"
)

//go:embed templates
var templates embed.FS

// Source returns the exact packaged bytes for a root-relative template name.
func Source(name string) (string, error) {
	return source(templates, name)
}

func source(files fs.FS, name string) (string, error) {
	if !fs.ValidPath(name) || strings.Contains(name, "\\") || !strings.HasSuffix(name, ".mustache") {
		return "", errors.New("invalid prompt template name")
	}
	data, err := fs.ReadFile(files, "templates/"+name)
	return string(data), err
}

// Render binds data to a packaged template. Pass marshaled JSON as a string
// into a triple-brace field. Bound strings are rendered once as data.
func Render(name string, data map[string]any) (string, error) {
	return render(templates, name, data)
}

// MustRender is for Go-owned template names and pure host bindings. Invalid
// packaged templates are programming errors covered by the render fixtures.
func MustRender(name string, data map[string]any) string {
	value, err := Render(name, data)
	if err != nil {
		panic(err)
	}
	return value
}

func render(files fs.FS, name string, data map[string]any) (string, error) {
	src, err := source(files, name)
	if err != nil {
		return "", err
	}
	partials := &embeddedPartials{files: files}
	tmpl, err := mustache.ParseStringPartials(src, partials)
	if err != nil {
		return "", fmt.Errorf("parse packaged prompt %q: %w", name, err)
	}
	output, err := tmpl.Render(data)
	if err != nil {
		// Renderer errors must never include bound content.
		return "", fmt.Errorf("render packaged prompt %q failed", name)
	}
	return output, nil
}

type embeddedPartials struct {
	files fs.FS
	count int
}

func (p *embeddedPartials) Get(name string) (string, error) {
	// Mustache permits recursive partials. Bound expansion to fail safely on
	// a cycle or an excessive number of includes in a packaged template.
	const maxIncludes = 128
	p.count++
	if p.count > maxIncludes {
		return "", errors.New("prompt partial expansion limit exceeded")
	}
	return source(p.files, name)
}
