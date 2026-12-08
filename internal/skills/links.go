package skills

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"slices"
)

// Link is a piece of official learning material for a skill: the project's own documentation,
// a specification or the vendor's guide.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Links maps skill ids to their official learning material. The zero value has no links.
type Links struct {
	byID map[int][]Link
}

// LoadLinks reads a JSON list of {"skill_id", "links": [{"title", "url"}]} entries. Every skill
// must exist in g, appear once, and have only https links with a title, so a typo in the curated
// file fails at startup instead of showing a broken link.
func LoadLinks(r io.Reader, g *Graph) (Links, error) {
	var raw []struct {
		SkillID int    `json:"skill_id"`
		Links   []Link `json:"links"`
	}
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return Links{}, fmt.Errorf("decode links: %w", err)
	}
	byID := make(map[int][]Link, len(raw))
	for _, e := range raw {
		if _, ok := g.Get(e.SkillID); !ok {
			return Links{}, fmt.Errorf("links: skill %d is not in the graph", e.SkillID)
		}
		if _, dup := byID[e.SkillID]; dup {
			return Links{}, fmt.Errorf("links: skill %d listed twice", e.SkillID)
		}
		for _, l := range e.Links {
			u, err := url.Parse(l.URL)
			if err != nil || u.Scheme != "https" || u.Host == "" || l.Title == "" {
				return Links{}, fmt.Errorf("links: skill %d: want a title and an https URL, got %q %q", e.SkillID, l.Title, l.URL)
			}
		}
		byID[e.SkillID] = e.Links
	}
	return Links{byID: byID}, nil
}

// For returns the official material for a skill, or nil when there is none.
func (l Links) For(skillID int) []Link { return slices.Clone(l.byID[skillID]) }

// Len reports how many skills have links.
func (l Links) Len() int { return len(l.byID) }
