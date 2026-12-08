package web_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
)

// profileURL turns the response of POST /users, which lands in the setup wizard, into /u/{id}.
func profileURL(t *testing.T, resp *http.Response) string {
	t.Helper()
	u := *resp.Request.URL
	u.RawQuery = ""
	u.Path = strings.TrimSuffix(u.Path, "/setup")
	if !strings.HasPrefix(u.Path, "/u/") {
		t.Fatalf("create landed on %s", resp.Request.URL)
	}
	return u.String()
}

func get(t *testing.T, client *http.Client, target string) string {
	t.Helper()
	resp, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d", target, resp.StatusCode)
	}
	return string(b)
}

func TestWizardFirstUse(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := ts.Client()
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if got := resp.Request.URL.RequestURI(); !strings.HasSuffix(got, "/setup?step=skills") {
		t.Fatalf("new profile landed on %s, want the skills step", got)
	}
	if !strings.Contains(string(b), "what do you") || !strings.Contains(string(b), `aria-current="step"`) {
		t.Error("skills step not rendered")
	}
	userURL := profileURL(t, resp)

	// Without a goal the dashboard sends you back to the wizard.
	if page := get(t, client, userURL); !strings.Contains(page, "Step 3 of 4") && !strings.Contains(page, "Step 2 of 4") {
		t.Error("dashboard without a goal should redirect to the wizard")
	}

	post := func(path string, form url.Values) (string, string) {
		t.Helper()
		resp, err := client.PostForm(userURL+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.Request.URL.RequestURI(), string(b)
	}
	where, page := post("/skills", url.Values{"skill_id": {"91"}, "level": {"expert"}, "years": {"10"}, "next": {"setup-skills"}})
	if !strings.HasSuffix(where, "/setup?step=skills") || !strings.Contains(page, "Next: pick a goal") {
		t.Errorf("adding a skill in the wizard returned to %s", where)
	}
	if page := get(t, client, userURL+"/setup?step=goal"); !strings.Contains(page, "Step 3 of 4") || !strings.Contains(page, "Aim for this role") {
		t.Error("goal step not rendered")
	}
	where, page = post("/goal", url.Values{"kind": {"role"}, "target": {"go-backend"}, "next": {"setup-review"}})
	if !strings.HasSuffix(where, "/setup?step=review") || !strings.Contains(page, "Step 4 of 4") || !strings.Contains(page, "Open my dashboard") {
		t.Errorf("picking a goal in the wizard returned to %s", where)
	}

	// With a goal the dashboard opens on the path tab.
	page = get(t, client, userURL)
	if !strings.Contains(page, `class="tab active" href="/u/`) || !strings.Contains(page, "Tailor with Mentor") {
		t.Error("dashboard should open on the path tab")
	}
}

func TestDashboardTabs(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := ts.Client()
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)
	resp, err = client.PostForm(userURL+"/goal", url.Values{"kind": {"stack"}, "skill_id": {"52"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	tests := []struct{ tab, want, absent string }{
		{"path", `<ol class="steps">`, `id="question"`},
		{"gaps", "Gap analysis", `<ol class="steps">`},
		{"profile", "Skills you know", "Gap analysis"},
		{"ask", `id="question"`, "Skills you know"},
		{"nonsense", `<ol class="steps">`, "Gap analysis"},
	}
	for _, tt := range tests {
		t.Run(tt.tab, func(t *testing.T) {
			page := get(t, client, userURL+"?tab="+tt.tab)
			if !strings.Contains(page, tt.want) || strings.Contains(page, tt.absent) {
				t.Errorf("tab %s: want %q and no %q", tt.tab, tt.want, tt.absent)
			}
		})
	}
}

// TestFormNextIsWhitelisted checks that "next" only picks a known page, never an arbitrary URL.
func TestFormNextIsWhitelisted(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := ts.Client()
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)
	for _, next := range []string{"https://evil.example", "//evil.example", "/admin", ""} {
		resp, err := client.PostForm(userURL+"/goal", url.Values{"kind": {"stack"}, "skill_id": {"52"}, "next": {next}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Request.URL.Host != strings.TrimPrefix(ts.URL, "http://") || resp.Request.URL.Query().Get("tab") != "path" {
			t.Errorf("next=%q landed on %s, want the path tab", next, resp.Request.URL)
		}
	}
}

// TestHomeRemembersOnlyYou checks that the home page greets this browser's profile and never
// lists other people's.
func TestHomeRemembersOnlyYou(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	// Someone else, in another browser.
	other := newBrowser(t, ts)
	resp, err := other.PostForm(ts.URL+"/users", url.Values{"name": {"Linus"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	me := newBrowser(t, ts)
	if page := get(t, me, ts.URL+"/"); !strings.Contains(page, "Start my path") || strings.Contains(page, "Linus") {
		t.Error("a new visitor should see the sign-up form and nobody else's profile")
	}
	resp, err = me.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)

	page := get(t, me, ts.URL+"/")
	for _, want := range []string{"Welcome back, Ada.", `class="wizard"`, `class="thinking" hidden`, "Finish setup", `href="` + strings.TrimPrefix(userURL, ts.URL) + `"`} {
		if !strings.Contains(page, want) {
			t.Errorf("returning home page lacks %q", want)
		}
	}
	for _, bad := range []string{"Linus", "Start my path"} {
		if strings.Contains(page, bad) {
			t.Errorf("returning home page shows %q", bad)
		}
	}

	resp, err = me.PostForm(userURL+"/goal", url.Values{"kind": {"stack"}, "skill_id": {"52"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if page := get(t, me, ts.URL+"/"); !strings.Contains(page, "Continue my path") || !strings.Contains(page, "Next up:") {
		t.Error("home page should show progress once there is a path")
	}

	// "Not you?" forgets the profile; it is still there under its own URL.
	resp, err = me.PostForm(ts.URL+"/forget", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Start my path") || strings.Contains(string(b), "Ada") {
		t.Error("after forgetting, the home page should offer a new profile")
	}
	if page := get(t, me, userURL); !strings.Contains(page, "Ada") {
		t.Error("forgetting must not delete the profile")
	}
	if page := get(t, other, ts.URL+"/"); !strings.Contains(page, "Welcome back") || !strings.Contains(page, "Linus") {
		t.Error("forgetting in one browser must not affect another")
	}
}

// TestHomeForgetsUnknownProfile checks that a cookie naming a missing profile is dropped.
func TestHomeForgetsUnknownProfile(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	req, _ := http.NewRequest("GET", ts.URL+"/", nil)
	req.AddCookie(&http.Cookie{Name: "mymentor_profile", Value: "doesnotexist"})
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Start my path") {
		t.Errorf("status %d; want the sign-up page", resp.StatusCode)
	}
	var cleared bool
	for _, c := range resp.Cookies() {
		cleared = cleared || (c.Name == "mymentor_profile" && c.MaxAge < 0)
	}
	if !cleared {
		t.Error("stale profile cookie was not cleared")
	}
}

// TestPathStepsLinkToMaterial checks each step offers official docs and a YouTube search.
func TestPathStepsLinkToMaterial(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := newBrowser(t, ts)
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)
	resp, err = client.PostForm(userURL+"/goal", url.Values{"kind": {"stack"}, "skill_id": {"52"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	page := get(t, client, userURL+"?tab=path")
	for _, want := range []string{
		`href="https://go.dev/tour/" target="_blank" rel="noopener noreferrer"`,
		"A Tour of Go",
		`href="https://www.youtube.com/results?search_query=Golang&#43;tutorial"`,
		"Find videos",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("path tab lacks %q", want)
		}
	}
}
