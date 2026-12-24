package store

import (
	"strings"
	"testing"
)

func TestLinkedInProfileSlugAcceptsOnlyOfficialProfileURLs(t *testing.T) {
	long := strings.Repeat("a", 300)
	for raw, want := range map[string]string{
		"https://www.linkedin.com/in/alice-example":         "alice-example",
		"https://linkedin.com/in/Alice-Example/":            "alice-example",
		"http://de.linkedin.com/in/alice_example?trk=x#top": "alice_example",
		"  https://WWW.LinkedIn.com/in/alice-example  ":     "alice-example",
		"https://www.linkedin.com/in/B%C3%96b-example":      "böb-example",
		"https://www.linkedin.com/in/" + long:               long,
		"https://www.linkedin.com/in/" + long + "a":         "",
		"":                                  "",
		"www.linkedin.com/in/alice-example": "",
		"ftp://www.linkedin.com/in/alice-example":               "",
		"https://www.linkedin.com.example.com/in/alice-example": "",
		"https://examplelinkedin.com/in/alice-example":          "",
		"https://example.com/in/alice-example":                  "",
		"https://profiles.linkedin.com/in/alice-example":        "",
		"https://a1.linkedin.com/in/alice-example":              "",
		"https://de.www.linkedin.com/in/alice-example":          "",
		"https://alice@www.linkedin.com/in/alice-example":       "",
		"https://www.linkedin.com:8443/in/alice-example":        "",
		"https://www.linkedin.com/company/example":              "",
		"https://www.linkedin.com/in":                           "",
		"https://www.linkedin.com/in/":                          "",
		"https://www.linkedin.com/in/alice-example/details":     "",
		"https://www.linkedin.com/in/alice%2Fexample":           "",
		"https://www.linkedin.com/in/alice.example":             "",
		"https://www.linkedin.com/in/alice example":             "",
	} {
		if got := LinkedInProfileSlug(raw); got != want {
			t.Errorf("LinkedInProfileSlug(%q) = %q, want %q", raw, got, want)
		}
	}
}
