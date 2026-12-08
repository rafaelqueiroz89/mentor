// Package app holds Mentor's use cases. It loads a user, applies one change through the plan
// package, keeps the learning path in step, calls the Mentor advisor with a deadline, and falls
// back to the deterministic path with a notice whenever the advisor fails.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// Store persists users. Get returns an error wrapping profile.ErrNotFound for unknown ids.
type Store interface {
	Get(ctx context.Context, id string) (profile.User, error)
	List(ctx context.Context) ([]profile.User, error)
	Save(ctx context.Context, u profile.User) error
}

// Config tunes the service. Zero values get defaults.
type Config struct {
	MentorTimeout time.Duration    // deadline for one Mentor call; default 20s
	ModelName     string           // shown in notices, e.g. "claude-opus-5-5"
	Now           func() time.Time // clock, replaceable in tests
	Links         skills.Links     // official learning material per skill; may be empty
}

// Service implements Mentor's use cases. It is safe for concurrent use.
type Service struct {
	store   Store
	planner *plan.Planner
	advisor mentor.Advisor
	log     *slog.Logger
	cfg     Config

	// mu serialises read-modify-write cycles on users. It is never held during an LLM call.
	mu sync.Mutex
}

// New wires a Service.
func New(store Store, planner *plan.Planner, advisor mentor.Advisor, log *slog.Logger, cfg Config) *Service {
	if cfg.MentorTimeout <= 0 {
		cfg.MentorTimeout = 20 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ModelName == "" {
		cfg.ModelName = "Claude"
	}
	return &Service{store: store, planner: planner, advisor: advisor, log: log, cfg: cfg}
}

// Skills lists every skill in the graph, sorted by name.
func (s *Service) Skills() []skills.Skill { return s.planner.Graph().All() }

// SkillName returns the name of a skill, or a placeholder for an unknown id.
func (s *Service) SkillName(id int) string { return s.planner.Graph().Name(id) }

// LinksFor returns the official learning material for a skill, or nil when there is none.
func (s *Service) LinksFor(id int) []skills.Link { return s.cfg.Links.For(id) }

// Roles lists the role catalog.
func (s *Service) Roles() []plan.Role { return s.planner.Roles() }

// GoalTitle describes a goal for people, for example "Go backend developer".
func (s *Service) GoalTitle(g profile.Goal) string { return s.planner.GoalTitle(g) }

// MentorTimeout is the configured deadline for one Mentor call.
func (s *Service) MentorTimeout() time.Duration { return s.cfg.MentorTimeout }

// User returns one user.
func (s *Service) User(ctx context.Context, id string) (profile.User, error) {
	return s.store.Get(ctx, id)
}

// Users lists all users.
func (s *Service) Users(ctx context.Context) ([]profile.User, error) {
	return s.store.List(ctx)
}

// CreateUser stores a new, empty profile.
func (s *Service) CreateUser(ctx context.Context, name string) (profile.User, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return profile.User{}, fmt.Errorf("name must be 1-80 characters: %w", profile.ErrInvalid)
	}
	id, err := newID()
	if err != nil {
		return profile.User{}, err
	}
	now := s.cfg.Now()
	u := profile.User{ID: id, Name: name, CreatedAt: now, UpdatedAt: now}
	if err := s.store.Save(ctx, u); err != nil {
		return profile.User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

func newID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// update loads a user, applies fn and saves the result, all under s.mu. When fn reports that the
// path is affected, the path is recomputed deterministically with cause as the reason.
func (s *Service) update(ctx context.Context, id string, fn func(u *profile.User) (cause string, err error)) (profile.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.store.Get(ctx, id)
	if err != nil {
		return profile.User{}, err
	}
	// Any change other than a new answer makes the saved answer outdated; Ask replaces it in fn.
	if u.LastAnswer != nil {
		u.LastAnswer.Stale = true
	}
	cause, err := fn(&u)
	if err != nil {
		return profile.User{}, err
	}
	if cause != "" {
		s.recompute(&u, cause)
	}
	u.Revision++
	u.UpdatedAt = s.cfg.Now()
	if err := s.store.Save(ctx, u); err != nil {
		return profile.User{}, fmt.Errorf("save user %s: %w", id, err)
	}
	return u, nil
}

// recompute rebuilds the deterministic path. Mentor's tailoring is dropped because it was made
// for a different set of steps; the notice tells the user they can ask Mentor again.
func (s *Service) recompute(u *profile.User, cause string) {
	if u.Goal.IsZero() {
		u.Path = nil
		return
	}
	wasTailored := u.Path != nil && u.Path.Source == profile.SourceMentor
	u.Path = s.planner.Recompute(*u, cause, s.cfg.Now())
	if wasTailored {
		u.Path.Mentor = &profile.MentorStatus{
			Reason: "stale",
			Notice: "The path changed, so Mentor's tailoring was reset to the graph-based path. Ask Mentor to tailor it again.",
			At:     s.cfg.Now(),
		}
	}
}

// SetSkills replaces the user's skill list. Duplicate skill ids keep the last entry.
func (s *Service) SetSkills(ctx context.Context, id string, skills []profile.UserSkill) (profile.User, error) {
	for _, sk := range skills {
		if err := s.planner.ValidateSkill(sk); err != nil {
			return profile.User{}, err
		}
	}
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		u.Skills = dedupeSkills(skills)
		return "skills updated", nil
	})
}

// UpsertSkill adds a skill or updates its level and years.
func (s *Service) UpsertSkill(ctx context.Context, id string, sk profile.UserSkill) (profile.User, error) {
	if err := s.planner.ValidateSkill(sk); err != nil {
		return profile.User{}, err
	}
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		u.Skills = dedupeSkills(append(u.Skills, sk))
		return "you updated " + s.planner.Graph().Name(sk.SkillID), nil
	})
}

// RemoveSkill deletes a skill from the profile.
func (s *Service) RemoveSkill(ctx context.Context, id string, skillID int) (profile.User, error) {
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		n := len(u.Skills)
		u.Skills = slices.DeleteFunc(u.Skills, func(x profile.UserSkill) bool { return x.SkillID == skillID })
		if len(u.Skills) == n {
			return "", fmt.Errorf("skill %d is not in the profile: %w", skillID, profile.ErrNotFound)
		}
		return "you removed " + s.planner.Graph().Name(skillID), nil
	})
}

func dedupeSkills(in []profile.UserSkill) []profile.UserSkill {
	out := make([]profile.UserSkill, 0, len(in))
	for _, sk := range in {
		if i := slices.IndexFunc(out, func(x profile.UserSkill) bool { return x.SkillID == sk.SkillID }); i >= 0 {
			out[i] = sk
			continue
		}
		out = append(out, sk)
	}
	return out
}

// SetGoal changes the goal. Skills removed from the old goal's gaps are forgotten; skills the user
// added by hand are kept.
func (s *Service) SetGoal(ctx context.Context, id string, g profile.Goal) (profile.User, error) {
	g.Target = strings.TrimSpace(g.Target)
	if err := s.planner.ValidateGoal(g); err != nil {
		return profile.User{}, err
	}
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		u.Goal = g
		u.RemovedGaps = nil
		return "goal changed to " + s.planner.GoalTitle(g), nil
	})
}

// Gaps lists the skills missing for the user's goal.
func (s *Service) Gaps(ctx context.Context, id string) ([]plan.Gap, error) {
	u, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.planner.Gaps(u), nil
}

// AddGap puts a skill on the gap list.
func (s *Service) AddGap(ctx context.Context, id string, skillID int) (profile.User, error) {
	if _, ok := s.planner.Graph().Get(skillID); !ok {
		return profile.User{}, fmt.Errorf("skill %d is not in the skill graph: %w", skillID, profile.ErrInvalid)
	}
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		if u.Goal.IsZero() {
			return "", fmt.Errorf("set a goal before adding gaps: %w", profile.ErrInvalid)
		}
		if sk, ok := u.Skill(skillID); ok && sk.Level >= profile.Intermediate {
			return "", fmt.Errorf("you already know %s (%s); lower its level in your profile to learn it again: %w",
				s.planner.Graph().Name(skillID), sk.Level, profile.ErrInvalid)
		}
		u.RemovedGaps = slices.DeleteFunc(u.RemovedGaps, func(x int) bool { return x == skillID })
		if !slices.Contains(u.AddedGaps, skillID) {
			u.AddedGaps = append(u.AddedGaps, skillID)
		}
		return "you added " + s.planner.Graph().Name(skillID), nil
	})
}

// RemoveGap takes a skill off the gap list. A skill the user added by hand is simply un-added; a
// skill the goal still requires is recorded in RemovedGaps, so RestoreGap can bring it back.
func (s *Service) RemoveGap(ctx context.Context, id string, skillID int) (profile.User, error) {
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		added := slices.Contains(u.AddedGaps, skillID)
		if !added && !s.planner.IsGap(*u, skillID) {
			return "", fmt.Errorf("%s is not on the gap list: %w", s.planner.Graph().Name(skillID), profile.ErrNotFound)
		}
		u.AddedGaps = slices.DeleteFunc(u.AddedGaps, func(x int) bool { return x == skillID })
		if s.planner.IsGap(*u, skillID) && !slices.Contains(u.RemovedGaps, skillID) {
			u.RemovedGaps = append(u.RemovedGaps, skillID)
		}
		return "you removed " + s.planner.Graph().Name(skillID), nil
	})
}

// SetStepDone marks a step done or not done. It does not change the path's shape.
func (s *Service) SetStepDone(ctx context.Context, id string, skillID int, done bool) (profile.User, error) {
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		if u.Path == nil {
			return "", fmt.Errorf("no learning path yet: %w", profile.ErrNotFound)
		}
		i := slices.IndexFunc(u.Path.Steps, func(st profile.Step) bool { return st.SkillID == skillID })
		if i < 0 {
			return "", fmt.Errorf("skill %d is not on the path: %w", skillID, profile.ErrNotFound)
		}
		st := &u.Path.Steps[i]
		st.Done, st.DoneAt = done, nil
		if done {
			now := s.cfg.Now()
			st.DoneAt = &now
		}
		return "", nil
	})
}

// RestoreGap undoes RemoveGap for a goal requirement: the skill (and the prerequisites it pulls
// in) come back with their original origin, without becoming a manual addition.
func (s *Service) RestoreGap(ctx context.Context, id string, skillID int) (profile.User, error) {
	return s.update(ctx, id, func(u *profile.User) (string, error) {
		if !slices.Contains(u.RemovedGaps, skillID) {
			return "", fmt.Errorf("%s was not removed: %w", s.planner.Graph().Name(skillID), profile.ErrNotFound)
		}
		u.RemovedGaps = slices.DeleteFunc(u.RemovedGaps, func(x int) bool { return x == skillID })
		return "you restored " + s.planner.Graph().Name(skillID), nil
	})
}

// Excluded lists the removed gaps that actually shorten the user's path.
func (s *Service) Excluded(u profile.User) []int { return s.planner.Excluded(u) }
