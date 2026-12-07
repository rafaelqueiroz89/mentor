package mentor_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/mentor"
)

// TestLiveClaude calls the real Messages API. It is skipped unless MENTOR_LIVE=1 and
// ANTHROPIC_API_KEY are set, because it costs money and needs the network:
//
//	MENTOR_LIVE=1 go test -run Live -v ./internal/mentor/
//
// It tailors the same path for an experienced C# developer and for a beginner, checks both answers
// pass validation, and logs the total hours so a person can see the personalisation.
func TestLiveClaude(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if os.Getenv("MENTOR_LIVE") != "1" || key == "" {
		t.Skip("set MENTOR_LIVE=1 and ANTHROPIC_API_KEY to call the real API")
	}
	c := mentor.NewClaude(key, "", slog.New(slog.NewTextHandler(os.Stderr, nil)))

	steps := []mentor.PathStep{
		{SkillID: 52, Name: "Golang", Hours: 40, Reason: "Your goal"},
		{SkillID: 70, Name: "GraphQL", Hours: 24, Reason: "Your goal"},
	}
	learners := []struct {
		name   string
		skills []mentor.KnownSkill
	}{
		{"senior C# developer", []mentor.KnownSkill{{Name: "C#", Level: "expert", Years: 10}, {Name: "ASP.NET Core", Level: "expert", Years: 8}}},
		{"beginner", []mentor.KnownSkill{{Name: "HTML", Level: "beginner", Years: 0.5}}},
	}
	for _, l := range learners {
		t.Run(l.name, func(t *testing.T) {
			req := mentor.Request{UserName: "Test", Skills: l.skills, Goal: "Go backend with GraphQL", Steps: steps}

			ctx, cancel := callContext()
			defer cancel()
			start := time.Now()
			tl, err := c.Tailor(ctx, req)
			if err != nil {
				t.Fatalf("Tailor: %v", err)
			}
			total := 0
			for _, st := range tl.Steps {
				total += st.Hours
				t.Logf("  %d: %dh, %s", st.SkillID, st.Hours, st.Note)
			}
			t.Logf("%s: %dh in total (graph estimate 64h), %s; summary: %s", l.name, total, time.Since(start).Round(time.Millisecond), tl.Summary)

			actx, acancel := callContext()
			defer acancel()
			start = time.Now()
			ans, err := c.Ask(actx, req, "What should I do first this week?")
			if err != nil {
				t.Fatalf("Ask: %v", err)
			}
			t.Logf("answer (%s): %s", time.Since(start).Round(time.Millisecond), ans)
		})
	}
}

// callContext gives one call the deadline the app gives one Mentor call by default
// (MENTOR_LLM_TIMEOUT=20s): Tailor and Ask each get their own, as in production.
func callContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}
