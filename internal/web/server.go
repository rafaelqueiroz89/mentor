// Package web serves Mentor's REST API under /api and a small server-rendered UI, both on the
// standard library's method-and-path routing (Go 1.22+).
package web

import (
	"context"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

//go:embed templates/*.html static/*
var assets embed.FS

// Service is what the HTTP layer needs from the application. It is declared here, by its
// consumer, so handlers depend on behaviour rather than on app's concrete type.
type Service interface {
	Skills() []skills.Skill
	SkillName(id int) string
	Roles() []plan.Role
	GoalTitle(g profile.Goal) string
	MentorTimeout() time.Duration
	GapsOf(u profile.User) []plan.Gap
	Excluded(u profile.User) []int

	User(ctx context.Context, id string) (profile.User, error)
	Users(ctx context.Context) ([]profile.User, error)
	Gaps(ctx context.Context, id string) ([]plan.Gap, error)

	CreateUser(ctx context.Context, name string) (profile.User, error)
	SetSkills(ctx context.Context, id string, skills []profile.UserSkill) (profile.User, error)
	UpsertSkill(ctx context.Context, id string, sk profile.UserSkill) (profile.User, error)
	RemoveSkill(ctx context.Context, id string, skillID int) (profile.User, error)
	SetGoal(ctx context.Context, id string, g profile.Goal) (profile.User, error)
	AddGap(ctx context.Context, id string, skillID int) (profile.User, error)
	RemoveGap(ctx context.Context, id string, skillID int) (profile.User, error)
	RestoreGap(ctx context.Context, id string, skillID int) (profile.User, error)
	SetStepDone(ctx context.Context, id string, skillID int, done bool) (profile.User, error)

	Tailor(ctx context.Context, id string) (profile.User, error)
	Ask(ctx context.Context, id, question string) (profile.Answer, error)
}

// Options configures a Server.
type Options struct {
	// Mode describes how Mentor runs, for example "Claude (claude-opus-5-5)". Shown in the header.
	Mode string
	// Hosts, when set, is the only Host header values (without port) the server answers. A server
	// on loopback sets it to the loopback names, which blocks DNS-rebinding attacks.
	Hosts []string
}

// Server holds the HTTP handlers.
type Server struct {
	svc   Service
	log   *slog.Logger
	opts  Options
	pages map[string]*template.Template
}

// New parses the templates and returns a Server.
func New(svc Service, log *slog.Logger, opts Options) (*Server, error) {
	s := &Server{svc: svc, log: log, opts: opts, pages: map[string]*template.Template{}}
	for _, page := range []string{"index.html", "user.html", "setup.html"} {
		t, err := template.New(page).Funcs(funcs).ParseFS(assets, "templates/layout.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		s.pages[page] = t
	}
	return s, nil
}

// LoopbackHosts are the Host names a server bound to loopback should accept.
var LoopbackHosts = []string{"localhost", "127.0.0.1", "::1"}

// Handler returns the routed handler wrapped in the middleware chain.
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
	mux.Handle("POST /api/users/{id}/gaps/{skillID}/restore", s.api(s.apiRestoreGap))
	mux.Handle("GET /api/users/{id}/path", s.api(s.apiPath))
	mux.Handle("POST /api/users/{id}/path/tailor", s.api(s.apiTailor))
	mux.Handle("PUT /api/users/{id}/path/steps/{skillID}/done", s.api(s.apiStepDone(true)))
	mux.Handle("DELETE /api/users/{id}/path/steps/{skillID}/done", s.api(s.apiStepDone(false)))
	mux.Handle("GET /api/users/{id}/next", s.api(s.apiNext))
	mux.Handle("POST /api/users/{id}/ask", s.api(s.apiAsk))

	// Web UI: plain forms, POST then redirect. Every form body is parsed and checked before the
	// handler runs (see form).
	mux.HandleFunc("GET /{$}", s.uiIndex)
	mux.HandleFunc("POST /users", s.uiCreateUser)
	mux.HandleFunc("POST /forget", s.uiForget)
	mux.HandleFunc("GET /u/{id}", s.uiUser)
	mux.HandleFunc("GET /u/{id}/setup", s.uiSetup)
	mux.Handle("POST /u/{id}/skills", s.form("profile", s.uiUpsertSkill))
	mux.Handle("POST /u/{id}/skills/{skillID}/delete", s.form("profile", s.uiRemoveSkill))
	mux.Handle("POST /u/{id}/goal", s.form("path", s.uiSetGoal))
	mux.Handle("POST /u/{id}/gaps", s.form("gaps", s.uiAddGap))
	mux.Handle("POST /u/{id}/gaps/{skillID}/delete", s.form("gaps", s.uiRemoveGap))
	mux.Handle("POST /u/{id}/gaps/{skillID}/restore", s.form("gaps", s.uiRestoreGap))
	mux.Handle("POST /u/{id}/steps/{skillID}/toggle", s.form("path", s.uiToggleStep))
	mux.Handle("POST /u/{id}/tailor", s.form("path", s.uiTailor))
	mux.Handle("POST /u/{id}/ask", s.form("ask", s.uiAsk))

	static, _ := fs.Sub(assets, "static") // the embed pattern guarantees the directory
	mux.Handle("GET /static/", http.StripPrefix("/static/", noListing(http.FileServerFS(static))))

	return chain(mux,
		s.recoverer,
		s.logRequests,
		securityHeaders,
		allowHosts(s.opts.Hosts),
		sameOrigin,
		limitBody,
	)
}

// skillOptions is the data for the "skillOptions" template.
type skillOptions struct {
	Skills   []skills.Skill
	Selected int
}

var funcs = template.FuncMap{
	"options": func(all []skills.Skill, selected int) skillOptions { return skillOptions{all, selected} },
	"pct": func(done, total int) int {
		if total == 0 {
			return 0
		}
		return done * 100 / total
	},
	"join": func(items []string) string { return strings.Join(items, ", ") },
	"clock": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Local().Format("15:04:05")
	},
	"iso":       func(t time.Time) string { return t.Format(time.RFC3339) },
	"initials":  initials,
	"returning": func(p userPage, next string) withNext { return withNext{p, next} },
	"tabLabel":  tabLabel,
	"list":      func(items ...string) []string { return items },
	"inc":       func(i int) int { return i + 1 },
}

// initials returns up to two uppercase initials for an avatar, for example "Ada Lovelace" -> "AL".
func initials(name string) string {
	var out []rune
	for _, word := range strings.Fields(name) {
		for _, r := range word {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// tabLabel is the visible name of a dashboard tab.
func tabLabel(tab string) string {
	switch tab {
	case "path":
		return "Learning path"
	case "gaps":
		return "Gaps"
	case "profile":
		return "Profile & goal"
	case "ask":
		return "Ask Mentor"
	}
	return tab
}
