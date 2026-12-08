package web

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/rafaelqueiroz89/mentor/internal/app"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// Pages a form can return to, under /u/{id}. A form names one in its hidden "next" field; the
// value is looked up here, never used as a URL, so a crafted form cannot redirect elsewhere.
var returnTo = map[string]string{
	"setup-skills": "/setup?step=skills",
	"setup-goal":   "/setup?step=goal",
	"setup-review": "/setup?step=review",
	"path":         "?tab=path",
	"gaps":         "?tab=gaps",
	"profile":      "?tab=profile",
	"ask":          "?tab=ask",
}

// Dashboard tabs, in display order.
var tabs = []string{"path", "gaps", "profile", "ask"}

// Setup wizard steps, in order. Naming yourself on the home page is step 1.
var setupSteps = []string{"skills", "goal", "review"}

// formHandler handles a parsed UI form post and returns the outcome; form turns it into a redirect.
type formHandler func(r *http.Request) error

// form parses the body before h runs, so a malformed or oversized form never changes state, then
// redirects (POST, redirect, GET) to the page the form names in "next", or to next by default.
func (s *Server) form(next string, h formHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := parseForm(r)
		if err == nil {
			err = h(r)
		}
		if _, ok := returnTo[r.PostForm.Get("next")]; ok {
			next = r.PostForm.Get("next")
		}
		s.back(w, r, err, next)
	})
}

// back redirects to a page of the user after a form post. Validation errors come back as a flash
// message so the user stays on the page; anything else is an error page.
func (s *Server) back(w http.ResponseWriter, r *http.Request, err error, next string) {
	target := "/u/" + url.PathEscape(r.PathValue("id")) + returnTo[next]
	if err != nil {
		code, msg := s.statusOf(r, err)
		if code != http.StatusBadRequest && code != http.StatusNotFound {
			http.Error(w, msg, code)
			return
		}
		target = withParam(target, "err", msg)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// withParam appends one query parameter to a local URL.
func withParam(target, key, value string) string {
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return target + sep + key + "=" + url.QueryEscape(value)
}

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

// uiError shows a plain error page.
func (s *Server) uiError(w http.ResponseWriter, r *http.Request, err error) {
	code, msg := s.statusOf(r, err)
	http.Error(w, msg, code)
}

type layoutData struct {
	Title string
	Mode  string
	Err   string // flash message from the last form post
	Live  bool   // Mentor calls Claude without injected faults (green dot in the header)
}

func (s *Server) layout(r *http.Request, title string) layoutData {
	live := strings.HasPrefix(s.opts.Mode, "Claude") && !strings.Contains(s.opts.Mode, "fault")
	return layoutData{Title: title, Mode: s.opts.Mode, Err: r.URL.Query().Get("err"), Live: live}
}

// profileCookie remembers which profile this browser created or last opened, so the home page
// greets you instead of listing everybody. It is a convenience, not authentication: the profile
// URL is still the only key, as before.
const profileCookie = "mymentor_profile"

func rememberProfile(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{Name: profileCookie, Value: id, Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
}

func forgetProfile(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: profileCookie, Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
}

type indexPage struct {
	layoutData
	Me       *profile.User // the profile this browser remembers, if it still exists
	Progress app.Progress
}

// uiIndex shows the start page: "continue" when this browser has a profile, otherwise the form
// to start one. Other people's profiles are never listed.
func (s *Server) uiIndex(w http.ResponseWriter, r *http.Request) {
	page := indexPage{layoutData: s.layout(r, "MyMentor")}
	if c, err := r.Cookie(profileCookie); err == nil {
		u, err := s.svc.User(r.Context(), c.Value)
		switch {
		case err == nil:
			page.Me, page.Progress = &u, app.ProgressOf(u)
		case errors.Is(err, profile.ErrNotFound):
			forgetProfile(w, r) // deleted, or a stale id: start fresh
		default:
			s.uiError(w, r, err)
			return
		}
	}
	s.render(w, r, "index.html", page)
}

// uiForget drops the remembered profile ("Not you?") so someone else can start one.
func (s *Server) uiForget(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		code, msg := s.statusOf(r, err)
		http.Error(w, msg, code)
		return
	}
	forgetProfile(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// uiCreateUser creates a profile and starts the setup wizard.
func (s *Server) uiCreateUser(w http.ResponseWriter, r *http.Request) {
	err := parseForm(r)
	var u profile.User
	if err == nil {
		u, err = s.svc.CreateUser(r.Context(), r.PostForm.Get("name"))
	}
	if err != nil {
		code, msg := s.statusOf(r, err)
		if code != http.StatusBadRequest {
			http.Error(w, msg, code)
			return
		}
		http.Redirect(w, r, "/?err="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}
	rememberProfile(w, r, u.ID)
	http.Redirect(w, r, "/u/"+url.PathEscape(u.ID)+returnTo["setup-skills"], http.StatusSeeOther)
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

// userPage is the model for both the setup wizard and the dashboard.
type userPage struct {
	layoutData
	User      profile.User
	Skills    []skillRow
	AllSkills []skills.Skill
	Roles     []plan.Role
	Levels    []profile.Level
	GoalTitle string
	GoalSkill int // the selected skill for a single-skill stack goal
	Gaps      []plan.Gap
	Removed   []skills.Skill // gaps the user took off the list, which they can restore
	Steps     []stepRow
	Progress  app.Progress
	Timeout   string

	Tab    string   // dashboard: the open tab
	Tabs   []string // dashboard: every tab, in order
	Step   string   // wizard: the current step
	StepNo int      // wizard: the step's number, counting the name on the home page as 1
}

// userModel loads everything the user pages show.
func (s *Server) userModel(r *http.Request, u profile.User) userPage {
	p := userPage{
		layoutData: s.layout(r, u.Name+" - MyMentor"),
		User:       u,
		AllSkills:  s.svc.Skills(),
		Roles:      s.svc.Roles(),
		Levels:     profile.Levels(),
		GoalTitle:  s.svc.GoalTitle(u.Goal),
		Gaps:       s.svc.GapsOf(u),
		Progress:   app.ProgressOf(u),
		Timeout:    s.svc.MentorTimeout().String(),
		Tabs:       tabs,
	}
	if u.Goal.Kind == profile.GoalStack && len(u.Goal.SkillIDs) > 0 {
		p.GoalSkill = u.Goal.SkillIDs[0]
	}
	for _, sk := range u.Skills {
		p.Skills = append(p.Skills, skillRow{ID: sk.SkillID, Name: s.svc.SkillName(sk.SkillID), Level: sk.Level, Years: sk.Years})
	}
	for _, id := range s.svc.Excluded(u) {
		p.Removed = append(p.Removed, skills.Skill{ID: id, Name: s.svc.SkillName(id)})
	}
	if u.Path != nil {
		next, hasNext := u.Path.Next()
		for i, st := range u.Path.Steps {
			p.Steps = append(p.Steps, stepRow{Step: st, Index: i + 1, IsNext: hasNext && st.SkillID == next.SkillID})
		}
	}
	return p
}

// uiUser shows the dashboard, one tab at a time. A user without a goal has not finished setup,
// so they go to the wizard instead, keeping any flash message.
func (s *Server) uiUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.svc.User(r.Context(), r.PathValue("id"))
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	rememberProfile(w, r, u.ID)
	if u.Goal.IsZero() {
		target := "/u/" + url.PathEscape(u.ID) + "/setup"
		if msg := r.URL.Query().Get("err"); msg != "" {
			target = withParam(target, "err", msg)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	p := s.userModel(r, u)
	p.Tab = r.URL.Query().Get("tab")
	if !slices.Contains(tabs, p.Tab) {
		p.Tab = tabs[0]
	}
	s.render(w, r, "user.html", p)
}

// uiSetup shows the first-use wizard: skills you have, then your goal, then the path it gives.
// Without a valid ?step= it opens the first step the user has not done.
func (s *Server) uiSetup(w http.ResponseWriter, r *http.Request) {
	u, err := s.svc.User(r.Context(), r.PathValue("id"))
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	rememberProfile(w, r, u.ID)
	p := s.userModel(r, u)
	p.Title = "Set up - MyMentor"
	p.Step = r.URL.Query().Get("step")
	switch {
	case slices.Contains(setupSteps, p.Step) && (p.Step != "review" || !u.Goal.IsZero()):
	case len(u.Skills) == 0 && u.Goal.IsZero():
		p.Step = "skills"
	case u.Goal.IsZero():
		p.Step = "goal"
	default:
		p.Step = "review"
	}
	p.StepNo = slices.Index(setupSteps, p.Step) + 2
	s.render(w, r, "setup.html", p)
}

func (s *Server) uiUpsertSkill(r *http.Request) error {
	id, err := formInt(r, "skill_id")
	if err != nil {
		return err
	}
	level, err := profile.ParseLevel(r.PostForm.Get("level"))
	if err != nil {
		return err
	}
	years, err := strconv.ParseFloat(strings.TrimSpace(r.PostForm.Get("years")), 64)
	if err != nil {
		return fmt.Errorf("%w: years must be a number", errBadRequest)
	}
	_, err = s.svc.UpsertSkill(r.Context(), r.PathValue("id"), profile.UserSkill{SkillID: id, Level: level, Years: years})
	return err
}

func (s *Server) uiRemoveSkill(r *http.Request) error {
	id, err := skillIDParam(r)
	if err != nil {
		return err
	}
	_, err = s.svc.RemoveSkill(r.Context(), r.PathValue("id"), id)
	return err
}

func (s *Server) uiSetGoal(r *http.Request) error {
	g := profile.Goal{Kind: profile.GoalKind(r.PostForm.Get("kind")), Target: r.PostForm.Get("target")}
	for _, v := range r.PostForm["skill_id"] {
		id, err := positiveInt("skill id", v)
		if err != nil {
			return err
		}
		g.SkillIDs = append(g.SkillIDs, id)
	}
	_, err := s.svc.SetGoal(r.Context(), r.PathValue("id"), g)
	return err
}

func (s *Server) uiAddGap(r *http.Request) error {
	id, err := formInt(r, "skill_id")
	if err != nil {
		return err
	}
	_, err = s.svc.AddGap(r.Context(), r.PathValue("id"), id)
	return err
}

func (s *Server) uiRemoveGap(r *http.Request) error {
	id, err := skillIDParam(r)
	if err != nil {
		return err
	}
	_, err = s.svc.RemoveGap(r.Context(), r.PathValue("id"), id)
	return err
}

func (s *Server) uiRestoreGap(r *http.Request) error {
	id, err := skillIDParam(r)
	if err != nil {
		return err
	}
	_, err = s.svc.RestoreGap(r.Context(), r.PathValue("id"), id)
	return err
}

func (s *Server) uiToggleStep(r *http.Request) error {
	id, err := skillIDParam(r)
	if err != nil {
		return err
	}
	done, err := strconv.ParseBool(r.PostForm.Get("done"))
	if err != nil {
		return fmt.Errorf("%w: done must be true or false", errBadRequest)
	}
	_, err = s.svc.SetStepDone(r.Context(), r.PathValue("id"), id, done)
	return err
}

func (s *Server) uiTailor(r *http.Request) error {
	_, err := s.svc.Tailor(r.Context(), r.PathValue("id"))
	return err
}

func (s *Server) uiAsk(r *http.Request) error {
	_, err := s.svc.Ask(r.Context(), r.PathValue("id"), r.PostForm.Get("question"))
	return err
}

// withNext pairs a page with the "next" target for a shared form partial.
type withNext struct {
	Page userPage
	Next string
}
