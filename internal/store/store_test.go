package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/store"
)

func TestSaveGetAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data", "mentor.json")

	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	u := profile.User{
		ID:        "u1",
		Name:      "Ada",
		Skills:    []profile.UserSkill{{SkillID: 91, Level: profile.Expert, Years: 10}},
		Goal:      profile.Goal{Kind: profile.GoalStack, SkillIDs: []int{52}},
		CreatedAt: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC),
	}
	if err := s.Save(ctx, u); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, err := reopened.Get(ctx, "u1")
	if err != nil {
		t.Fatalf("Get after reopen: %v", err)
	}
	if got.Name != "Ada" || got.Skills[0].Level != profile.Expert || got.Goal.SkillIDs[0] != 52 {
		t.Errorf("round trip lost data: %+v", got)
	}
}

func TestGetReturnsCopies(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "m.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, profile.User{ID: "u1", Skills: []profile.UserSkill{{SkillID: 1, Level: profile.Beginner}}}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Get(ctx, "u1")
	a.Skills[0].SkillID = 999
	b, _ := s.Get(ctx, "u1")
	if b.Skills[0].SkillID != 1 {
		t.Error("mutating a returned user changed the store")
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s, err := store.Open(filepath.Join(dir, "m.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Get(missing) = %v, want ErrNotFound", err)
	}
	if err := s.Save(ctx, profile.User{}); err == nil {
		t.Error("Save with empty id succeeded")
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Get(canceled, "x"); !errors.Is(err, context.Canceled) {
		t.Errorf("Get with canceled ctx = %v, want context.Canceled", err)
	}

	corrupt := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corrupt, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(corrupt); err == nil {
		t.Error("Open(corrupt) succeeded, want an error")
	}
}

func TestListIsOrderedAndConcurrentSavesAreSafe(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "m.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			u := profile.User{ID: string(rune('a' + i)), CreatedAt: base.Add(time.Duration(i) * time.Minute)}
			if err := s.Save(ctx, u); err != nil {
				t.Errorf("Save %d: %v", i, err)
			}
		})
	}
	wg.Wait()

	users, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 20 {
		t.Fatalf("List returned %d users, want 20", len(users))
	}
	for i := 1; i < len(users); i++ {
		if users[i].CreatedAt.Before(users[i-1].CreatedAt) {
			t.Fatalf("List not ordered by CreatedAt at %d", i)
		}
	}
}

func TestSaveRollsBackWhenTheFileCannotBeWritten(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "m.json")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// A directory where the data file should be makes the final rename fail.
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, profile.User{ID: "u1"}); err == nil {
		t.Fatal("Save succeeded although the file could not be replaced")
	}
	if _, err := s.Get(ctx, "u1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("failed Save left the user in memory: %v", err)
	}
}
