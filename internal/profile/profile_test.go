package profile_test

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

func TestParseLevel(t *testing.T) {
	tests := []struct {
		in      string
		want    profile.Level
		wantErr bool
	}{
		{"beginner", profile.Beginner, false},
		{" Advanced ", profile.Advanced, false},
		{"EXPERT", profile.Expert, false},
		{"guru", 0, true},
		{"", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := profile.ParseLevel(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("ParseLevel(%q) = %v, %v; want %v, err=%v", tt.in, got, err, tt.want, tt.wantErr)
			}
			if err != nil && !errors.Is(err, profile.ErrInvalid) {
				t.Errorf("error does not wrap ErrInvalid: %v", err)
			}
		})
	}
}

func TestLevelJSONRoundTrip(t *testing.T) {
	in := profile.UserSkill{SkillID: 52, Level: profile.Intermediate, Years: 1.5}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"skill_id":52,"level":"intermediate","years":1.5}`; string(b) != want {
		t.Errorf("Marshal = %s, want %s", b, want)
	}
	var out profile.UserSkill
	if err := json.Unmarshal(b, &out); err != nil || out != in {
		t.Errorf("Unmarshal = %+v, %v; want %+v", out, err, in)
	}
	if err := json.Unmarshal([]byte(`{"level":"guru"}`), &out); !errors.Is(err, profile.ErrInvalid) {
		t.Errorf("bad level error = %v, want ErrInvalid", err)
	}
}

func TestUserSkillValidate(t *testing.T) {
	tests := []struct {
		name    string
		in      profile.UserSkill
		wantErr bool
	}{
		{"ok", profile.UserSkill{SkillID: 1, Level: profile.Beginner}, false},
		{"no skill", profile.UserSkill{Level: profile.Beginner}, true},
		{"no level", profile.UserSkill{SkillID: 1}, true},
		{"negative years", profile.UserSkill{SkillID: 1, Level: profile.Expert, Years: -1}, true},
		{"NaN years", profile.UserSkill{SkillID: 1, Level: profile.Expert, Years: math.NaN()}, true},
		{"infinite years", profile.UserSkill{SkillID: 1, Level: profile.Expert, Years: math.Inf(1)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.in.Validate(); (err != nil) != tt.wantErr {
				t.Errorf("Validate() = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestPathNextAndProgress(t *testing.T) {
	var nilPath *profile.Path
	if _, ok := nilPath.Next(); ok {
		t.Error("nil path has a next step")
	}
	p := &profile.Path{Steps: []profile.Step{
		{SkillID: 1, Hours: 10, Done: true},
		{SkillID: 2, Hours: 8},
		{SkillID: 3, Hours: 6},
	}}
	if s, ok := p.Next(); !ok || s.SkillID != 2 {
		t.Errorf("Next() = %+v, %v; want step 2", s, ok)
	}
	if done, total, left := p.Progress(); done != 1 || total != 3 || left != 14 {
		t.Errorf("Progress() = %d, %d, %d; want 1, 3, 14", done, total, left)
	}
}
