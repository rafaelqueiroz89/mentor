package plan

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// Base effort in hours to reach working proficiency, before transfer discounts. Root skills are
// whole languages or domains; child skills are frameworks and tools on top of a parent.
const (
	baseRootHours  = 40
	baseChildHours = 24
	minHours       = 4
)

// estimate returns the hours for a gap and a sentence explaining them. It applies at most one
// transfer discount (the best one) so the explanation stays readable, plus a discount for a
// skill the user has already started.
func (p *Planner) estimate(u *profile.User, g Gap) (int, string) {
	hours := float64(baseChildHours)
	why := []string{fmt.Sprintf("base %dh for a framework or tool", baseChildHours)}
	if p.graph.Depth(g.SkillID) == 0 {
		hours = baseRootHours
		why = []string{fmt.Sprintf("base %dh for a language or domain", baseRootHours)}
	}

	factor, transfer := 1.0, ""
	consider := func(f float64, reason string) {
		if f < factor {
			factor, transfer = f, reason
		}
	}
	for _, sib := range p.graph.Siblings(g.SkillID) {
		if s, ok := u.Skill(sib); ok && s.Level >= profile.Intermediate {
			f := 0.6
			if s.Years >= 3 {
				f = 0.5
			}
			parent, _ := p.graph.Get(g.SkillID)
			consider(f, fmt.Sprintf("you know %s (%gy), a sibling under %s", p.graph.Name(sib), s.Years, p.graph.Name(parent.ParentID)))
		}
	}
	if sk, _ := p.graph.Get(g.SkillID); sk.ParentID != 0 {
		if s, ok := u.Skill(sk.ParentID); ok && s.Level >= profile.Intermediate {
			consider(0.75, fmt.Sprintf("builds on %s, which you know", p.graph.Name(sk.ParentID)))
		}
	}
	for _, child := range p.graph.Children(g.SkillID) {
		if s, ok := u.Skill(child); ok && s.Level >= profile.Intermediate {
			consider(0.5, fmt.Sprintf("you already use %s, which is built on it", p.graph.Name(child)))
		}
	}
	if transfer != "" {
		hours *= factor
		why = append(why, fmt.Sprintf("%s: x%.2g", transfer, factor))
	}
	if g.Partial {
		hours *= 0.5
		why = append(why, "you have started it (beginner): x0.5")
	}

	h := max(minHours, int(hours/2+0.5)*2) // round to an even number of hours
	return h, strings.Join(why, "; ")
}

// Steps turns gaps into path steps, keeping the gap order (prerequisites first).
func (p *Planner) Steps(u profile.User, gaps []Gap) []profile.Step {
	steps := make([]profile.Step, 0, len(gaps))
	for _, g := range gaps {
		hours, why := p.estimate(&u, g)
		var origin string
		switch g.Origin {
		case OriginGoal:
			origin = "Needed for " + g.For
		case OriginPrerequisite:
			origin = "Prerequisite of " + g.For + " in the skill graph"
		case OriginAdded:
			origin = "Added by you"
		}
		steps = append(steps, profile.Step{
			SkillID: g.SkillID,
			Name:    g.Name,
			Hours:   hours,
			Reason:  origin + ". Estimate: " + why + ".",
		})
	}
	return steps
}

// Recompute builds a fresh deterministic path for the user's current goal and gaps. Steps that
// were done in the old path and are still on the new one stay done; the returned path records
// what was added, removed and kept, with cause as the reason for the change.
func (p *Planner) Recompute(u profile.User, cause string, now time.Time) *profile.Path {
	steps := p.Steps(u, p.Gaps(u))
	next := &profile.Path{
		Steps:       steps,
		Source:      profile.SourceGraph,
		GeneratedAt: now,
		Version:     1,
	}
	old := u.Path
	change := profile.Change{Cause: cause}
	if old != nil {
		next.Version = old.Version + 1
	}

	oldDone := map[int]profile.Step{}
	oldIDs := map[int]bool{}
	if old != nil {
		for _, s := range old.Steps {
			oldIDs[s.SkillID] = true
			if s.Done {
				oldDone[s.SkillID] = s
			}
		}
	}
	newIDs := map[int]bool{}
	for i := range next.Steps {
		s := &next.Steps[i]
		newIDs[s.SkillID] = true
		if d, ok := oldDone[s.SkillID]; ok {
			s.Done, s.DoneAt = true, d.DoneAt
			change.KeptDone = append(change.KeptDone, s.Name)
		}
		if !oldIDs[s.SkillID] {
			change.Added = append(change.Added, s.Name)
		}
	}
	if old != nil {
		for _, s := range old.Steps {
			if !newIDs[s.SkillID] {
				change.Removed = append(change.Removed, s.Name)
			}
		}
	}
	next.LastChange = &change
	return next
}

// SameSteps reports whether two paths cover exactly the same skills, in any order.
func SameSteps(a, b []profile.Step) bool {
	ids := func(steps []profile.Step) []int {
		out := make([]int, len(steps))
		for i, s := range steps {
			out[i] = s.SkillID
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(ids(a), ids(b))
}
