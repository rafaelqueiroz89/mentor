// Package profile defines the domain types Mentor stores: a user's skills, goal and learning
// path. It has no behaviour beyond validation and small accessors.
package profile

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalid marks input that fails validation. Callers check it with errors.Is.
var ErrInvalid = errors.New("invalid input")

// ErrNotFound marks a missing user or step. Callers check it with errors.Is.
var ErrNotFound = errors.New("not found")

// Level is self-assessed proficiency in a skill.
type Level int

// Proficiency levels, lowest first. The zero value is not a valid level.
const (
	Beginner Level = iota + 1
	Intermediate
	Advanced
	Expert
)

var levelNames = [...]string{Beginner: "beginner", Intermediate: "intermediate", Advanced: "advanced", Expert: "expert"}

// Levels lists every valid level, lowest first.
func Levels() []Level { return []Level{Beginner, Intermediate, Advanced, Expert} }

func (l Level) String() string {
	if l < Beginner || l > Expert {
		return fmt.Sprintf("Level(%d)", int(l))
	}
	return levelNames[l]
}

// Valid reports whether l is one of the defined levels.
func (l Level) Valid() bool { return l >= Beginner && l <= Expert }

// MarshalText encodes the level by name, so JSON reads "advanced" rather than 3.
func (l Level) MarshalText() ([]byte, error) {
	if !l.Valid() {
		return nil, fmt.Errorf("level %d: %w", int(l), ErrInvalid)
	}
	return []byte(l.String()), nil
}

// UnmarshalText accepts a level name, case-insensitive.
func (l *Level) UnmarshalText(b []byte) error {
	p, err := ParseLevel(string(b))
	if err != nil {
		return err
	}
	*l = p
	return nil
}

// ParseLevel parses a level name such as "advanced".
func ParseLevel(s string) (Level, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, l := range Levels() {
		if levelNames[l] == s {
			return l, nil
		}
	}
	return 0, fmt.Errorf("level %q: want beginner, intermediate, advanced or expert: %w", s, ErrInvalid)
}

// UserSkill is a skill the user already has.
type UserSkill struct {
	SkillID int     `json:"skill_id"`
	Level   Level   `json:"level"`
	Years   float64 `json:"years"`
}

// Validate checks level and years. It does not check that the skill exists in the graph.
func (s UserSkill) Validate() error {
	if s.SkillID <= 0 {
		return fmt.Errorf("skill_id %d: %w", s.SkillID, ErrInvalid)
	}
	if !s.Level.Valid() {
		return fmt.Errorf("skill %d: level is required: %w", s.SkillID, ErrInvalid)
	}
	if !(s.Years >= 0 && s.Years <= 60) { // written this way round so NaN fails too
		return fmt.Errorf("skill %d: years %.1f out of range 0-60: %w", s.SkillID, s.Years, ErrInvalid)
	}
	return nil
}

// GoalKind says what the user is aiming for.
type GoalKind string

// Goal kinds from the challenge brief: a role, a project or a new stack.
const (
	GoalRole    GoalKind = "role"    // Target is a role key from the plan catalog
	GoalStack   GoalKind = "stack"   // SkillIDs holds the stack's skill(s)
	GoalProject GoalKind = "project" // Target is a project title, SkillIDs the skills it needs
)

// Goal is what the learning path leads to.
type Goal struct {
	Kind     GoalKind `json:"kind"`
	Target   string   `json:"target,omitempty"`
	SkillIDs []int    `json:"skill_ids,omitempty"`
}

// IsZero reports whether no goal is set.
func (g Goal) IsZero() bool { return g.Kind == "" }

// Validate checks the goal's shape. Role keys and skill ids are checked by the plan package,
// which owns the catalog and the graph.
func (g Goal) Validate() error {
	switch g.Kind {
	case GoalRole:
		if strings.TrimSpace(g.Target) == "" {
			return fmt.Errorf("role goal needs a target role: %w", ErrInvalid)
		}
	case GoalStack:
		if len(g.SkillIDs) == 0 {
			return fmt.Errorf("stack goal needs at least one skill: %w", ErrInvalid)
		}
	case GoalProject:
		if strings.TrimSpace(g.Target) == "" || len(g.SkillIDs) == 0 {
			return fmt.Errorf("project goal needs a title and at least one skill: %w", ErrInvalid)
		}
	default:
		return fmt.Errorf("goal kind %q: want role, stack or project: %w", g.Kind, ErrInvalid)
	}
	return nil
}

// Source says who produced the current ordering and estimates of a path.
type Source string

// Path sources.
const (
	SourceGraph  Source = "graph"  // deterministic, from the skill graph
	SourceMentor Source = "mentor" // tailored by the LLM
)

// Step is one skill to learn.
type Step struct {
	SkillID    int        `json:"skill_id"`
	Name       string     `json:"name"`
	Hours      int        `json:"hours"`
	Reason     string     `json:"reason"`                // why it is on the path and how the estimate was reached
	MentorNote string     `json:"mentor_note,omitempty"` // tailored advice, e.g. what to skim
	VideoQuery string     `json:"video_query,omitempty"` // Mentor's YouTube search for this learner, e.g. "goroutines for C# developers"
	Done       bool       `json:"done"`
	DoneAt     *time.Time `json:"done_at,omitempty"`
}

// Change summarises what a recompute did to the path.
type Change struct {
	Added    []string `json:"added,omitempty"`
	Removed  []string `json:"removed,omitempty"`
	KeptDone []string `json:"kept_done,omitempty"`
	Cause    string   `json:"cause"`
}

// Empty reports whether the change added or removed nothing.
func (c Change) Empty() bool { return len(c.Added) == 0 && len(c.Removed) == 0 }

// MentorStatus records the outcome of the last Mentor call, so the UI can say why it fell back.
type MentorStatus struct {
	OK     bool      `json:"ok"`
	Reason string    `json:"reason,omitempty"` // short machine-friendly reason: disabled, timeout, error, invalid
	Notice string    `json:"notice"`           // human-readable sentence for the UI
	At     time.Time `json:"at"`
}

// Path is the ordered learning path for the user's current goal.
type Path struct {
	Version     int           `json:"version"`
	Steps       []Step        `json:"steps"`
	Source      Source        `json:"source"`
	Summary     string        `json:"summary,omitempty"` // Mentor's overview of the plan
	Mentor      *MentorStatus `json:"mentor,omitempty"`
	LastChange  *Change       `json:"last_change,omitempty"`
	GeneratedAt time.Time     `json:"generated_at"`
}

// Next returns the first step that is not done, and false when the path is complete or empty.
func (p *Path) Next() (Step, bool) {
	if p == nil {
		return Step{}, false
	}
	for _, s := range p.Steps {
		if !s.Done {
			return s, true
		}
	}
	return Step{}, false
}

// Progress reports done steps, total steps and hours left.
func (p *Path) Progress() (done, total, hoursLeft int) {
	if p == nil {
		return 0, 0, 0
	}
	for _, s := range p.Steps {
		if s.Done {
			done++
		} else {
			hoursLeft += s.Hours
		}
	}
	return done, len(p.Steps), hoursLeft
}

// Answer is the last question asked to Mentor and its reply.
type Answer struct {
	Question string    `json:"question"`
	Text     string    `json:"text"`
	Source   Source    `json:"source"`
	Notice   string    `json:"notice,omitempty"`
	At       time.Time `json:"at"`
	// Stale is set when the profile or path changed after the answer was given.
	Stale bool `json:"stale,omitempty"`
}

// User is the aggregate Mentor stores: profile, goal, gap overrides and path.
type User struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Skills      []UserSkill `json:"skills"`
	Goal        Goal        `json:"goal"`
	AddedGaps   []int       `json:"added_gaps,omitempty"`   // skills the user added to the gap list
	RemovedGaps []int       `json:"removed_gaps,omitempty"` // goal skills the user chose to drop
	Revision    int         `json:"revision"`               // bumped on every change; detects stale LLM answers
	Path        *Path       `json:"path,omitempty"`
	LastAnswer  *Answer     `json:"last_answer,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// Skill returns the user's entry for skillID.
func (u *User) Skill(skillID int) (UserSkill, bool) {
	for _, s := range u.Skills {
		if s.SkillID == skillID {
			return s, true
		}
	}
	return UserSkill{}, false
}
