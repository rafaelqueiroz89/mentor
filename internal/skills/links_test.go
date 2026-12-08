package skills_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rafaelqueiroz89/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// TestEmbeddedLinks checks the curated file: it loads, and covers the core languages.
func TestEmbeddedLinks(t *testing.T) {
	g := loadEmbedded(t)
	links, err := skills.LoadLinks(bytes.NewReader(mentor.LinksJSON), g)
	if err != nil {
		t.Fatal(err)
	}
	if links.Len() < 80 {
		t.Errorf("only %d skills have links", links.Len())
	}
	for _, name := range []string{"Golang", "Python", "JavaScript", "Docker", "Git", "PostgreSQL"} {
		s, ok := g.ByName(name)
		if !ok {
			t.Fatalf("%s not in graph", name)
		}
		if len(links.For(s.ID)) == 0 {
			t.Errorf("%s has no official links", name)
		}
	}
}

func TestLoadLinksRejects(t *testing.T) {
	g := loadEmbedded(t)
	tests := []struct{ name, json, want string }{
		{"unknown skill", `[{"skill_id": 999999, "links": [{"title": "x", "url": "https://x.dev"}]}]`, "not in the graph"},
		{"duplicate", `[{"skill_id": 52, "links": []}, {"skill_id": 52, "links": []}]`, "twice"},
		{"plain http", `[{"skill_id": 52, "links": [{"title": "Go", "url": "http://go.dev"}]}]`, "https"},
		{"javascript url", `[{"skill_id": 52, "links": [{"title": "Go", "url": "javascript:alert(1)"}]}]`, "https"},
		{"no title", `[{"skill_id": 52, "links": [{"title": "", "url": "https://go.dev"}]}]`, "title"},
		{"unknown field", `[{"skill_id": 52, "links": [], "extra": 1}]`, "unknown field"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := skills.LoadLinks(strings.NewReader(tt.json), g)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestLinksZeroValue(t *testing.T) {
	var l skills.Links
	if l.For(52) != nil || l.Len() != 0 {
		t.Error("zero Links should have no links")
	}
}
