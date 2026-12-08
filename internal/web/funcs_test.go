package web

import "testing"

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
