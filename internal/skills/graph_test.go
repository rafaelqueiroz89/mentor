package skills_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rafaelqueiroz89/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

func loadEmbedded(t *testing.T) *skills.Graph {
	t.Helper()
	g, err := skills.Load(bytes.NewReader(mentor.SkillsJSON))
	if err != nil {
		t.Fatalf("load embedded graph: %v", err)
	}
	return g
}

func TestLoadEmbeddedGraph(t *testing.T) {
	g := loadEmbedded(t)
	if g.Len() < 90 {
		t.Fatalf("Len() = %d, want the full starter-kit graph", g.Len())
	}
	// Jira (225) is listed before its parent Project Management (60): order must not matter.
	if got := g.Ancestors(225); !slices.Equal(got, []int{60}) {
		t.Errorf("Ancestors(Jira) = %v, want [60]", got)
	}
}

func TestLoadRejectsBadGraphs(t *testing.T) {
	tests := []struct {
		name    string
		json    string
		wantErr string
	}{
		{"not json", `{`, "decode"},
		{"missing name", `[{"id":1,"name":""}]`, "required"},
		{"duplicate id", `[{"id":1,"name":"a"},{"id":1,"name":"b"}]`, "duplicate"},
		{"unknown parent", `[{"id":1,"name":"a","parent_id":9}]`, "unknown parent"},
		{"cycle", `[{"id":1,"name":"a","parent_id":2},{"id":2,"name":"b","parent_id":1}]`, "cycle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := skills.Load(strings.NewReader(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestGraphRelations(t *testing.T) {
	g := loadEmbedded(t)
	tests := []struct {
		name string
		got  []int
		want []int
	}{
		{"Next.js ancestors", g.Ancestors(113), []int{33, 7}},
		{"root has no ancestors", g.Ancestors(52), nil},
		{"Azure DevOps ancestors", g.Ancestors(1491), []int{103, 177}},
		{"PostgreSQL siblings include MySQL", pick(g.Siblings(14), 5), []int{5}},
		{"siblings exclude self", pick(g.Siblings(14), 14), nil},
		{"root has no siblings", g.Siblings(52), nil},
		{"Node.js children", g.Children(33), []int{49, 113, 163}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !slices.Equal(tt.got, tt.want) {
				t.Errorf("got %v, want %v", tt.got, tt.want)
			}
		})
	}
}

func pick(ids []int, want int) []int {
	if slices.Contains(ids, want) {
		return []int{want}
	}
	return nil
}

func TestByNameIsCaseInsensitive(t *testing.T) {
	g := loadEmbedded(t)
	for _, name := range []string{"golang", "  GoLang ", "Golang"} {
		s, ok := g.ByName(name)
		if !ok || s.ID != 52 {
			t.Errorf("ByName(%q) = %+v, %v; want Golang (52)", name, s, ok)
		}
	}
	if _, ok := g.ByName("COBOL"); ok {
		t.Error("ByName(COBOL) found a skill, want none")
	}
}

func TestCycleErrorIsWrapped(t *testing.T) {
	_, err := skills.Load(strings.NewReader(`[{"id":1,"name":"a","parent_id":1}]`))
	if err == nil {
		t.Fatal("want error for self-parent")
	}
	if errors.Unwrap(err) == nil {
		t.Errorf("error %q is not wrapped", err)
	}
}
