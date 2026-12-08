// Package mentor is the LLM side of Mentor: it tailors a learning path to the person and
// answers "what next?" questions. Everything here is optional by design. Callers always hold a
// deterministic path, and every error from this package maps to a Reason they can show the user.
package mentor

import (
	"context"
	"errors"
	"fmt"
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

// Error is an Advisor failure that carries a short detail safe to show users, such as
// "HTTP 529" or "skill 7 listed twice". It matches its Kind (ErrInvalidOutput or
// ErrUnavailable) and its Cause with errors.Is.
type Error struct {
	Op     string // what was being done, for logs, e.g. "claude tailor"; may be empty
	Kind   error  // the sentinel: ErrInvalidOutput or ErrUnavailable
	Detail string // user-safe detail
	Cause  error  // underlying error, for logs only; may be nil
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.Op != "" {
		b.WriteString(e.Op + ": ")
	}
	b.WriteString(e.Kind.Error())
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	if e.Cause != nil {
		b.WriteString(": " + e.Cause.Error())
	}
	return b.String()
}

// Unwrap exposes both the sentinel and the cause to errors.Is and errors.As.
func (e *Error) Unwrap() []error {
	if e.Cause == nil {
		return []error{e.Kind}
	}
	return []error{e.Kind, e.Cause}
}

// invalidf reports model output that failed validation.
func invalidf(format string, args ...any) error {
	return &Error{Kind: ErrInvalidOutput, Detail: fmt.Sprintf(format, args...)}
}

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
	SkillID    int    `json:"skill_id"`
	Hours      int    `json:"hours"`
	Note       string `json:"note"`
	VideoQuery string `json:"video_query"` // a YouTube search fitted to this learner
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
	MaxVideoQuery = 80
	MaxSummaryLen = 1200
	MaxAnswerLen  = 4000
)

// Validate checks a tailoring against the path it was asked to tailor: exactly the same skills,
// each once, prerequisites still first, with sane hours and note lengths. The model may reorder
// and annotate; it may not add, drop or invent skills, or break the graph's order.
func Validate(t Tailoring, path []PathStep) error {
	if len(t.Steps) != len(path) {
		return invalidf("got %d steps, want %d", len(t.Steps), len(path))
	}
	if len(t.Summary) > MaxSummaryLen {
		return invalidf("summary is %d chars, max %d", len(t.Summary), MaxSummaryLen)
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
			return invalidf("skill %d is not on the path", ts.SkillID)
		case dup:
			return invalidf("skill %d listed twice", ts.SkillID)
		case ts.Hours < 1 || ts.Hours > MaxStepHours:
			return invalidf("skill %d has %d hours, want 1-%d", ts.SkillID, ts.Hours, MaxStepHours)
		case len(ts.Note) > MaxNoteLen:
			return invalidf("note for skill %d is too long", ts.SkillID)
		case len(ts.VideoQuery) > MaxVideoQuery || strings.ContainsAny(ts.VideoQuery, "\n<>"):
			return invalidf("video query for skill %d is too long or not plain text", ts.SkillID)
		}
		pos[ts.SkillID] = i
	}
	for _, s := range path {
		for _, pre := range s.Prerequisites {
			if p, ok := pos[pre]; ok && p > pos[s.SkillID] {
				return invalidf("%s placed before its prerequisite %s", s.Name, byID[pre].Name)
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
		s.VideoQuery = strings.TrimSpace(ts.VideoQuery)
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

// Detail returns the user-safe detail of an Advisor error (see Error), or "" when it has none.
func Detail(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Detail
	}
	return ""
}
