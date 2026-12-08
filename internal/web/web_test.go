package web_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rafaelqueiroz89/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/app"
	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/plan"
	"github.com/rafaelqueiroz89/mentor/internal/skills"
	"github.com/rafaelqueiroz89/mentor/internal/store"
	"github.com/rafaelqueiroz89/mentor/internal/web"
)

func newServer(t *testing.T, adv mentoradv.Advisor) *httptest.Server {
	t.Helper()
	return newServerWith(t, adv, web.Options{Mode: "test"})
}

// The application service must satisfy the interface the web layer declares.
var _ web.Service = (*app.Service)(nil)

func newServerWith(t *testing.T, adv mentoradv.Advisor, opts web.Options) *httptest.Server {
	t.Helper()
	g, err := skills.Load(bytes.NewReader(mentor.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.New(g)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "m.json"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	links, err := skills.LoadLinks(bytes.NewReader(mentor.LinksJSON), g)
	if err != nil {
		t.Fatal(err)
	}
	svc := app.New(st, p, adv, log, app.Config{MentorTimeout: 50 * time.Millisecond, Links: links})
	srv, err := web.New(svc, log, opts)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// call sends a JSON request and decodes the JSON response into out (when non-nil).
func call(t *testing.T, ts *httptest.Server, method, path, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("%s %s: Content-Type %q", method, path, ct)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

type userResp struct {
	ID   string `json:"id"`
	Gaps []struct {
		SkillID int    `json:"skill_id"`
		Origin  string `json:"origin"`
	} `json:"gaps"`
	Path *struct {
		Source string `json:"source"`
		Steps  []struct {
			SkillID int  `json:"skill_id"`
			Hours   int  `json:"hours"`
			Done    bool `json:"done"`
		} `json:"steps"`
		Mentor *struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
			Notice string `json:"notice"`
		} `json:"mentor"`
	} `json:"path"`
	Progress struct {
		Done int `json:"done"`
		Next *struct {
			SkillID int `json:"skill_id"`
		} `json:"next"`
	} `json:"progress"`
}

func TestAPIEndToEnd(t *testing.T) {
	ts := newServer(t, mentoradv.Faulty{Next: mentoradv.Offline{}, Fault: mentoradv.FaultError})

	var u userResp
	if code := call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u); code != http.StatusCreated || u.ID == "" {
		t.Fatalf("create user: %d %+v", code, u)
	}
	base := "/api/users/" + u.ID

	if code := call(t, ts, "PUT", base+"/skills", `[{"skill_id":91,"level":"expert","years":10}]`, &u); code != http.StatusOK {
		t.Fatalf("set skills: %d", code)
	}
	if code := call(t, ts, "PUT", base+"/goal", `{"kind":"stack","skill_ids":[113]}`, &u); code != http.StatusOK {
		t.Fatalf("set goal: %d", code)
	}
	if len(u.Gaps) != 3 || u.Path == nil || len(u.Path.Steps) != 3 {
		t.Fatalf("after goal: gaps %+v path %+v", u.Gaps, u.Path)
	}

	var progress struct {
		Done int `json:"done"`
		Next struct {
			SkillID int `json:"skill_id"`
		} `json:"next"`
	}
	if code := call(t, ts, "PUT", base+"/path/steps/7/done", "", &progress); code != http.StatusOK || progress.Done != 1 || progress.Next.SkillID != 33 {
		t.Fatalf("mark done: %d %+v", code, progress)
	}

	// Mentor is down: tailoring still answers 200 with the graph path and a notice.
	var path struct {
		Source string `json:"source"`
		Mentor struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
			Notice string `json:"notice"`
		} `json:"mentor"`
	}
	if code := call(t, ts, "POST", base+"/path/tailor", "", &path); code != http.StatusOK {
		t.Fatalf("tailor: %d", code)
	}
	if path.Source != "graph" || path.Mentor.OK || path.Mentor.Reason != "api" || !strings.Contains(path.Mentor.Notice, "HTTP 529") {
		t.Errorf("tailor fallback = %+v", path)
	}

	var ans struct {
		Text   string `json:"text"`
		Source string `json:"source"`
		Notice string `json:"notice"`
	}
	if code := call(t, ts, "POST", base+"/ask", `{"question":"what next?"}`, &ans); code != http.StatusOK || ans.Source != "graph" || !strings.HasPrefix(ans.Text, "Next: Node.js") {
		t.Errorf("ask fallback: %d %+v", code, ans)
	}

	if code := call(t, ts, "DELETE", base+"/gaps/113", "", &u); code != http.StatusOK || u.Path == nil || len(u.Path.Steps) != 0 {
		t.Errorf("remove gap: %d %+v", code, u.Path)
	}
}

func TestAPIErrors(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	var u userResp
	call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u)
	base := "/api/users/" + u.ID

	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"unknown user", "GET", "/api/users/nope", "", http.StatusNotFound},
		{"malformed JSON", "PUT", base + "/goal", `{"kind":`, http.StatusBadRequest},
		{"unknown field", "PUT", base + "/goal", `{"kind":"stack","skills":[1]}`, http.StatusBadRequest},
		{"trailing data", "POST", "/api/users", `{"name":"a"} {"name":"b"}`, http.StatusBadRequest},
		{"invalid level", "PUT", base + "/skills", `[{"skill_id":91,"level":"guru"}]`, http.StatusBadRequest},
		{"unknown role", "PUT", base + "/goal", `{"kind":"role","target":"astronaut"}`, http.StatusBadRequest},
		{"bad skill id", "DELETE", base + "/gaps/abc", "", http.StatusBadRequest},
		{"no path yet", "GET", base + "/path", "", http.StatusNotFound},
		{"empty question", "POST", base + "/ask", `{"question":""}`, http.StatusBadRequest},
		{"wrong method", "DELETE", "/api/skills", "", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(tt.method, ts.URL+tt.path, strings.NewReader(tt.body))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

func TestUIFlow(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := ts.Client()

	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Grace"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)
	if !strings.Contains(userURL, "/u/") {
		t.Fatalf("create redirected to %s", userURL)
	}

	post := func(path string, form url.Values) string {
		t.Helper()
		resp, err := client.PostForm(userURL+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s: %d %s", path, resp.StatusCode, b)
		}
		return string(b)
	}

	post("/skills", url.Values{"skill_id": {"91"}, "level": {"expert"}, "years": {"10"}})
	page := post("/goal", url.Values{"kind": {"role"}, "target": {"go-backend"}})
	for _, want := range []string{"Go backend developer", "Golang", "Prerequisite of", "Tailor with Mentor"} {
		if !strings.Contains(page, want) {
			t.Errorf("user page lacks %q", want)
		}
	}

	page = post("/tailor", nil)
	if !strings.Contains(page, "Fallback:") || !strings.Contains(page, "no ANTHROPIC_API_KEY") {
		t.Error("tailor without a key should show the fallback banner")
	}

	page = post("/goal", url.Values{"kind": {"role"}, "target": {"astronaut"}})
	if !strings.Contains(page, "unknown role") {
		t.Error("invalid goal should come back as a flash message")
	}
}

func TestRequestBoundaries(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	var u userResp
	call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u)
	base := "/api/users/" + u.ID
	call(t, ts, "PUT", base+"/skills", `[{"skill_id":91,"level":"expert","years":10}]`, nil)

	send := func(method, path, contentType, origin, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	tests := []struct {
		name, method, path, ctype, origin, body string
		want                                    int
	}{
		{"stray closing bracket", "PUT", base + "/skills", "", "", `[]]`, http.StatusBadRequest},
		{"second value", "PUT", base + "/skills", "", "", `[] []`, http.StatusBadRequest},
		{"oversized trailing whitespace", "PUT", base + "/skills", "", "", `[]` + strings.Repeat(" ", 70<<10), http.StatusRequestEntityTooLarge},
		{"oversized body", "POST", "/api/users", "", "", `{"name":"` + strings.Repeat("a", 70<<10) + `"}`, http.StatusRequestEntityTooLarge},
		{"cross-origin form post", "POST", "/users", "application/x-www-form-urlencoded", "https://evil.example", "name=Eve", http.StatusForbidden},
		{"same-origin form post", "POST", "/users", "application/x-www-form-urlencoded", ts.URL, "name=Eve", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := send(tt.method, tt.path, tt.ctype, tt.origin, tt.body); got != tt.want {
				t.Errorf("status = %d, want %d", got, tt.want)
			}
		})
	}

	// None of the rejected bodies may have replaced the skills.
	var raw map[string]any
	call(t, ts, "GET", base, "", &raw)
	if skills, _ := raw["skills"].([]any); len(skills) != 1 {
		t.Errorf("skills changed by a rejected request: %v", raw["skills"])
	}
}

func TestUIRejectsBadFormValues(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := ts.Client()
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Grace"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)

	tests := []struct {
		name, path string
		form       url.Values
		want       string
	}{
		{"NaN years", "/skills", url.Values{"skill_id": {"91"}, "level": {"expert"}, "years": {"NaN"}}, "out of range"},
		{"malformed goal skill id", "/goal", url.Values{"kind": {"stack"}, "skill_id": {"52", "garbage"}}, "not a positive integer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := client.PostForm(userURL+tt.path, tt.form)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), tt.want) {
				t.Errorf("status %d, page lacks %q", resp.StatusCode, tt.want)
			}
		})
	}
}
