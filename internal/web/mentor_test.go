package web_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
)

// echoAdvisor tailors by keeping the order and halving every estimate, and answers a fixed text.
type echoAdvisor struct{}

func (echoAdvisor) Tailor(_ context.Context, req mentoradv.Request) (mentoradv.Tailoring, error) {
	t := mentoradv.Tailoring{Summary: "Lean on your C# background."}
	for _, st := range req.Steps {
		t.Steps = append(t.Steps, mentoradv.TailoredStep{SkillID: st.SkillID, Hours: max(1, st.Hours/2), Note: "Skim the basics of " + st.Name})
	}
	return t, nil
}

func (echoAdvisor) Ask(context.Context, mentoradv.Request, string) (string, error) {
	return "Start with JavaScript.", nil
}

func TestTailorAndAskSucceedOverHTTP(t *testing.T) {
	ts := newServer(t, echoAdvisor{})
	var u userResp
	call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u)
	base := "/api/users/" + u.ID
	call(t, ts, "PUT", base+"/goal", `{"kind":"stack","skill_ids":[113]}`, nil)

	var path struct {
		Source  string `json:"source"`
		Summary string `json:"summary"`
		Steps   []struct {
			Hours      int    `json:"hours"`
			MentorNote string `json:"mentor_note"`
		} `json:"steps"`
		Mentor struct {
			OK bool `json:"ok"`
		} `json:"mentor"`
	}
	if code := call(t, ts, "POST", base+"/path/tailor", "", &path); code != http.StatusOK {
		t.Fatalf("tailor: %d", code)
	}
	if path.Source != "mentor" || !path.Mentor.OK || path.Summary == "" || len(path.Steps) != 3 || path.Steps[0].MentorNote == "" {
		t.Fatalf("tailored path = %+v", path)
	}

	var ans struct {
		Text, Source string
	}
	if code := call(t, ts, "POST", base+"/ask", `{"question":"where do I start?"}`, &ans); code != http.StatusOK || ans.Source != "mentor" || ans.Text != "Start with JavaScript." {
		t.Fatalf("ask: %d %+v", code, ans)
	}
}

// TestUIMarksAnswerStale checks that an answer given before a change is flagged on the page.
func TestUIMarksAnswerStale(t *testing.T) {
	ts := newServer(t, echoAdvisor{})
	client := ts.Client()
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	userURL := profileURL(t, resp)
	resp.Body.Close()

	post := func(path string, form url.Values) string {
		t.Helper()
		resp, err := client.PostForm(userURL+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	post("/goal", url.Values{"kind": {"stack"}, "skill_id": {"113"}})
	page := post("/ask", url.Values{"question": {"where do I start?"}})
	if !strings.Contains(page, "Answered by Mentor") || strings.Contains(page, "changed after this answer") {
		t.Fatal("fresh answer should not be marked stale")
	}
	post("/steps/7/toggle", url.Values{"done": {"true"}})
	page = get(t, client, userURL+"?tab=ask")
	if !strings.Contains(page, "changed after this answer") {
		t.Error("answer given before marking a step done should be marked stale")
	}
}
