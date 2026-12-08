package web

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rafaelqueiroz89/mentor/internal/app"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
)

// tab is a dashboard tab, selected with ?tab=.
type tab string

const (
	tabProfile  tab = "profile"
	tabGaps     tab = "gaps"
	tabPath     tab = "path"
	tabProgress tab = "progress"
	tabAsk      tab = "ask"
)

// tabs lists the dashboard sections in the order of the brief's five capabilities.
var tabs = []tab{tabProfile, tabGaps, tabPath, tabProgress, tabAsk}

// defaultTab is the section a dashboard opens on.
const defaultTab = tabPath

// Label is the tab's visible name.
// No is the tab's 1-based position in the side index.
func (t tab) No() int { return slices.Index(tabs, t) + 1 }

func (t tab) Label() string {
	switch t {
	case tabPath:
		return "Learning path"
	case tabGaps:
		return "Gaps"
	case tabProfile:
		return "Profile & goal"
	case tabProgress:
		return "Progress"
	case tabAsk:
		return "Ask Mentor"
	}
	return string(t)
}

// setupStep is a step of the first-use wizard, selected with ?step=.
type setupStep string

const (
	stepSkills setupStep = "skills"
	stepGoal   setupStep = "goal"
	stepReview setupStep = "review"
)

// setupSteps lists the wizard steps in order. Naming yourself on the home page comes before them.
var setupSteps = []setupStep{stepSkills, stepGoal, stepReview}

// pickStep returns the wizard step to show: the requested one if it is valid (the review needs a
// goal), otherwise the first step the user has not done.
func pickStep(requested string, hasSkills, hasGoal bool) setupStep {
	if s := setupStep(requested); slices.Contains(setupSteps, s) && (s != stepReview || hasGoal) {
		return s
	}
	if hasGoal {
		return stepReview
	}
	if hasSkills {
		return stepGoal
	}
	return stepSkills
}

// stepperItem is one dot of the wizard's progress bar.
type stepperItem struct {
	No            int
	Label         string
	Done, Current bool
}

// stepper builds the wizard's progress bar, with the home page's name step first.
func stepper(current setupStep) []stepperItem {
	labels := []string{"You", "Your skills", "Your goal", "Your path"}
	now := slices.Index(setupSteps, current) + 1 // +1 for the name step
	items := make([]stepperItem, len(labels))
	for i, l := range labels {
		items[i] = stepperItem{No: i + 1, Label: l, Done: i < now, Current: i == now}
	}
	return items
}

// returnTo maps the values a form may send in its hidden "next" field to pages under /u/{id}.
// The value is only ever a key here, never a URL, so a crafted form cannot redirect elsewhere.
var returnTo = map[string]url.URL{
	"setup-skills": {Path: "/setup", RawQuery: "step=" + string(stepSkills)},
	"setup-goal":   {Path: "/setup", RawQuery: "step=" + string(stepGoal)},
	"setup-review": {Path: "/setup", RawQuery: "step=" + string(stepReview)},
	"path":         {RawQuery: "tab=" + string(tabPath)},
	"gaps":         {RawQuery: "tab=" + string(tabGaps)},
	"profile":      {RawQuery: "tab=" + string(tabProfile)},
	"progress":     {RawQuery: "tab=" + string(tabProgress)},
	"ask":          {RawQuery: "tab=" + string(tabAsk)},
}

// userURL is the URL of a page of user id; rel holds the path below /u/{id} and the query.
func userURL(id string, rel url.URL) *url.URL {
	return &url.URL{Path: "/u/" + id + rel.Path, RawQuery: rel.RawQuery}
}

// withFlash adds a message for the next page to show in its error banner.
func withFlash(u *url.URL, msg string) *url.URL {
	q := u.Query()
	q.Set("err", msg)
	u.RawQuery = q.Encode()
	return u
}

// formHandler handles a parsed UI form post and returns the outcome; form turns it into a redirect.
type formHandler func(r *http.Request) error

// form parses the body before h runs, so a malformed or oversized form never changes state, then
// redirects (POST, redirect, GET) to the page the form names in "next", or to def by default.
func (s *Server) form(def string, h formHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := parseForm(r)
		if err == nil {
			err = h(r)
		}
		next := def // per request: the handler is shared by every request on its route
		if v := r.PostForm.Get("next"); v != "" {
			if _, ok := returnTo[v]; ok {
				next = v
			}
		}
		s.back(w, r, err, next)
	})
}

// back redirects to a page of the user after a form post. Validation errors come back as a flash
// message so the user stays on the page; anything else is an error page.
func (s *Server) back(w http.ResponseWriter, r *http.Request, err error, next string) {
	target := userURL(r.PathValue("id"), returnTo[next])
	if err != nil {
		code, msg := s.statusOf(r, err)
		if code != http.StatusBadRequest && code != http.StatusNotFound {
			http.Error(w, msg, code)
			return
		}
		withFlash(target, msg)
	}
	http.Redirect(w, r, target.String(), http.StatusSeeOther)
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
	return layoutData{Title: title, Mode: s.opts.Mode, Err: r.URL.Query().Get("err"), Live: s.opts.Live}
}

// profileCookie remembers which profile this browser created or last opened, so the home page
// greets you instead of listing everybody. It is a convenience, not authentication: the profile
// URL is still the only key, as before.
const profileCookie = "mymentor_profile"

// profileCookieAge is how long a browser remembers its profile.
const profileCookieAge = 365 * 24 * time.Hour

// setProfileCookie stores id, or clears the cookie when id is empty.
func setProfileCookie(w http.ResponseWriter, r *http.Request, id string) {
	c := &http.Cookie{Name: profileCookie, Value: id, Path: "/", MaxAge: int(profileCookieAge.Seconds()),
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode}
	if id == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func rememberProfile(w http.ResponseWriter, r *http.Request, id string) { setProfileCookie(w, r, id) }
func forgetProfile(w http.ResponseWriter, r *http.Request)              { setProfileCookie(w, r, "") }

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
	http.Redirect(w, r, userURL(u.ID, returnTo["setup-skills"]).String(), http.StatusSeeOther)
}

// emptyReason says why a path has no steps.
type emptyReason string

const (
	notEmpty       emptyReason = ""
	emptyRemoved   emptyReason = "removed"   // the user took the remaining gaps off the list
	emptySatisfied emptyReason = "satisfied" // the user already has every skill the goal needs
)

// whyEmpty explains an empty path; removed lists the gaps the user took off the list.
func whyEmpty(steps int, removed []skills.Skill) emptyReason {
	switch {
	case steps > 0:
		return notEmpty
	case len(removed) > 0:
		return emptyRemoved
	default:
		return emptySatisfied
	}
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
	Links  []skills.Link // official material
	Videos string        // a YouTube search: Mentor's query for this learner, or the skill name
}

// videoSearch returns a YouTube search URL. A search, not a video id, so it can never point at a
// removed or made-up video.
func videoSearch(query string) string {
	u := url.URL{Scheme: "https", Host: "www.youtube.com", Path: "/results",
		RawQuery: url.Values{"search_query": {query}}.Encode()}
	return u.String()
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
	Empty     emptyReason // why Steps is empty, if it is

	Tab     tab           // dashboard: the open tab
	Tabs    []tab         // dashboard: every tab, in order
	Step    setupStep     // wizard: the current step
	Stepper []stepperItem // wizard: the progress bar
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
			q := cmp.Or(st.VideoQuery, st.Name+" tutorial")
			p.Steps = append(p.Steps, stepRow{Step: st, Index: i + 1, IsNext: hasNext && st.SkillID == next.SkillID,
				Links: s.svc.LinksFor(st.SkillID), Videos: videoSearch(q)})
		}
	}
	p.Empty = whyEmpty(len(p.Steps), p.Removed)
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
		target := userURL(u.ID, url.URL{Path: "/setup"})
		if msg := r.URL.Query().Get("err"); msg != "" {
			withFlash(target, msg)
		}
		http.Redirect(w, r, target.String(), http.StatusSeeOther)
		return
	}
	p := s.userModel(r, u)
	p.Tab = tab(r.URL.Query().Get("tab"))
	if !slices.Contains(tabs, p.Tab) {
		p.Tab = defaultTab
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
	p.Step = pickStep(r.URL.Query().Get("step"), len(u.Skills) > 0, !u.Goal.IsZero())
	p.Stepper = stepper(p.Step)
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
