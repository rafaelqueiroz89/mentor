package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// MaxQuestionLen bounds questions sent to Mentor.
const MaxQuestionLen = 500

// request builds the advisor's view of the user: skills by name and the path with, for each step,
// the other steps that are its prerequisites in the graph.
func (s *Service) request(u profile.User) mentor.Request {
	g := s.planner.Graph()
	req := mentor.Request{UserName: u.Name, Goal: s.planner.GoalTitle(u.Goal)}
	for _, sk := range u.Skills {
		req.Skills = append(req.Skills, mentor.KnownSkill{Name: g.Name(sk.SkillID), Level: sk.Level.String(), Years: sk.Years})
	}
	if u.Path == nil {
		return req
	}
	onPath := map[int]bool{}
	for _, st := range u.Path.Steps {
		onPath[st.SkillID] = true
	}
	for _, st := range u.Path.Steps {
		ps := mentor.PathStep{SkillID: st.SkillID, Name: st.Name, Hours: st.Hours, Done: st.Done, Reason: st.Reason}
		for _, anc := range g.Ancestors(st.SkillID) {
			if onPath[anc] {
				ps.Prerequisites = append(ps.Prerequisites, anc)
			}
		}
		req.Steps = append(req.Steps, ps)
	}
	return req
}

// fallbackStatus turns an advisor error into the status the UI shows next to the graph path.
func (s *Service) fallbackStatus(err error) *profile.MentorStatus {
	reason := mentor.Classify(err)
	detail := mentor.Detail(err)
	var why string
	switch reason {
	case mentor.ReasonDisabled:
		why = "Mentor is off because no ANTHROPIC_API_KEY is set"
	case mentor.ReasonTimeout:
		why = fmt.Sprintf("Mentor did not answer within %s", s.cfg.MentorTimeout)
	case mentor.ReasonCanceled:
		why = "The request was canceled before Mentor answered"
	case mentor.ReasonInvalid:
		why = "Mentor's answer failed validation and was discarded"
		if detail != "" {
			why += " (" + detail + ")"
		}
	default:
		why = "Mentor's call to " + s.cfg.ModelName + " failed"
		if detail != "" {
			why += " (" + detail + ")"
		}
	}
	return &profile.MentorStatus{Reason: string(reason), Notice: why, At: s.cfg.Now()}
}

// Tailor asks Mentor to personalise the current path. On any advisor failure the user keeps the
// graph-based path and the path records why. The LLM call runs without holding the service lock;
// if the path changes meanwhile, the answer is discarded rather than applied to the wrong steps.
func (s *Service) Tailor(ctx context.Context, id string) (profile.User, error) {
	u, err := s.store.Get(ctx, id)
	if err != nil {
		return profile.User{}, err
	}
	if u.Path == nil || len(u.Path.Steps) == 0 {
		return profile.User{}, fmt.Errorf("nothing to tailor: set a goal with at least one gap: %w", profile.ErrInvalid)
	}
	// Tailor the deterministic order (Recompute keeps done steps), so a second tailoring starts
	// from the same base rather than from the previous answer.
	base := u
	base.Path = s.planner.Recompute(u, "", s.cfg.Now())
	version := u.Path.Version
	req := s.request(base)

	callCtx, cancel := context.WithTimeout(ctx, s.cfg.MentorTimeout)
	defer cancel()
	start := s.cfg.Now()
	s.log.Debug("mentor tailor start", "user", id, "steps", len(req.Steps))
	t, callErr := s.advisor.Tailor(callCtx, req)
	if callErr == nil {
		callErr = mentor.Validate(t, req.Steps) // never trust an Advisor implementation blindly
	}
	s.log.Info("mentor tailor", "user", id, "ok", callErr == nil,
		"reason", reasonOf(callErr), "elapsed", s.cfg.Now().Sub(start).Round(time.Millisecond))

	return s.update(ctx, id, func(cur *profile.User) (string, error) {
		if cur.Path == nil {
			return "", nil // the goal was cleared meanwhile; nothing to tailor
		}
		if cur.Path.Version != version {
			if cur.Path.Mentor != nil && cur.Path.Mentor.OK {
				return "", nil // a newer tailoring already landed; keep its status
			}
			cur.Path.Mentor = &profile.MentorStatus{Reason: "stale", At: s.cfg.Now(),
				Notice: "The path changed while Mentor was thinking, so its answer was discarded. Ask again."}
			return "", nil
		}
		prevChange := cur.Path.LastChange
		for i := range base.Path.Steps { // keep steps marked done while Mentor was thinking
			if st, ok := stepByID(cur.Path, base.Path.Steps[i].SkillID); ok {
				base.Path.Steps[i].Done, base.Path.Steps[i].DoneAt = st.Done, st.DoneAt
			}
		}
		cur.Path = base.Path
		cur.Path.Version = version + 1
		cur.Path.LastChange = prevChange
		if callErr != nil {
			cur.Path.Mentor = s.fallbackStatus(callErr)
			return "", nil
		}
		cur.Path.Steps = mentor.Apply(t, cur.Path.Steps)
		cur.Path.Source = profile.SourceMentor
		cur.Path.Summary = t.Summary
		cur.Path.Mentor = &profile.MentorStatus{OK: true, At: s.cfg.Now(),
			Notice: "Tailored by Mentor (" + s.cfg.ModelName + ") and checked against the skill graph."}
		return "", nil
	})
}

func reasonOf(err error) string {
	if err == nil {
		return ""
	}
	return string(mentor.Classify(err))
}

// Ask answers a question about the user's path. When Mentor fails, the answer comes from the
// path itself (next step, progress) with a notice saying why.
func (s *Service) Ask(ctx context.Context, id, question string) (profile.Answer, error) {
	question = strings.TrimSpace(question)
	if question == "" || len(question) > MaxQuestionLen {
		return profile.Answer{}, fmt.Errorf("question must be 1-%d characters: %w", MaxQuestionLen, profile.ErrInvalid)
	}
	u, err := s.store.Get(ctx, id)
	if err != nil {
		return profile.Answer{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, s.cfg.MentorTimeout)
	defer cancel()
	text, askErr := s.advisor.Ask(callCtx, s.request(u), question)
	s.log.Info("mentor ask", "user", id, "ok", askErr == nil, "reason", reasonOf(askErr))

	// The answer is checked against the user as it is now, under the lock: if anything changed
	// during the call, the model answered about a profile or path that no longer exists.
	var ans profile.Answer
	_, err = s.update(ctx, id, func(cur *profile.User) (string, error) {
		ans = profile.Answer{Question: question, Text: text, Source: profile.SourceMentor, At: s.cfg.Now()}
		switch {
		case askErr != nil:
			ans.Notice = s.fallbackStatus(askErr).Notice + ". This answer comes from your path data."
		case cur.Revision != u.Revision:
			ans.Notice = "Your profile or path changed while Mentor was thinking, so its answer was discarded. This answer comes from your current path."
		}
		if ans.Notice != "" {
			ans.Text, ans.Source = s.fallbackAnswer(*cur), profile.SourceGraph
		}
		cur.LastAnswer = &ans
		return "", nil
	})
	return ans, err
}

// fallbackAnswer is the deterministic answer to "what next?".
func (s *Service) fallbackAnswer(u profile.User) string {
	if u.Goal.IsZero() {
		return "Set a goal first: a role, a stack or a project. Then I can build your path."
	}
	next, ok := u.Path.Next()
	done, total, left := u.Path.Progress()
	if !ok {
		if excluded := s.planner.Excluded(u); total == 0 && len(excluded) > 0 {
			return "Your path is empty because you removed " + s.names(excluded) + " from the gap list. Restore a skill or add a new one to keep going."
		}
		if total == 0 {
			return "You already have every skill " + s.planner.GoalTitle(u.Goal) + " needs. Add a skill to the gap list to keep going."
		}
		return fmt.Sprintf("You finished all %d steps for %s. Pick a new goal or add a skill to the gap list.", total, s.planner.GoalTitle(u.Goal))
	}
	msg := fmt.Sprintf("Next: %s (about %dh). %s You have done %d of %d steps; about %dh left.",
		next.Name, next.Hours, next.Reason, done, total, left)
	if after := upcoming(u.Path, next.SkillID); after != "" {
		msg += " After that: " + after + "."
	}
	return msg
}

// names joins skill names for a sentence.
func (s *Service) names(ids []int) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = s.planner.Graph().Name(id)
	}
	return strings.Join(out, ", ")
}

func upcoming(p *profile.Path, after int) string {
	var names []string
	seen := false
	for _, st := range p.Steps {
		if st.SkillID == after {
			seen = true
			continue
		}
		if seen && !st.Done {
			names = append(names, st.Name)
		}
		if len(names) == 2 {
			break
		}
	}
	return strings.Join(names, ", then ")
}

// Progress summarises a path for the API and UI.
type Progress struct {
	Done      int           `json:"done"`
	Total     int           `json:"total"`
	HoursLeft int           `json:"hours_left"`
	Next      *profile.Step `json:"next,omitempty"`
	Complete  bool          `json:"complete"`
}

// ProgressOf computes progress for a user's path.
func ProgressOf(u profile.User) Progress {
	done, total, left := u.Path.Progress()
	p := Progress{Done: done, Total: total, HoursLeft: left, Complete: total > 0 && done == total}
	if next, ok := u.Path.Next(); ok {
		p.Next = &next
	}
	return p
}

// GapsOf lists gaps for an already-loaded user.
func (s *Service) GapsOf(u profile.User) []plan.Gap { return s.planner.Gaps(u) }

func stepByID(p *profile.Path, skillID int) (profile.Step, bool) {
	for _, st := range p.Steps {
		if st.SkillID == skillID {
			return st, true
		}
	}
	return profile.Step{}, false
}
