// Package web serves Mentor's REST API under /api and a small server-rendered UI, both on the
// standard library's method-and-path routing (Go 1.22+).
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/app"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

//go:embed templates/*.html static/*
var assets embed.FS

// Server holds the HTTP handlers.
type Server struct {
	svc   *app.Service
	log   *slog.Logger
	mode  string // human description of Mentor's mode, shown in the UI header
	pages map[string]*template.Template
}

// New parses the templates and returns a Server. mode describes how Mentor runs, for example
// "Claude (claude-opus-5-5)" or "offline: no ANTHROPIC_API_KEY".
func New(svc *app.Service, log *slog.Logger, mode string) (*Server, error) {
	s := &Server{svc: svc, log: log, mode: mode, pages: map[string]*template.Template{}}
	for _, page := range []string{"index.html", "user.html"} {
		t, err := template.New(page).Funcs(funcs).ParseFS(assets, "templates/layout.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		s.pages[page] = t
	}
	return s, nil
}

// Handler returns the routed handler wrapped in logging and panic recovery.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "ok")
	})

	// REST API.
	mux.Handle("GET /api/skills", s.api(s.apiSkills))
	mux.Handle("GET /api/roles", s.api(s.apiRoles))
	mux.Handle("GET /api/users", s.api(s.apiUsers))
	mux.Handle("POST /api/users", s.api(s.apiCreateUser))
	mux.Handle("GET /api/users/{id}", s.api(s.apiUser))
	mux.Handle("PUT /api/users/{id}/skills", s.api(s.apiSetSkills))
	mux.Handle("PUT /api/users/{id}/goal", s.api(s.apiSetGoal))
	mux.Handle("GET /api/users/{id}/gaps", s.api(s.apiGaps))
	mux.Handle("POST /api/users/{id}/gaps", s.api(s.apiAddGap))
	mux.Handle("DELETE /api/users/{id}/gaps/{skillID}", s.api(s.apiRemoveGap))
	mux.Handle("GET /api/users/{id}/path", s.api(s.apiPath))
	mux.Handle("POST /api/users/{id}/path/tailor", s.api(s.apiTailor))
	mux.Handle("PUT /api/users/{id}/path/steps/{skillID}/done", s.api(s.apiStepDone(true)))
	mux.Handle("DELETE /api/users/{id}/path/steps/{skillID}/done", s.api(s.apiStepDone(false)))
	mux.Handle("GET /api/users/{id}/next", s.api(s.apiNext))
	mux.Handle("POST /api/users/{id}/ask", s.api(s.apiAsk))

	// Web UI: plain forms, POST then redirect.
	mux.HandleFunc("GET /{$}", s.uiIndex)
	mux.HandleFunc("POST /users", s.uiCreateUser)
	mux.HandleFunc("GET /u/{id}", s.uiUser)
	mux.HandleFunc("POST /u/{id}/skills", s.uiUpsertSkill)
	mux.HandleFunc("POST /u/{id}/skills/{skillID}/delete", s.uiRemoveSkill)
	mux.HandleFunc("POST /u/{id}/goal", s.uiSetGoal)
	mux.HandleFunc("POST /u/{id}/gaps", s.uiAddGap)
	mux.HandleFunc("POST /u/{id}/gaps/{skillID}/delete", s.uiRemoveGap)
	mux.HandleFunc("POST /u/{id}/steps/{skillID}/toggle", s.uiToggleStep)
	mux.HandleFunc("POST /u/{id}/tailor", s.uiTailor)
	mux.HandleFunc("POST /u/{id}/ask", s.uiAsk)

	static, _ := fs.Sub(assets, "static") // the embed pattern guarantees the directory
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	return s.recoverer(s.logRequests(sameOrigin(limitBody(mux))))
}

// statusRecorder captures the response status for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.LogAttrs(r.Context(), slog.LevelInfo, "http",
			slog.String("method", r.Method), slog.String("path", r.URL.Path),
			slog.Int("status", rec.status), slog.Duration("elapsed", time.Since(start).Round(time.Millisecond)))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic", "path", r.URL.Path, "value", v)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// statusOf maps domain errors to HTTP status codes and a message safe to show the client.
func (s *Server) statusOf(r *http.Request, err error) (int, string) {
	switch {
	case errors.Is(err, profile.ErrNotFound):
		return http.StatusNotFound, err.Error()
	case errors.Is(err, errTooLarge):
		return http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, profile.ErrInvalid), errors.Is(err, errBadRequest):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, "request canceled or timed out"
	default:
		s.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		return http.StatusInternalServerError, "internal error"
	}
}

var errBadRequest = errors.New("bad request")

// maxBody bounds request bodies; Mentor's payloads are tiny.
const maxBody = 64 << 10

// errTooLarge marks a body over maxBody.
var errTooLarge = errors.New("request body too large")

// decode reads exactly one JSON value from the body, rejecting unknown fields, trailing data and
// bodies over maxBody (the limit itself is applied by limitBody for every request).
func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return bodyError(err)
	}
	// A second Decode must hit EOF: More() would accept a stray "]" or "}" and hide read errors.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil || !isTooLarge(err) {
			return fmt.Errorf("%w: body must be a single JSON value", errBadRequest)
		}
		return bodyError(err)
	}
	return nil
}

func bodyError(err error) error {
	if isTooLarge(err) {
		return fmt.Errorf("%w: limit is %d bytes", errTooLarge, maxBody)
	}
	return fmt.Errorf("%w: invalid JSON body: %v", errBadRequest, err)
}

func isTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

// limitBody caps every request body, so neither JSON decoding nor form parsing (including
// multipart, which the UI never sends) can read more than maxBody.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// sameOrigin rejects state-changing requests that a browser sent from another site. Mentor has no
// login (it is a local, single-user tool), so this stops a malicious page from posting to it.
// Requests without an Origin header (curl, tests) are allowed.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host != r.Host {
					http.Error(w, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v) // the status is already sent; a write error means the client went away
}

var funcs = template.FuncMap{
	"lower": strings.ToLower,
	"pct": func(done, total int) int {
		if total == 0 {
			return 0
		}
		return done * 100 / total
	},
	"join": func(items []string) string { return strings.Join(items, ", ") },
	"ago": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Local().Format("15:04:05")
	},
}
