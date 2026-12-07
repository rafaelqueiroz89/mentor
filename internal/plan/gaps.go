package plan

import (
	"slices"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// Origin says why a skill is on the gap list.
type Origin string

// Gap origins.
const (
	OriginGoal         Origin = "goal"         // the goal asks for it directly
	OriginPrerequisite Origin = "prerequisite" // an ancestor of a goal or added skill in the graph
	OriginAdded        Origin = "added"        // the user added it by hand
)

// Gap is a skill the user still needs for the goal.
type Gap struct {
	SkillID int    `json:"skill_id"`
	Name    string `json:"name"`
	Origin  Origin `json:"origin"`
	For     string `json:"for"`     // the goal or skill that requires it
	Partial bool   `json:"partial"` // the user has it at beginner level
}

// covered reports whether the user already has id well enough to skip it. A skill counts as
// covered at intermediate level or above. A prerequisite also counts as covered when the user
// knows one of its descendants: someone fluent in TypeScript does not need a JavaScript step.
func (p *Planner) covered(u *profile.User, id int, origin Origin) bool {
	if s, ok := u.Skill(id); ok && s.Level >= profile.Intermediate {
		return true
	}
	if origin != OriginPrerequisite {
		return false
	}
	for _, s := range u.Skills {
		if s.Level >= profile.Intermediate && slices.Contains(p.graph.Ancestors(s.SkillID), id) {
			return true
		}
	}
	return false
}

// Gaps lists the skills missing for the user's goal, prerequisites first. It starts from the
// goal's skills, walks parent_id upwards to add prerequisites, drops what the user already
// knows or removed, and appends skills the user added by hand.
func (p *Planner) Gaps(u profile.User) []Gap {
	if u.Goal.IsZero() {
		return nil
	}
	goalTitle := p.GoalTitle(u.Goal)

	// Explicit requirements (goal skills, then hand-added ones) are known up front, so a skill
	// that is also some other skill's prerequisite keeps its explicit origin and coverage rule
	// whichever way round it is reached.
	type req struct {
		origin  Origin
		forWhat string
	}
	explicit := map[int]req{}
	for _, id := range p.GoalSkills(u.Goal) {
		explicit[id] = req{OriginGoal, goalTitle}
	}
	for _, id := range u.AddedGaps {
		if _, ok := explicit[id]; !ok {
			explicit[id] = req{OriginAdded, "your own list"}
		}
	}

	var (
		out  []Gap
		seen = map[int]bool{}
	)
	add := func(id int, origin Origin, forWhat string) {
		if seen[id] || slices.Contains(u.RemovedGaps, id) {
			return
		}
		seen[id] = true
		if r, ok := explicit[id]; ok {
			origin, forWhat = r.origin, r.forWhat
		}
		if p.covered(&u, id, origin) {
			return
		}
		s, known := u.Skill(id)
		out = append(out, Gap{
			SkillID: id,
			Name:    p.graph.Name(id),
			Origin:  origin,
			For:     forWhat,
			Partial: known && s.Level == profile.Beginner,
		})
	}
	withPrereqs := func(id int, origin Origin, forWhat string) {
		if slices.Contains(u.RemovedGaps, id) {
			return // dropping a skill also drops the prerequisites it would have pulled in
		}
		anc := p.graph.Ancestors(id)
		for i := len(anc) - 1; i >= 0; i-- { // root first
			add(anc[i], OriginPrerequisite, p.graph.Name(id))
		}
		add(id, origin, forWhat)
	}

	for _, id := range p.GoalSkills(u.Goal) {
		withPrereqs(id, OriginGoal, goalTitle)
	}
	for _, id := range u.AddedGaps {
		withPrereqs(id, OriginAdded, "your own list")
	}
	return out
}

// Excluded lists the user's removals that actually take something off the path: skills in
// RemovedGaps that would be gaps if the user had not removed them. A removal the user no longer
// needs (they have since learned the skill) is not listed.
func (p *Planner) Excluded(u profile.User) []int {
	if len(u.RemovedGaps) == 0 {
		return nil
	}
	all := u
	all.RemovedGaps = nil
	var out []int
	for _, g := range p.Gaps(all) {
		if slices.Contains(u.RemovedGaps, g.SkillID) {
			out = append(out, g.SkillID)
		}
	}
	return out
}

// IsGap reports whether skillID is currently on the user's gap list.
func (p *Planner) IsGap(u profile.User, skillID int) bool {
	return slices.ContainsFunc(p.Gaps(u), func(g Gap) bool { return g.SkillID == skillID })
}
