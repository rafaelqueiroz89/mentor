package web

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

func TestInitials(t *testing.T) {
	tests := map[string]string{
		"Ada Lovelace":          "AL",
		"ada":                   "A",
		"Grace Brewster Hopper": "GB",
		"  ":                    "?",
		"(test) user":           "TU",
		"Émile Zola":            "ÉZ",
	}
	for in, want := range tests {
		if got := initials(in); got != want {
			t.Errorf("initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickStep(t *testing.T) {
	tests := []struct {
		requested          string
		hasSkills, hasGoal bool
		want               setupStep
	}{
		{"", false, false, stepSkills},
		{"", true, false, stepGoal},
		{"", true, true, stepReview},
		{"goal", false, false, stepGoal},
		{"skills", true, true, stepSkills},
		{"review", true, false, stepGoal}, // no goal yet, so nothing to review
		{"review", false, true, stepReview},
		{"nonsense", false, false, stepSkills},
	}
	for _, tt := range tests {
		if got := pickStep(tt.requested, tt.hasSkills, tt.hasGoal); got != tt.want {
			t.Errorf("pickStep(%q, %v, %v) = %q, want %q", tt.requested, tt.hasSkills, tt.hasGoal, got, tt.want)
		}
	}
}

func TestStepper(t *testing.T) {
	items := stepper(stepGoal)
	if len(items) != 4 {
		t.Fatalf("got %d items, want 4", len(items))
	}
	for i, want := range []struct{ done, current bool }{{true, false}, {true, false}, {false, true}, {false, false}} {
		if items[i].Done != want.done || items[i].Current != want.current {
			t.Errorf("item %d (%s): done=%v current=%v", i, items[i].Label, items[i].Done, items[i].Current)
		}
	}
}

func TestUserURL(t *testing.T) {
	tests := []struct {
		next, flash, want string
	}{
		{"path", "", "/u/abc?tab=path"},
		{"setup-goal", "", "/u/abc/setup?step=goal"},
		{"gaps", "bad & worse", "/u/abc?err=bad+%26+worse&tab=gaps"},
		{"unknown", "", "/u/abc"},
	}
	for _, tt := range tests {
		u := userURL("abc", returnTo[tt.next])
		if tt.flash != "" {
			withFlash(u, tt.flash)
		}
		if got := u.String(); got != tt.want {
			t.Errorf("next %q: got %s, want %s", tt.next, got, tt.want)
		}
	}
}

func TestWhyEmpty(t *testing.T) {
	removed := []skills.Skill{{ID: 52, Name: "Golang"}}
	tests := []struct {
		steps   int
		removed []skills.Skill
		want    emptyReason
	}{
		{3, nil, notEmpty},
		{3, removed, notEmpty},
		{0, removed, emptyRemoved},
		{0, nil, emptySatisfied},
	}
	for _, tt := range tests {
		if got := whyEmpty(tt.steps, tt.removed); got != tt.want {
			t.Errorf("whyEmpty(%d, %v) = %q, want %q", tt.steps, tt.removed, got, tt.want)
		}
	}
}

func TestStatusRecorder(t *testing.T) {
	tests := []struct {
		name  string
		write func(w http.ResponseWriter)
		want  int
	}{
		{"implicit 200 on write", func(w http.ResponseWriter) { w.Write([]byte("hi")) }, http.StatusOK},
		{"explicit status", func(w http.ResponseWriter) { w.WriteHeader(http.StatusTeapot) }, http.StatusTeapot},
		{"second WriteHeader ignored", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusNotFound)
			w.WriteHeader(http.StatusOK)
		}, http.StatusNotFound},
		{"informational then final", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusCreated)
		}, http.StatusCreated},
		{"nothing written", func(http.ResponseWriter) {}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &statusRecorder{ResponseWriter: httptest.NewRecorder()}
			tt.write(rec)
			if rec.status != tt.want {
				t.Errorf("status = %d, want %d", rec.status, tt.want)
			}
		})
	}
}

func TestPanicIsLoggedWith500(t *testing.T) {
	var logs strings.Builder
	s := &Server{log: slog.New(slog.NewTextHandler(&logs, nil))}
	h := chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }), s.logRequests, s.recoverer)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if w.Code != http.StatusInternalServerError || !strings.Contains(logs.String(), "status=500") {
		t.Errorf("code %d, logs %q", w.Code, logs.String())
	}
}

func TestVideoSearch(t *testing.T) {
	tests := map[string]string{
		"Golang tutorial":              "https://www.youtube.com/results?search_query=Golang+tutorial",
		"goroutines for C# developers": "https://www.youtube.com/results?search_query=goroutines+for+C%23+developers",
		`"quoted" & <odd>`:             "https://www.youtube.com/results?search_query=%22quoted%22+%26+%3Codd%3E",
	}
	for q, want := range tests {
		if got := videoSearch(q); got != want {
			t.Errorf("videoSearch(%q) = %s, want %s", q, got, want)
		}
	}
}
