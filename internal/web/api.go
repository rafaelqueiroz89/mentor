package web

import (
	"fmt"
	"net/http"

	"github.com/rafaelqueiroz89/mentor/internal/app"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// apiHandler returns a status, a body to encode as JSON, or an error mapped by statusOf.
type apiHandler func(w http.ResponseWriter, r *http.Request) (int, any, error)

func (s *Server) api(h apiHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body, err := h(w, r)
		if err != nil {
			code, msg := s.statusOf(r, err)
			writeJSON(w, code, map[string]string{"error": msg})
			return
		}
		writeJSON(w, status, body)
	})
}

// userView is the API representation of a user with derived data alongside.
type userView struct {
	profile.User
	GoalTitle string       `json:"goal_title"`
	Gaps      []plan.Gap   `json:"gaps"`
	Excluded  []int        `json:"excluded_gaps"` // removed goal requirements that RestoreGap brings back
	Progress  app.Progress `json:"progress"`
}

func (s *Server) view(u profile.User) userView {
	gaps := s.svc.GapsOf(u)
	if gaps == nil {
		gaps = []plan.Gap{}
	}
	excluded := s.svc.Excluded(u)
	if excluded == nil {
		excluded = []int{}
	}
	return userView{User: u, GoalTitle: s.svc.GoalTitle(u.Goal), Gaps: gaps, Excluded: excluded, Progress: app.ProgressOf(u)}
}

func (s *Server) apiSkills(http.ResponseWriter, *http.Request) (int, any, error) {
	return http.StatusOK, s.svc.Skills(), nil
}

func (s *Server) apiRoles(http.ResponseWriter, *http.Request) (int, any, error) {
	return http.StatusOK, s.svc.Roles(), nil
}

func (s *Server) apiUsers(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	users, err := s.svc.Users(r.Context())
	if err != nil {
		return 0, nil, err
	}
	out := make([]userView, 0, len(users))
	for _, u := range users {
		out = append(out, s.view(u))
	}
	return http.StatusOK, out, nil
}

func (s *Server) apiCreateUser(w http.ResponseWriter, r *http.Request) (int, any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	u, err := s.svc.CreateUser(r.Context(), in.Name)
	if err != nil {
		return 0, nil, err
	}
	w.Header().Set("Location", "/api/users/"+u.ID)
	return http.StatusCreated, s.view(u), nil
}

func (s *Server) apiUser(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	u, err := s.svc.User(r.Context(), r.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, s.view(u), nil
}

func (s *Server) apiSetSkills(w http.ResponseWriter, r *http.Request) (int, any, error) {
	var in []profile.UserSkill
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	u, err := s.svc.SetSkills(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, s.view(u), nil
}

func (s *Server) apiSetGoal(w http.ResponseWriter, r *http.Request) (int, any, error) {
	var in profile.Goal
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	u, err := s.svc.SetGoal(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, s.view(u), nil
}

func (s *Server) apiGaps(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	gaps, err := s.svc.Gaps(r.Context(), r.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	if gaps == nil {
		gaps = []plan.Gap{}
	}
	return http.StatusOK, gaps, nil
}

func (s *Server) apiAddGap(w http.ResponseWriter, r *http.Request) (int, any, error) {
	var in struct {
		SkillID int `json:"skill_id"`
	}
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	u, err := s.svc.AddGap(r.Context(), r.PathValue("id"), in.SkillID)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, s.view(u), nil
}

func (s *Server) apiRemoveGap(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	skillID, err := skillIDParam(r)
	if err != nil {
		return 0, nil, err
	}
	u, err := s.svc.RemoveGap(r.Context(), r.PathValue("id"), skillID)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, s.view(u), nil
}

func (s *Server) apiRestoreGap(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	skillID, err := skillIDParam(r)
	if err != nil {
		return 0, nil, err
	}
	u, err := s.svc.RestoreGap(r.Context(), r.PathValue("id"), skillID)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, s.view(u), nil
}

func (s *Server) apiPath(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	u, err := s.svc.User(r.Context(), r.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	if u.Path == nil {
		return 0, nil, fmt.Errorf("no learning path yet, set a goal first: %w", profile.ErrNotFound)
	}
	return http.StatusOK, u.Path, nil
}

// apiTailor always answers 200 when the user exists: a Mentor failure is a normal outcome,
// reported in path.mentor (ok=false, reason, notice) next to the graph-based path.
func (s *Server) apiTailor(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	u, err := s.svc.Tailor(r.Context(), r.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, u.Path, nil
}

func (s *Server) apiStepDone(done bool) apiHandler {
	return func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		skillID, err := skillIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		u, err := s.svc.SetStepDone(r.Context(), r.PathValue("id"), skillID, done)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, app.ProgressOf(u), nil
	}
}

func (s *Server) apiNext(_ http.ResponseWriter, r *http.Request) (int, any, error) {
	u, err := s.svc.User(r.Context(), r.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, app.ProgressOf(u), nil
}

func (s *Server) apiAsk(w http.ResponseWriter, r *http.Request) (int, any, error) {
	var in struct {
		Question string `json:"question"`
	}
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	ans, err := s.svc.Ask(r.Context(), r.PathValue("id"), in.Question)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, ans, nil
}
