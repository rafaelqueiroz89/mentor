package plan_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rafaelqueiroz89/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// Skill ids from skills.json used across the tests.
const (
	sqlID        = 92
	javaScript   = 7
	typeScript   = 26
	nodeJS       = 33
	nextJS       = 113
	mySQL        = 5
	postgreSQL   = 14
	golang       = 52
	graphQL      = 70
	cSharp       = 91
	restAPI      = 377
	apiID        = 221
	kubernetes   = 88
	devOps       = 177
	reactJS      = 9
	redis        = 19
	docker       = 13
	gitID        = 233
	microservice = 71
)

func newPlanner(t *testing.T) *plan.Planner {
	t.Helper()
	g, err := skills.Load(bytes.NewReader(mentor.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.New(g)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func stack(ids ...int) profile.Goal { return profile.Goal{Kind: profile.GoalStack, SkillIDs: ids} }

func knows(id int, l profile.Level, years float64) profile.UserSkill {
	return profile.UserSkill{SkillID: id, Level: l, Years: years}
}

func gapIDs(gaps []plan.Gap) []int {
	out := make([]int, len(gaps))
	for i, g := range gaps {
		out[i] = g.SkillID
	}
	return out
}

func TestGaps(t *testing.T) {
	p := newPlanner(t)
	tests := []struct {
		name string
		user profile.User
		want []int
	}{
		{
			name: "no goal, no gaps",
			user: profile.User{},
			want: []int{},
		},
		{
			name: "stack goal pulls in parents, root first",
			user: profile.User{Goal: stack(nextJS)},
			want: []int{javaScript, nodeJS, nextJS},
		},
		{
			name: "knowing a child covers the prerequisite",
			user: profile.User{Goal: stack(nextJS), Skills: []profile.UserSkill{knows(typeScript, profile.Advanced, 4)}},
			want: []int{nodeJS, nextJS},
		},
		{
			name: "beginner level does not cover a skill",
			user: profile.User{Goal: stack(nextJS), Skills: []profile.UserSkill{knows(javaScript, profile.Beginner, 0.5)}},
			want: []int{javaScript, nodeJS, nextJS},
		},
		{
			name: "known goal skill is not a gap",
			user: profile.User{Goal: stack(golang, graphQL), Skills: []profile.UserSkill{knows(golang, profile.Expert, 6)}},
			want: []int{graphQL},
		},
		{
			name: "removed skill drops its prerequisites too",
			user: profile.User{Goal: stack(postgreSQL, golang), RemovedGaps: []int{postgreSQL}},
			want: []int{golang},
		},
		{
			name: "added skill comes last with its prerequisites",
			user: profile.User{Goal: stack(golang), AddedGaps: []int{restAPI}},
			want: []int{golang, apiID, restAPI},
		},
		{
			name: "explicit goal skill wins over covered prerequisite",
			user: profile.User{Goal: stack(nextJS, javaScript), Skills: []profile.UserSkill{knows(typeScript, profile.Advanced, 4)}},
			want: []int{javaScript, nodeJS, nextJS},
		},
		{
			name: "explicit goal skill, reversed goal order",
			user: profile.User{Goal: stack(javaScript, nextJS), Skills: []profile.UserSkill{knows(typeScript, profile.Advanced, 4)}},
			want: []int{javaScript, nodeJS, nextJS},
		},
		{
			name: "hand-added ancestor is kept although a descendant is known",
			user: profile.User{Goal: stack(nextJS), Skills: []profile.UserSkill{knows(typeScript, profile.Advanced, 4)}, AddedGaps: []int{javaScript}},
			want: []int{javaScript, nodeJS, nextJS},
		},
		{
			name: "shared prerequisite is listed once",
			user: profile.User{Goal: stack(nextJS, reactJS)},
			want: []int{javaScript, nodeJS, nextJS, reactJS},
		},
		{
			name: "role goal uses the catalog",
			user: profile.User{
				Goal: profile.Goal{Kind: profile.GoalRole, Target: "go-backend"},
				Skills: []profile.UserSkill{
					knows(mySQL, profile.Advanced, 8), knows(docker, profile.Intermediate, 3),
					knows(gitID, profile.Expert, 10), knows(cSharp, profile.Expert, 10),
				},
			},
			want: []int{golang, apiID, restAPI, postgreSQL, microservice, devOps, kubernetes, redis},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := gapIDs(p.Gaps(tt.user))
			if !slices.Equal(got, tt.want) {
				t.Errorf("Gaps() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGapOriginAndPartial(t *testing.T) {
	p := newPlanner(t)
	u := profile.User{
		Goal:      stack(nextJS),
		Skills:    []profile.UserSkill{knows(javaScript, profile.Beginner, 1)},
		AddedGaps: []int{graphQL},
	}
	gaps := p.Gaps(u)
	want := []struct {
		origin  plan.Origin
		partial bool
	}{
		{plan.OriginPrerequisite, true},
		{plan.OriginPrerequisite, false},
		{plan.OriginGoal, false},
		{plan.OriginAdded, false},
	}
	if len(gaps) != len(want) {
		t.Fatalf("got %d gaps, want %d: %+v", len(gaps), len(want), gaps)
	}
	for i, w := range want {
		if gaps[i].Origin != w.origin || gaps[i].Partial != w.partial {
			t.Errorf("gap %d (%s) = %s/partial=%v, want %s/partial=%v",
				i, gaps[i].Name, gaps[i].Origin, gaps[i].Partial, w.origin, w.partial)
		}
	}
}

func TestEstimates(t *testing.T) {
	p := newPlanner(t)
	tests := []struct {
		name   string
		goal   int
		skills []profile.UserSkill
		want   int
	}{
		{"root skill, no transfer", golang, nil, 40},
		{"child skill, parent known", postgreSQL, []profile.UserSkill{knows(sqlID, profile.Advanced, 2)}, 18},
		{"sibling known, under 3 years", postgreSQL, []profile.UserSkill{knows(sqlID, profile.Advanced, 2), knows(mySQL, profile.Intermediate, 2)}, 14},
		{"sibling known, 3+ years", postgreSQL, []profile.UserSkill{knows(mySQL, profile.Advanced, 5)}, 12},
		{"child known halves a parent", javaScript, []profile.UserSkill{knows(typeScript, profile.Advanced, 3)}, 20},
		{"beginner halves the base", golang, []profile.UserSkill{knows(golang, profile.Beginner, 0)}, 20},
		{"beginner sibling gives no transfer", postgreSQL, []profile.UserSkill{knows(sqlID, profile.Advanced, 1), knows(mySQL, profile.Beginner, 1)}, 18},
		{"parent known and already started", nextJS, []profile.UserSkill{knows(nextJS, profile.Beginner, 0), knows(nodeJS, profile.Advanced, 5)}, 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := profile.User{Goal: stack(tt.goal), Skills: tt.skills}
			steps := p.Steps(u, p.Gaps(u))
			i := slices.IndexFunc(steps, func(s profile.Step) bool { return s.SkillID == tt.goal })
			if i < 0 {
				t.Fatalf("goal skill %d not on the path: %+v", tt.goal, steps)
			}
			if steps[i].Hours != tt.want {
				t.Errorf("Hours = %d, want %d (reason: %s)", steps[i].Hours, tt.want, steps[i].Reason)
			}
		})
	}
}

func TestRecomputeKeepsDoneSteps(t *testing.T) {
	p := newPlanner(t)
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	u := profile.User{Goal: stack(nextJS)}
	u.Path = p.Recompute(u, "goal set", t0)
	if u.Path.Version != 1 || len(u.Path.LastChange.Added) != 3 {
		t.Fatalf("first path = v%d, change %+v", u.Path.Version, u.Path.LastChange)
	}

	doneAt := t0.Add(time.Hour)
	u.Path.Steps[0].Done, u.Path.Steps[0].DoneAt = true, &doneAt // JavaScript

	u.Goal = stack(reactJS) // JavaScript stays, Node.js and Next.js go, React.js comes in
	next := p.Recompute(u, "goal changed", t0.Add(2*time.Hour))

	if next.Version != 2 {
		t.Errorf("Version = %d, want 2", next.Version)
	}
	if got := gapIDsOf(next.Steps); !slices.Equal(got, []int{javaScript, reactJS}) {
		t.Fatalf("steps = %v", got)
	}
	if !next.Steps[0].Done || !next.Steps[0].DoneAt.Equal(doneAt) {
		t.Errorf("JavaScript lost its done state: %+v", next.Steps[0])
	}
	c := next.LastChange
	if !slices.Equal(c.Added, []string{"React.js"}) ||
		!slices.Equal(c.Removed, []string{"Node.js", "Next.js"}) ||
		!slices.Equal(c.KeptDone, []string{"JavaScript"}) || c.Cause != "goal changed" {
		t.Errorf("LastChange = %+v", c)
	}
	if step, ok := next.Next(); !ok || step.SkillID != reactJS {
		t.Errorf("Next() = %+v, %v; want React.js", step, ok)
	}
}

func gapIDsOf(steps []profile.Step) []int {
	out := make([]int, len(steps))
	for i, s := range steps {
		out[i] = s.SkillID
	}
	return out
}

func TestValidateGoal(t *testing.T) {
	p := newPlanner(t)
	tests := []struct {
		name    string
		goal    profile.Goal
		wantErr bool
	}{
		{"known role", profile.Goal{Kind: profile.GoalRole, Target: "devops"}, false},
		{"unknown role", profile.Goal{Kind: profile.GoalRole, Target: "astronaut"}, true},
		{"stack", stack(golang), false},
		{"stack with unknown skill", stack(999999), true},
		{"project", profile.Goal{Kind: profile.GoalProject, Target: "CLI tool", SkillIDs: []int{golang}}, false},
		{"project without title", profile.Goal{Kind: profile.GoalProject, SkillIDs: []int{golang}}, true},
		{"empty kind", profile.Goal{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := p.ValidateGoal(tt.goal)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateGoal() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, profile.ErrInvalid) {
				t.Errorf("error %v does not wrap ErrInvalid", err)
			}
		})
	}
}

func TestRolesResolve(t *testing.T) {
	p := newPlanner(t)
	for _, r := range p.Roles() {
		if len(r.SkillIDs) == 0 {
			t.Errorf("role %s has no skills", r.Key)
		}
	}
}
