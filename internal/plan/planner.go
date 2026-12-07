// Package plan turns a profile and a goal into gaps and an ordered learning path. It is pure:
// no I/O, no clock reads (callers pass the time in), so every rule is covered by table tests.
package plan

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// Role is a target role from the built-in catalog, defined by the skills it needs.
type Role struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	SkillIDs []int  `json:"skill_ids"`
}

// roleSpec lists roles by skill name so the catalog stays readable; New resolves the names.
var roleSpec = []struct {
	key, title string
	skills     []string
}{
	{"go-backend", "Go backend developer", []string{"Golang", "REST API", "PostgreSQL", "Docker", "Git", "Microservices", "Kubernetes", "Redis"}},
	{"frontend-react", "React frontend developer", []string{"HTML", "CSS", "TypeScript", "React.js", "Next.js", "Jest", "Git"}},
	{"devops", "DevOps / platform engineer", []string{"Linux", "Bash", "Docker", "Kubernetes", "Terraform", "GitHub Actions", "AWS", "Grafana"}},
	{"ai-engineer", "AI engineer", []string{"Python", "FastAPI", "Prompt Engineering", "AI Engineering", "RAG", "LangChain", "Docker"}},
	{"data-engineer", "Data engineer", []string{"Python", "SQL", "PostgreSQL", "Pandas", "Data Engineering", "AWS", "Docker"}},
	{"node-backend", "Node.js backend developer", []string{"TypeScript", "Node.js", "Nest.js", "REST API", "PostgreSQL", "Docker", "Jest"}},
}

// Planner computes gaps and paths against one skill graph and role catalog.
type Planner struct {
	graph *skills.Graph
	roles []Role
}

// New builds a Planner and resolves the role catalog against the graph. An unknown skill name in
// the catalog is a programming error and fails fast.
func New(g *skills.Graph) (*Planner, error) {
	p := &Planner{graph: g}
	for _, spec := range roleSpec {
		r := Role{Key: spec.key, Title: spec.title}
		for _, name := range spec.skills {
			s, ok := g.ByName(name)
			if !ok {
				return nil, fmt.Errorf("role %s: unknown skill %q", spec.key, name)
			}
			r.SkillIDs = append(r.SkillIDs, s.ID)
		}
		p.roles = append(p.roles, r)
	}
	return p, nil
}

// Graph returns the skill graph the planner uses.
func (p *Planner) Graph() *skills.Graph { return p.graph }

// Roles returns a deep copy of the role catalog, so callers cannot change the planner.
func (p *Planner) Roles() []Role {
	out := make([]Role, len(p.roles))
	for i, r := range p.roles {
		r.SkillIDs = slices.Clone(r.SkillIDs)
		out[i] = r
	}
	return out
}

// Role looks up a role by key.
func (p *Planner) Role(key string) (Role, bool) {
	for _, r := range p.roles {
		if r.Key == key {
			r.SkillIDs = slices.Clone(r.SkillIDs)
			return r, true
		}
	}
	return Role{}, false
}

// ValidateGoal checks the goal's shape and that its role and skills exist.
func (p *Planner) ValidateGoal(g profile.Goal) error {
	if err := g.Validate(); err != nil {
		return err
	}
	if g.Kind == profile.GoalRole {
		if _, ok := p.Role(g.Target); !ok {
			return fmt.Errorf("unknown role %q: %w", g.Target, profile.ErrInvalid)
		}
		return nil
	}
	for _, id := range g.SkillIDs {
		if _, ok := p.graph.Get(id); !ok {
			return fmt.Errorf("goal skill %d is not in the skill graph: %w", id, profile.ErrInvalid)
		}
	}
	return nil
}

// ValidateSkill checks a user skill entry against the graph.
func (p *Planner) ValidateSkill(s profile.UserSkill) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if _, ok := p.graph.Get(s.SkillID); !ok {
		return fmt.Errorf("skill %d is not in the skill graph: %w", s.SkillID, profile.ErrInvalid)
	}
	return nil
}

// GoalSkills returns the skills the goal asks for directly, before prerequisites.
func (p *Planner) GoalSkills(g profile.Goal) []int {
	if g.Kind == profile.GoalRole {
		r, _ := p.Role(g.Target)
		return slices.Clone(r.SkillIDs)
	}
	return slices.Clone(g.SkillIDs)
}

// GoalTitle is a short human description of the goal.
func (p *Planner) GoalTitle(g profile.Goal) string {
	switch g.Kind {
	case profile.GoalRole:
		if r, ok := p.Role(g.Target); ok {
			return r.Title
		}
		return g.Target
	case profile.GoalStack:
		names := make([]string, 0, len(g.SkillIDs))
		for _, id := range g.SkillIDs {
			names = append(names, p.graph.Name(id))
		}
		return "the " + strings.Join(names, " + ") + " stack"
	case profile.GoalProject:
		return "project " + g.Target
	}
	return "no goal"
}
