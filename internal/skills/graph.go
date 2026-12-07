// Package skills models the skill graph: a forest of skills linked by parent_id.
package skills

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Skill is one node of the graph. ParentID is zero for a root skill.
type Skill struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	ParentID int    `json:"parent_id,omitempty"`
}

// Graph is an immutable, read-only view of the skill graph. It is safe for concurrent use.
type Graph struct {
	byID     map[int]Skill
	byName   map[string]int
	children map[int][]int
	sorted   []Skill
}

type rawSkill struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	ParentID *int   `json:"parent_id"`
}

// Load parses a JSON array of skills. A parent_id that points to an unknown skill is an error,
// and so is a cycle, because both would make ancestor walks meaningless.
func Load(r io.Reader) (*Graph, error) {
	var raw []rawSkill
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode skill graph: %w", err)
	}

	g := &Graph{
		byID:     make(map[int]Skill, len(raw)),
		byName:   make(map[string]int, len(raw)),
		children: make(map[int][]int),
	}
	for _, rs := range raw {
		if rs.ID <= 0 || strings.TrimSpace(rs.Name) == "" {
			return nil, fmt.Errorf("skill %d: id and name are required", rs.ID)
		}
		if _, dup := g.byID[rs.ID]; dup {
			return nil, fmt.Errorf("skill %d: duplicate id", rs.ID)
		}
		s := Skill{ID: rs.ID, Name: rs.Name}
		if rs.ParentID != nil {
			s.ParentID = *rs.ParentID
		}
		g.byID[s.ID] = s
		g.byName[normalize(s.Name)] = s.ID
	}
	for _, s := range g.byID {
		if s.ParentID == 0 {
			continue
		}
		if _, ok := g.byID[s.ParentID]; !ok {
			return nil, fmt.Errorf("skill %d (%s): unknown parent %d", s.ID, s.Name, s.ParentID)
		}
		g.children[s.ParentID] = append(g.children[s.ParentID], s.ID)
	}
	for id := range g.byID {
		if _, err := g.walkUp(id); err != nil {
			return nil, err
		}
	}
	for _, kids := range g.children {
		slices.Sort(kids)
	}
	g.sorted = make([]Skill, 0, len(g.byID))
	for _, s := range g.byID {
		g.sorted = append(g.sorted, s)
	}
	slices.SortFunc(g.sorted, func(a, b Skill) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return g, nil
}

var errCycle = errors.New("cycle in skill graph")

func (g *Graph) walkUp(id int) ([]int, error) {
	var out []int
	seen := map[int]bool{id: true}
	for cur := g.byID[id].ParentID; cur != 0; cur = g.byID[cur].ParentID {
		if seen[cur] {
			return nil, fmt.Errorf("skill %d: %w", id, errCycle)
		}
		seen[cur] = true
		out = append(out, cur)
	}
	return out, nil
}

func normalize(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Len reports the number of skills.
func (g *Graph) Len() int { return len(g.byID) }

// Get returns the skill with the given id.
func (g *Graph) Get(id int) (Skill, bool) {
	s, ok := g.byID[id]
	return s, ok
}

// Name returns the skill name, or a placeholder for unknown ids.
func (g *Graph) Name(id int) string {
	if s, ok := g.byID[id]; ok {
		return s.Name
	}
	return fmt.Sprintf("skill #%d", id)
}

// ByName finds a skill by case-insensitive name.
func (g *Graph) ByName(name string) (Skill, bool) {
	id, ok := g.byName[normalize(name)]
	if !ok {
		return Skill{}, false
	}
	return g.byID[id], true
}

// All returns every skill sorted by name. The caller may modify the returned slice.
func (g *Graph) All() []Skill { return slices.Clone(g.sorted) }

// Ancestors returns the parent chain of id, nearest parent first.
func (g *Graph) Ancestors(id int) []int {
	out, _ := g.walkUp(id) // cycles are rejected by Load
	return out
}

// Depth is the number of ancestors: zero for a root skill.
func (g *Graph) Depth(id int) int { return len(g.Ancestors(id)) }

// Children returns the direct children of id in ascending id order.
func (g *Graph) Children(id int) []int { return slices.Clone(g.children[id]) }

// Siblings returns the other children of id's parent. Root skills have no siblings: sharing
// "no parent" says nothing about how related two skills are.
func (g *Graph) Siblings(id int) []int {
	p := g.byID[id].ParentID
	if p == 0 {
		return nil
	}
	return slices.DeleteFunc(g.Children(p), func(c int) bool { return c == id })
}
