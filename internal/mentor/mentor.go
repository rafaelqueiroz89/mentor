// Package mentor is the LLM side of Mentor: it tailors a learning path to the person and
// answers "what next?" questions. Everything here is optional by design. Callers always hold a
// deterministic path, and every error from this package maps to a Reason they can show the user.
package mentor

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// Sentinel errors. Errors from an Advisor wrap one of these or a context error.
var (
	ErrDisabled      = errors.New("mentor is disabled")
	ErrInvalidOutput = errors.New("mentor returned invalid output")
	ErrUnavailable   = errors.New("mentor is unavailable")
)

// KnownSkill is a skill the user has, by name, as the model sees it.
type KnownSkill struct {
	Name  string  `json:"name"`
	Level string  `json:"level"`
	Years float64 `json:"years"`
}

// PathStep is one step of the deterministic path, as the model sees it.
type PathStep struct {
	SkillID       int    `json:"skill_id"`
	Name          string `json:"name"`
	Hours         int    `json:"hours"`
	Done          bool   `json:"done"`
	Reason        string `json:"reason"`
	Prerequisites []int  `json:"prerequisites,omitempty"` // skill ids on this path that must come first
}

// Request is the context for one Mentor call.
type Request struct {
	UserName string       `json:"user_name"`
	Skills   []KnownSkill `json:"known_skills"`
	Goal     string       `json:"goal"`
	Steps    []PathStep   `json:"path"`
}

// TailoredStep is the model's view of one step: its position is its index in Tailoring.Steps.
type TailoredStep struct {
	SkillID int    `json:"skill_id"`
	Hours   int    `json:"hours"`
	Note    string `json:"note"`
}

// Tailoring is a reordered and annotated version of the deterministic path.
type Tailoring struct {
	Summary string         `json:"summary"`
	Steps   []TailoredStep `json:"steps"`
}

// Advisor is anything that can tailor a path and answer questions about it.
type Advisor interface {
	Tailor(ctx context.Context, req Request) (Tailoring, error)
	Ask(ctx context.Context, req Request, question string) (string, error)
}

// Limits on what the model may return. Anything outside them is rejected, not clamped: a model
// that invents a 900-hour step is not one whose other numbers we should trust.
const (
	MaxStepHours  = 200
	MaxNoteLen    = 600
	MaxSummaryLen = 1200
	MaxAnswerLen  = 4000
)

// Validate checks a tailoring against the path it was asked to tailor: exactly the same skills,
// each once, prerequisites still first, with sane hours and note lengths. The model may reorder
// and annotate; it may not add, drop or invent skills, or break the graph's order.
func Validate(t Tailoring, path []PathStep) error {
	if len(t.Steps) != len(path) {
		return fmt.Errorf("%w: got %d steps, want %d", ErrInvalidOutput, len(t.Steps), len(path))
	}
	if len(t.Summary) > MaxSummaryLen {
		return fmt.Errorf("%w: summary is %d chars, max %d", ErrInvalidOutput, len(t.Summary), MaxSummaryLen)
	}
	byID := make(map[int]PathStep, len(path))
	for _, s := range path {
		byID[s.SkillID] = s
	}
	pos := make(map[int]int, len(t.Steps))
	for i, ts := range t.Steps {
		_, onPath := byID[ts.SkillID]
		_, dup := pos[ts.SkillID]
		switch {
		case !onPath:
			return fmt.Errorf("%w: skill %d is not on the path", ErrInvalidOutput, ts.SkillID)
		case dup:
			return fmt.Errorf("%w: skill %d listed twice", ErrInvalidOutput, ts.SkillID)
		case ts.Hours < 1 || ts.Hours > MaxStepHours:
			return fmt.Errorf("%w: skill %d has %d hours, want 1-%d", ErrInvalidOutput, ts.SkillID, ts.Hours, MaxStepHours)
		case len(ts.Note) > MaxNoteLen:
			return fmt.Errorf("%w: note for skill %d is too long", ErrInvalidOutput, ts.SkillID)
		}
		pos[ts.SkillID] = i
	}
	for _, s := range path {
		for _, pre := range s.Prerequisites {
			if p, ok := pos[pre]; ok && p > pos[s.SkillID] {
				return fmt.Errorf("%w: %s placed before its prerequisite %s",
					ErrInvalidOutput, s.Name, byID[pre].Name)
			}
		}
	}
	return nil
}

// Apply returns the steps in the tailored order with the tailored hours and notes. Done state
// and the deterministic reason are carried over. Call Validate first.
func Apply(t Tailoring, steps []profile.Step) []profile.Step {
	out := make([]profile.Step, 0, len(t.Steps))
	for _, ts := range t.Steps {
		i := slices.IndexFunc(steps, func(s profile.Step) bool { return s.SkillID == ts.SkillID })
		if i < 0 {
			continue
		}
		s := steps[i]
		s.Hours = ts.Hours
		s.MentorNote = strings.TrimSpace(ts.Note)
		out = append(out, s)
	}
	return out
}

// Reason classifies why a Mentor call did not produce a usable result.
type Reason string

// Reasons, in the order Classify checks them.
const (
	ReasonDisabled Reason = "disabled" // no API key configured
	ReasonTimeout  Reason = "timeout"  // the call ran past its deadline
	ReasonCanceled Reason = "canceled" // the caller went away (e.g. the browser closed)
	ReasonInvalid  Reason = "invalid"  // the model answered but the answer failed validation
	ReasonAPI      Reason = "api"      // the API or the network failed
)

// Classify maps an Advisor error to a Reason.
func Classify(err error) Reason {
	switch {
	case errors.Is(err, ErrDisabled):
		return ReasonDisabled
	case errors.Is(err, context.DeadlineExceeded):
		return ReasonTimeout
	case errors.Is(err, context.Canceled):
		return ReasonCanceled
	case errors.Is(err, ErrInvalidOutput):
		return ReasonInvalid
	default:
		return ReasonAPI
	}
}

var httpStatus = regexp.MustCompile(`HTTP \d{3}`)

// Detail extracts a short, user-safe detail from an Advisor error: the validation failure for
// invalid output, or the HTTP status for an API failure. It returns "" when there is none.
func Detail(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch Classify(err) {
	case ReasonInvalid:
		if _, after, ok := strings.Cut(msg, ErrInvalidOutput.Error()+": "); ok {
			return after
		}
	case ReasonAPI:
		if m := httpStatus.FindString(msg); m != "" {
			return m
		}
		if strings.Contains(msg, "network error") {
			return "network error"
		}
	}
	return ""
}
