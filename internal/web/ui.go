package web

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rafaelqueiroz89/mentor/internal/app"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// render executes a page into a buffer first, so a template error becomes a clean 500 instead
// of half a page.
func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, data any) {
	var buf bytes.Buffer
	if err := s.pages[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.log.ErrorContext(r.Context(), "render", "page", page, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// uiError shows an error page for errors that are not simple validation failures.
func (s *Server) uiError(w http.ResponseWriter, r *http.Request, err error) {
	code, msg := s.statusOf(r, err)
	http.Error(w, msg, code)
}

// back redirects to the user page after a form post, carrying a flash message. Validation errors
// come back as flash messages so the user stays on the page.
func (s *Server) back(w http.ResponseWriter, r *http.Request, err error, anchor string) {
	target := "/u/" + url.PathEscape(r.PathValue("id"))
	if err != nil {
		code, msg := s.statusOf(r, err)
		if code != http.StatusBadRequest && code != http.StatusNotFound {
			s.uiError(w, r, err)
			return
		}
		target += "?err=" + url.QueryEscape(msg)
	}
	http.Redirect(w, r, target+anchor, http.StatusSeeOther)
}

type layoutData struct {
	Title string
	Mode  string
}

type indexPage struct {
	layoutData
	Users []profile.User
	Err   string
}

func (s *Server) uiIndex(w http.ResponseWriter, r *http.Request) {
	users, err := s.svc.Users(r.Context())
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	s.render(w, r, "index.html", indexPage{
		layoutData: layoutData{Title: "Mentor", Mode: s.mode},
		Users:      users,
		Err:        r.URL.Query().Get("err"),
	})
}

func (s *Server) uiCreateUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.svc.CreateUser(r.Context(), r.FormValue("name"))
	if err != nil {
		code, msg := s.statusOf(r, err)
		if code != http.StatusBadRequest {
			s.uiError(w, r, err)
			return
		}
		http.Redirect(w, r, "/?err="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/u/"+url.PathEscape(u.ID), http.StatusSeeOther)
}

type skillRow struct {
	ID    int
	Name  string
	Level profile.Level
	Years float64
}

type stepRow struct {
	profile.Step
	Index  int
	IsNext bool
}

type userPage struct {
	layoutData
	User      profile.User
	Err       string
	Skills    []skillRow
	AllSkills []skills.Skill
	Roles     []plan.Role
	Levels    []profile.Level
	GoalTitle string
	GoalSkill int // the selected skill for a single-skill stack goal
	Gaps      []plan.Gap
	Steps     []stepRow
	Progress  app.Progress
	Timeout   string
}

func (s *Server) uiUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.svc.User(r.Context(), r.PathValue("id"))
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	g := s.svc.Planner().Graph()
	p := userPage{
		layoutData: layoutData{Title: u.Name + " - Mentor", Mode: s.mode},
		User:       u,
		Err:        r.URL.Query().Get("err"),
		AllSkills:  g.All(),
		Roles:      s.svc.Planner().Roles(),
		Levels:     profile.Levels(),
		GoalTitle:  s.svc.Planner().GoalTitle(u.Goal),
		Gaps:       s.svc.GapsOf(u),
		Progress:   app.ProgressOf(u),
		Timeout:    s.svc.MentorTimeout().String(),
	}
	if u.Goal.Kind == profile.GoalStack && len(u.Goal.SkillIDs) > 0 {
		p.GoalSkill = u.Goal.SkillIDs[0]
	}
	for _, sk := range u.Skills {
		p.Skills = append(p.Skills, skillRow{ID: sk.SkillID, Name: g.Name(sk.SkillID), Level: sk.Level, Years: sk.Years})
	}
	if u.Path != nil {
		next, hasNext := u.Path.Next()
		for i, st := range u.Path.Steps {
			p.Steps = append(p.Steps, stepRow{Step: st, Index: i + 1, IsNext: hasNext && st.SkillID == next.SkillID})
		}
	}
	s.render(w, r, "user.html", p)
}

// formInt parses a positive integer form field.
func formInt(r *http.Request, name string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(r.FormValue(name)))
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%w: choose a value for %s", errBadRequest, name)
	}
	return v, nil
}

func (s *Server) uiUpsertSkill(w http.ResponseWriter, r *http.Request) {
	sk, err := func() (profile.UserSkill, error) {
		id, err := formInt(r, "skill_id")
		if err != nil {
			return profile.UserSkill{}, err
		}
		level, err := profile.ParseLevel(r.FormValue("level"))
		if err != nil {
			return profile.UserSkill{}, err
		}
		years, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("years")), 64)
		if err != nil {
			return profile.UserSkill{}, fmt.Errorf("%w: years must be a number", errBadRequest)
		}
		return profile.UserSkill{SkillID: id, Level: level, Years: years}, nil
	}()
	if err == nil {
		_, err = s.svc.UpsertSkill(r.Context(), r.PathValue("id"), sk)
	}
	s.back(w, r, err, "#profile")
}

func (s *Server) uiRemoveSkill(w http.ResponseWriter, r *http.Request) {
	id, err := skillIDParam(r)
	if err == nil {
		_, err = s.svc.RemoveSkill(r.Context(), r.PathValue("id"), id)
	}
	s.back(w, r, err, "#profile")
}

func (s *Server) uiSetGoal(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.back(w, r, fmt.Errorf("%w: %v", errBadRequest, err), "#goal")
		return
	}
	g := profile.Goal{Kind: profile.GoalKind(r.PostForm.Get("kind")), Target: r.PostForm.Get("target")}
	for _, v := range r.PostForm["skill_id"] {
		id, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || id <= 0 {
			s.back(w, r, fmt.Errorf("%w: skill id %q is not a positive integer", errBadRequest, v), "#goal")
			return
		}
		g.SkillIDs = append(g.SkillIDs, id)
	}
	_, err := s.svc.SetGoal(r.Context(), r.PathValue("id"), g)
	s.back(w, r, err, "#goal")
}

func (s *Server) uiAddGap(w http.ResponseWriter, r *http.Request) {
	id, err := formInt(r, "skill_id")
	if err == nil {
		_, err = s.svc.AddGap(r.Context(), r.PathValue("id"), id)
	}
	s.back(w, r, err, "#gaps")
}

func (s *Server) uiRemoveGap(w http.ResponseWriter, r *http.Request) {
	id, err := skillIDParam(r)
	if err == nil {
		_, err = s.svc.RemoveGap(r.Context(), r.PathValue("id"), id)
	}
	s.back(w, r, err, "#gaps")
}

func (s *Server) uiToggleStep(w http.ResponseWriter, r *http.Request) {
	id, err := skillIDParam(r)
	if err == nil {
		_, err = s.svc.SetStepDone(r.Context(), r.PathValue("id"), id, r.FormValue("done") == "true")
	}
	s.back(w, r, err, "#path")
}

func (s *Server) uiTailor(w http.ResponseWriter, r *http.Request) {
	_, err := s.svc.Tailor(r.Context(), r.PathValue("id"))
	s.back(w, r, err, "#path")
}

func (s *Server) uiAsk(w http.ResponseWriter, r *http.Request) {
	_, err := s.svc.Ask(r.Context(), r.PathValue("id"), r.FormValue("question"))
	s.back(w, r, err, "#ask")
}
