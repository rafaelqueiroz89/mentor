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
