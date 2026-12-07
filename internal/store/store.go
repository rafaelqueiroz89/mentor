// Package store persists users in a single JSON file.
//
// Every write rewrites the whole file through a temporary file and a rename, so a crash leaves
// either the old or the new file, never half of one. A mutex serialises access within the
// process; the store is not meant to be shared between processes.
package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// ErrNotFound is returned when no user has the requested id. It is profile.ErrNotFound, so
// callers outside this package need not import it.
var ErrNotFound = profile.ErrNotFound

type document struct {
	Users map[string]profile.User `json:"users"`
}

// File is a JSON-file-backed user store. The zero value is not usable; call Open.
type File struct {
	path string

	mu    sync.Mutex
	users map[string]profile.User
}

// Open loads the store at path, creating its directory if needed. A missing file is an empty
// store; a corrupt one is an error rather than silently starting over.
func Open(path string) (*File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	f := &File{path: path, users: map[string]profile.User{}}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return f, nil
	case err != nil:
		return nil, fmt.Errorf("read store: %w", err)
	}
	var doc document
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("parse store %s: %w", path, err)
	}
	if doc.Users != nil {
		f.users = doc.Users
	}
	return f, nil
}

// Get returns a copy of the user with the given id.
func (f *File) Get(ctx context.Context, id string) (profile.User, error) {
	if err := ctx.Err(); err != nil {
		return profile.User{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return profile.User{}, fmt.Errorf("user %q: %w", id, ErrNotFound)
	}
	return clone(u)
}

// List returns copies of all users, oldest first.
func (f *File) List(ctx context.Context) ([]profile.User, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]profile.User, 0, len(f.users))
	for _, u := range f.users {
		c, err := clone(u)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b profile.User) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// Save inserts or replaces a user and flushes the file. On a write error the in-memory state is
// rolled back so memory and disk stay in step.
func (f *File) Save(ctx context.Context, u profile.User) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if u.ID == "" {
		return errors.New("save user: empty id")
	}
	c, err := clone(u)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	prev, existed := f.users[u.ID]
	f.users[u.ID] = c
	if err := f.flush(); err != nil {
		if existed {
			f.users[u.ID] = prev
		} else {
			delete(f.users, u.ID)
		}
		return err
	}
	return nil
}

// flush writes the whole document atomically. The caller holds f.mu.
func (f *File) flush() error {
	b, err := json.MarshalIndent(document{Users: f.users}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode store: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".mentor-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed

	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		return fmt.Errorf("replace store file: %w", err)
	}
	return nil
}

// clone deep-copies a user through JSON so callers never share slices or pointers with the
// store's map.
func clone(u profile.User) (profile.User, error) {
	b, err := json.Marshal(u)
	if err != nil {
		return profile.User{}, fmt.Errorf("clone user %q: %w", u.ID, err)
	}
	var out profile.User
	if err := json.Unmarshal(b, &out); err != nil {
		return profile.User{}, fmt.Errorf("clone user %q: %w", u.ID, err)
	}
	return out, nil
}
