package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rafaelqueiroz89/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/app"
	mentorpkg "github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
	"github.com/rafaelqueiroz89/mentor/internal/store"
)

const (
	javaScript = 7
	typeScript = 26
	nodeJS     = 33
	nextJS     = 113
	reactJS    = 9
	golang     = 52
	cSharp     = 91
	graphQL    = 70
)

// fakeAdvisor lets each test decide what Mentor does.
type fakeAdvisor struct {
	tailor func(ctx context.Context, req mentorpkg.Request) (mentorpkg.Tailoring, error)
	ask    func(ctx context.Context, req mentorpkg.Request, q string) (string, error)
}

func (f fakeAdvisor) Tailor(ctx context.Context, req mentorpkg.Request) (mentorpkg.Tailoring, error) {
	return f.tailor(ctx, req)
}

func (f fakeAdvisor) Ask(ctx context.Context, req mentorpkg.Request, q string) (string, error) {
	return f.ask(ctx, req, q)
}

// reverseLeaves keeps prerequisites first but annotates every step: a valid tailoring.
func reverseLeaves(_ context.Context, req mentorpkg.Request) (mentorpkg.Tailoring, error) {
	t := mentorpkg.Tailoring{Summary: "Lean on your C# background."}
	for _, s := range req.Steps {
		t.Steps = append(t.Steps, mentorpkg.TailoredStep{SkillID: s.SkillID, Hours: max(1, s.Hours/2), Note: "skim " + s.Name})
	}
	return t, nil
}

func newService(t *testing.T, adv mentorpkg.Advisor) *app.Service {
	t.Helper()
	g, err := skills.Load(bytes.NewReader(mentor.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.New(g)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "mentor.json"))
	if err != nil {
		t.Fatal(err)
	}
	var (
		clockMu sync.Mutex
		clock   = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return app.New(st, p, adv, log, app.Config{
		MentorTimeout: 50 * time.Millisecond,
		ModelName:     "test-model",
		Now: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			clock = clock.Add(time.Second)
			return clock
		},
	})
}

func stepIDs(p *profile.Path) []int {
	var out []int
	for _, s := range p.Steps {
		out = append(out, s.SkillID)
	}
	return out
}

func TestProfileGoalGapsPathAndProgress(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})

	u, err := s.CreateUser(ctx, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSkills(ctx, u.ID, []profile.UserSkill{{SkillID: cSharp, Level: profile.Expert, Years: 10}}); err != nil {
		t.Fatal(err)
	}
	u, err = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
	if err != nil {
		t.Fatal(err)
	}
	if got := stepIDs(u.Path); !slices.Equal(got, []int{javaScript, nodeJS, nextJS}) {
		t.Fatalf("path = %v", got)
	}

	// Progress: finish JavaScript, Node.js is next.
	u, err = s.SetStepDone(ctx, u.ID, javaScript, true)
	if err != nil {
		t.Fatal(err)
	}
	if p := app.ProgressOf(u); p.Done != 1 || p.Next == nil || p.Next.SkillID != nodeJS {
		t.Fatalf("progress = %+v", p)
	}

	// Gap edits: add GraphQL, drop Next.js. Its prerequisites go too: nothing else needs them.
	if _, err := s.AddGap(ctx, u.ID, graphQL); err != nil {
		t.Fatal(err)
	}
	u, err = s.RemoveGap(ctx, u.ID, nextJS)
	if err != nil {
		t.Fatal(err)
	}
	if got := stepIDs(u.Path); !slices.Equal(got, []int{graphQL}) {
		t.Fatalf("path after gap edits = %v", got)
	}
	if c := u.Path.LastChange; !slices.Equal(c.Removed, []string{"JavaScript", "Node.js", "Next.js"}) || c.Cause != "you removed Next.js" {
		t.Errorf("LastChange = %+v", c)
	}

	// Goal change: removed gaps reset, the hand-added GraphQL stays.
	u, err = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{reactJS}})
	if err != nil {
		t.Fatal(err)
	}
	if got := stepIDs(u.Path); !slices.Equal(got, []int{javaScript, reactJS, graphQL}) {
		t.Fatalf("path after goal change = %v (removed gaps should reset, added gaps stay)", got)
	}
}

func TestDoneStepsSurviveGoalChange(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
	u, _ = s.SetStepDone(ctx, u.ID, javaScript, true)
	u, err := s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{reactJS}})
	if err != nil {
		t.Fatal(err)
	}
	if !u.Path.Steps[0].Done || u.Path.Steps[0].SkillID != javaScript {
		t.Fatalf("JavaScript should stay done: %+v", u.Path.Steps)
	}
	if c := u.Path.LastChange; !slices.Equal(c.KeptDone, []string{"JavaScript"}) {
		t.Errorf("KeptDone = %v", c.KeptDone)
	}
}

func TestTailorSuccess(t *testing.T) {
	ctx := context.Background()
	s := newService(t, fakeAdvisor{tailor: reverseLeaves})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})

	u, err := s.Tailor(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := u.Path
	if p.Source != profile.SourceMentor || p.Mentor == nil || !p.Mentor.OK || p.Summary == "" {
		t.Fatalf("path = %+v, mentor = %+v", p, p.Mentor)
	}
	if p.Steps[0].MentorNote != "skim JavaScript" || p.Steps[0].Hours != 20 {
		t.Errorf("first step = %+v", p.Steps[0])
	}

	// A later profile change resets the tailoring and says so.
	u, err = s.UpsertSkill(ctx, u.ID, profile.UserSkill{SkillID: typeScript, Level: profile.Advanced, Years: 3})
	if err != nil {
		t.Fatal(err)
	}
	if u.Path.Source != profile.SourceGraph || u.Path.Mentor == nil || u.Path.Mentor.Reason != "stale" {
		t.Errorf("after profile change: source %s, mentor %+v", u.Path.Source, u.Path.Mentor)
	}
}

func TestTailorFallsBackToGraphPath(t *testing.T) {
	missingStep := func(_ context.Context, req mentorpkg.Request) (mentorpkg.Tailoring, error) {
		t, _ := reverseLeaves(context.Background(), req)
		t.Steps = t.Steps[1:] // the advisor "forgot" a step; app must re-validate
		return t, nil
	}
	tests := []struct {
		name       string
		advisor    mentorpkg.Advisor
		wantReason mentorpkg.Reason
		wantNotice string
	}{
		{"no key", mentorpkg.Offline{}, mentorpkg.ReasonDisabled, "no ANTHROPIC_API_KEY"},
		{"timeout", mentorpkg.Faulty{Fault: mentorpkg.FaultTimeout}, mentorpkg.ReasonTimeout, "did not answer within 50ms"},
		{"API outage", mentorpkg.Faulty{Fault: mentorpkg.FaultError}, mentorpkg.ReasonAPI, "failed (HTTP 529)"},
		{"invalid output", mentorpkg.Faulty{Fault: mentorpkg.FaultInvalid}, mentorpkg.ReasonInvalid, "failed validation"},
		{"advisor skips validation", fakeAdvisor{tailor: missingStep}, mentorpkg.ReasonInvalid, "got 2 steps, want 3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			s := newService(t, tt.advisor)
			u, _ := s.CreateUser(ctx, "Ada")
			u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
			u, _ = s.SetStepDone(ctx, u.ID, javaScript, true)

			u, err := s.Tailor(ctx, u.ID)
			if err != nil {
				t.Fatalf("Tailor must not fail when Mentor fails, got %v", err)
			}
			p := u.Path
			if p.Source != profile.SourceGraph || !slices.Equal(stepIDs(p), []int{javaScript, nodeJS, nextJS}) {
				t.Errorf("fallback path = %s %v", p.Source, stepIDs(p))
			}
			if !p.Steps[0].Done {
				t.Error("fallback lost the done state")
			}
			if p.Mentor == nil || p.Mentor.OK || p.Mentor.Reason != string(tt.wantReason) ||
				!strings.Contains(p.Mentor.Notice, tt.wantNotice) {
				t.Errorf("mentor status = %+v, want reason %s and notice containing %q", p.Mentor, tt.wantReason, tt.wantNotice)
			}
			// The status is persisted, so the UI shows it after a reload.
			again, _ := s.User(ctx, u.ID)
			if again.Path.Mentor == nil || again.Path.Mentor.Reason != string(tt.wantReason) {
				t.Errorf("stored mentor status = %+v", again.Path.Mentor)
			}
		})
	}
}

func TestAsk(t *testing.T) {
	ctx := context.Background()

	ok := newService(t, fakeAdvisor{ask: func(_ context.Context, req mentorpkg.Request, q string) (string, error) {
		return fmt.Sprintf("%s: %d steps", q, len(req.Steps)), nil
	}})
	u, _ := ok.CreateUser(ctx, "Ada")
	u, _ = ok.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
	ans, err := ok.Ask(ctx, u.ID, "what next?")
	if err != nil || ans.Source != profile.SourceMentor || ans.Text != "what next?: 3 steps" {
		t.Fatalf("Ask() = %+v, %v", ans, err)
	}

	down := newService(t, mentorpkg.Faulty{Fault: mentorpkg.FaultError})
	u, _ = down.CreateUser(ctx, "Ada")
	u, _ = down.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
	ans, err = down.Ask(ctx, u.ID, "what next?")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Source != profile.SourceGraph || !strings.HasPrefix(ans.Text, "Next: JavaScript") || !strings.Contains(ans.Notice, "HTTP 529") {
		t.Errorf("fallback answer = %+v", ans)
	}
	stored, _ := down.User(ctx, u.ID)
	if stored.LastAnswer == nil || stored.LastAnswer.Text != ans.Text {
		t.Errorf("last answer not stored: %+v", stored.LastAnswer)
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")

	tests := []struct {
		name string
		err  error
		want error
	}{
		{"unknown user", second(s.SetGoal(ctx, "nope", profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{golang}})), profile.ErrNotFound},
		{"bad goal", second(s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalRole, Target: "astronaut"})), profile.ErrInvalid},
		{"unknown skill", second(s.UpsertSkill(ctx, u.ID, profile.UserSkill{SkillID: 999999, Level: profile.Expert})), profile.ErrInvalid},
		{"gap before goal", second(s.AddGap(ctx, u.ID, golang)), profile.ErrInvalid},
		{"tailor without path", second(s.Tailor(ctx, u.ID)), profile.ErrInvalid},
		{"done without path", second(s.SetStepDone(ctx, u.ID, golang, true)), profile.ErrNotFound},
		{"empty question", second(s.Ask(ctx, u.ID, "  ")), profile.ErrInvalid},
		{"empty name", second(s.CreateUser(ctx, " ")), profile.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !errors.Is(tt.err, tt.want) {
				t.Errorf("error = %v, want %v", tt.err, tt.want)
			}
		})
	}
}

func second[T any](_ T, err error) error { return err }

func TestAskDiscardsAnswerWhenPathChangesMeanwhile(t *testing.T) {
	ctx := context.Background()
	var s *app.Service
	var userID string
	s = newService(t, fakeAdvisor{ask: func(context.Context, mentorpkg.Request, string) (string, error) {
		// While Mentor "thinks", the user finishes the step the answer is about.
		if _, err := s.SetStepDone(ctx, userID, javaScript, true); err != nil {
			t.Error(err)
		}
		return "Start with JavaScript.", nil
	}})
	u, _ := s.CreateUser(ctx, "Ada")
	userID = u.ID
	if _, err := s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}}); err != nil {
		t.Fatal(err)
	}

	ans, err := s.Ask(ctx, u.ID, "what next?")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Source != profile.SourceGraph || !strings.HasPrefix(ans.Text, "Next: Node.js") || !strings.Contains(ans.Notice, "changed while Mentor was thinking") {
		t.Errorf("stale answer kept: %+v", ans)
	}
}

func TestStaleTailorKeepsNewerSuccess(t *testing.T) {
	ctx := context.Background()
	var s *app.Service
	var userID string
	calls := 0
	s = newService(t, fakeAdvisor{tailor: func(c context.Context, req mentorpkg.Request) (mentorpkg.Tailoring, error) {
		calls++
		if calls == 1 { // a second tailoring finishes while the first is still running
			if _, err := s.Tailor(ctx, userID); err != nil {
				t.Error(err)
			}
		}
		return reverseLeaves(c, req)
	}})
	u, _ := s.CreateUser(ctx, "Ada")
	userID = u.ID
	s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})

	u, err := s.Tailor(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path.Source != profile.SourceMentor || u.Path.Mentor == nil || !u.Path.Mentor.OK {
		t.Errorf("newer successful tailoring was overwritten: %s %+v", u.Path.Source, u.Path.Mentor)
	}
}

func TestGapEdits(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")
	s.UpsertSkill(ctx, u.ID, profile.UserSkill{SkillID: cSharp, Level: profile.Advanced, Years: 5})
	s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{golang}})

	if _, err := s.AddGap(ctx, u.ID, cSharp); !errors.Is(err, profile.ErrInvalid) {
		t.Errorf("adding a known skill: err = %v, want ErrInvalid", err)
	}

	// A hand-added skill that the new goal also asks for must still be removable.
	s.AddGap(ctx, u.ID, graphQL)
	s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{graphQL}})
	u, err := s.RemoveGap(ctx, u.ID, graphQL)
	if err != nil {
		t.Fatal(err)
	}
	if got := stepIDs(u.Path); len(got) != 0 {
		t.Errorf("GraphQL still on the path after removal: %v", got)
	}

	// Adding it back undoes the removal.
	u, _ = s.AddGap(ctx, u.ID, graphQL)
	if got := stepIDs(u.Path); !slices.Equal(got, []int{graphQL}) {
		t.Errorf("path after re-adding = %v", got)
	}
}

func TestAskFallsBackForEveryFailure(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		adv    mentorpkg.Advisor
		notice string
	}{
		{"no key", mentorpkg.Offline{}, "no ANTHROPIC_API_KEY"},
		{"timeout", mentorpkg.Faulty{Fault: mentorpkg.FaultTimeout}, "did not answer within 50ms"},
		{"invalid output", mentorpkg.Faulty{Fault: mentorpkg.FaultInvalid}, "failed validation"},
		{"API error", mentorpkg.Faulty{Fault: mentorpkg.FaultError}, "HTTP 529"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newService(t, tt.adv)
			u, _ := s.CreateUser(ctx, "Ada")
			u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
			ans, err := s.Ask(ctx, u.ID, "what next?")
			if err != nil {
				t.Fatalf("Ask() error = %v; a Mentor failure must not be an error", err)
			}
			if ans.Source != profile.SourceGraph || !strings.HasPrefix(ans.Text, "Next: JavaScript") || !strings.Contains(ans.Notice, tt.notice) {
				t.Errorf("Ask() = %+v, want the graph answer with a notice mentioning %q", ans, tt.notice)
			}
		})
	}
}

func TestLastAnswerGoesStaleAfterChanges(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
	if _, err := s.Ask(ctx, u.ID, "what next?"); err != nil {
		t.Fatal(err)
	}
	if u, _ = s.User(ctx, u.ID); u.LastAnswer.Stale {
		t.Fatal("a fresh answer is marked stale")
	}
	if u, _ = s.SetStepDone(ctx, u.ID, javaScript, true); !u.LastAnswer.Stale {
		t.Error("answer not marked stale after a step was marked done")
	}
	if _, err := s.Ask(ctx, u.ID, "and now?"); err != nil {
		t.Fatal(err)
	}
	if u, _ = s.User(ctx, u.ID); u.LastAnswer.Stale || !strings.HasPrefix(u.LastAnswer.Text, "Next: Node.js") {
		t.Errorf("asking again should replace the stale answer: %+v", u.LastAnswer)
	}
}

func TestEmptyPathExplainsRemovedGaps(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{golang}})
	u, _ = s.RemoveGap(ctx, u.ID, golang)
	ans, err := s.Ask(ctx, u.ID, "what next?")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ans.Text, "you removed Golang") || strings.Contains(ans.Text, "already have every skill") {
		t.Errorf("answer for a path emptied by hand = %q", ans.Text)
	}
}

// TestConcurrentUse runs edits, tailoring and questions at once. Every edit must be applied
// exactly once (no lost updates), and with -race the run must be clean.
func TestConcurrentUse(t *testing.T) {
	ctx := context.Background()
	s := newService(t, fakeAdvisor{tailor: reverseLeaves, ask: func(context.Context, mentorpkg.Request, string) (string, error) {
		return "keep going", nil
	}})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})
	start := u.Revision

	const rounds = 20
	var wg sync.WaitGroup
	for i := range rounds {
		wg.Add(3)
		go func() {
			defer wg.Done()
			if _, err := s.SetStepDone(ctx, u.ID, javaScript, i%2 == 0); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.Tailor(ctx, u.ID); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.Ask(ctx, u.ID, "next?"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	got, err := s.User(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Each call above saves exactly one revision.
	if want := start + 3*rounds; got.Revision != want {
		t.Errorf("revision = %d, want %d: some updates were lost", got.Revision, want)
	}
	if got.Path == nil || len(got.Path.Steps) != 3 {
		t.Errorf("path damaged by concurrent use: %+v", got.Path)
	}
}

// TestGapProvenance checks that remove and restore are exact inverses and never turn a goal
// requirement into a manual addition that outlives the goal.
func TestGapProvenance(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{nextJS}})

	u, err := s.RemoveGap(ctx, u.ID, nodeJS)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(u.RemovedGaps, []int{nodeJS}) || len(u.AddedGaps) != 0 {
		t.Fatalf("after remove: removed %v added %v", u.RemovedGaps, u.AddedGaps)
	}
	if got := s.Excluded(u); !slices.Equal(got, []int{nodeJS}) {
		t.Errorf("Excluded = %v, want [Node.js]", got)
	}
	u, err = s.RestoreGap(ctx, u.ID, nodeJS)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.RemovedGaps) != 0 || len(u.AddedGaps) != 0 || !slices.Equal(stepIDs(u.Path), []int{javaScript, nodeJS, nextJS}) {
		t.Fatalf("after restore: removed %v added %v path %v", u.RemovedGaps, u.AddedGaps, stepIDs(u.Path))
	}

	// The restored skill belonged to the old goal only, so a new goal must not carry it.
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{golang}})
	if got := stepIDs(u.Path); !slices.Equal(got, []int{golang}) {
		t.Errorf("path for Go after restoring Node.js under Next.js = %v, want [Golang]", got)
	}

	// Removing a hand-added skill just un-adds it: nothing to restore afterwards.
	u, _ = s.AddGap(ctx, u.ID, graphQL)
	u, _ = s.RemoveGap(ctx, u.ID, graphQL)
	if len(u.AddedGaps) != 0 || len(u.RemovedGaps) != 0 {
		t.Errorf("after removing a manual gap: added %v removed %v", u.AddedGaps, u.RemovedGaps)
	}

	if _, err := s.RemoveGap(ctx, u.ID, reactJS); !errors.Is(err, profile.ErrNotFound) {
		t.Errorf("removing a skill that is not a gap: err = %v, want ErrNotFound", err)
	}
	if _, err := s.RestoreGap(ctx, u.ID, golang); !errors.Is(err, profile.ErrNotFound) {
		t.Errorf("restoring a skill that was not removed: err = %v, want ErrNotFound", err)
	}
}

func TestExcludedIgnoresRemovalsSinceLearned(t *testing.T) {
	ctx := context.Background()
	s := newService(t, mentorpkg.Offline{})
	u, _ := s.CreateUser(ctx, "Ada")
	u, _ = s.SetGoal(ctx, u.ID, profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{golang}})
	u, _ = s.RemoveGap(ctx, u.ID, golang)
	u, _ = s.UpsertSkill(ctx, u.ID, profile.UserSkill{SkillID: golang, Level: profile.Advanced, Years: 2})
	if got := s.Excluded(u); len(got) != 0 {
		t.Errorf("Excluded = %v; Go is known now, so its removal no longer empties the path", got)
	}
	ans, _ := s.Ask(ctx, u.ID, "next?")
	if !strings.Contains(ans.Text, "already have every skill") {
		t.Errorf("answer = %q, want the 'already have every skill' message", ans.Text)
	}
}
