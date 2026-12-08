package web_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/web"
)

func TestSecurityHeaders(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	for _, path := range []string{"/", "/api/skills", "/static/style.css"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		h := resp.Header
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") {
			t.Errorf("%s: CSP = %q", path, csp)
		}
		for name, want := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "same-origin"} {
			if got := h.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", path, name, got, want)
			}
		}
	}
}

func TestPagesHaveNoInlineScriptOrStyle(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := ts.Client()
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	userURL := profileURL(t, resp)
	resp.Body.Close()
	if resp, err = client.PostForm(userURL+"/goal", url.Values{"kind": {"stack"}, "skill_id": {"113"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	page := string(b) + get(t, client, userURL+"?tab=ask") + get(t, client, userURL+"/setup?step=goal")
	// The CSP blocks inline code, so any of these would silently break the page.
	for _, bad := range []string{"<script>", "style=", "onclick=", "onsubmit="} {
		if strings.Contains(page, bad) {
			t.Errorf("user page contains %q, which the CSP blocks", bad)
		}
	}
	for _, want := range []string{`<progress id="progress"`, `aria-pressed="false"`, `<label for="question"`} {
		if !strings.Contains(page, want) {
			t.Errorf("user page lacks %q", want)
		}
	}
}

func TestStaticHasNoDirectoryListing(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	for path, want := range map[string]int{"/static/": http.StatusNotFound, "/static/app.js": http.StatusOK} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s = %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestBrowserBoundary(t *testing.T) {
	ts := newServerWith(t, mentoradv.Offline{}, web.Options{Mode: "test", Hosts: web.LoopbackHosts})
	self := ts.URL // http://127.0.0.1:port

	tests := []struct {
		name    string
		host    string
		headers map[string]string
		want    int
	}{
		{"same origin", "", map[string]string{"Origin": self, "Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"no browser headers (curl)", "", nil, http.StatusOK},
		{"typed URL", "", map[string]string{"Sec-Fetch-Site": "none"}, http.StatusOK},
		{"localhost alias", "localhost" + ts.URL[strings.LastIndex(ts.URL, ":"):], nil, http.StatusOK},
		{"cross-site fetch", "", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"same-site subdomain", "", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"foreign origin", "", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"scheme mismatch", "", map[string]string{"Origin": strings.Replace(self, "http:", "https:", 1)}, http.StatusForbidden},
		{"null origin", "", map[string]string{"Origin": "null"}, http.StatusForbidden},
		{"DNS rebinding host", "evil.example", nil, http.StatusMisdirectedRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(context.Background(), "POST", ts.URL+"/users", strings.NewReader("name=Eve"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			if tt.host != "" {
				req.Host = tt.host
			}
			resp, err := http.DefaultTransport.RoundTrip(req) // no redirects: we want the first status
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			got := resp.StatusCode
			if got == http.StatusSeeOther {
				got = http.StatusOK
			}
			if got != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

// TestMalformedFormsChangeNothing posts forms that must be rejected before any state changes.
func TestMalformedFormsChangeNothing(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	var u userResp
	call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u)
	call(t, ts, "PUT", "/api/users/"+u.ID+"/goal", `{"kind":"stack","skill_ids":[113]}`, nil)
	toggle := ts.URL + "/u/" + u.ID + "/steps/7/toggle"

	tests := []struct {
		name, url, body string
		want            int // status after following the redirect
		flash           string
	}{
		{"bad escape in body", toggle, "done=true&bad=%ZZ", http.StatusOK, "malformed body"},
		{"value only in query string", toggle + "?done=true", "", http.StatusOK, "done must be true or false"},
		{"not a boolean", toggle, "done=yes", http.StatusOK, "done must be true or false"},
		{"oversized form", toggle, "done=true&pad=" + strings.Repeat("a", 70<<10), http.StatusRequestEntityTooLarge, "too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := ts.Client().Post(tt.url, "application/x-www-form-urlencoded", strings.NewReader(tt.body))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != tt.want || !strings.Contains(string(b), tt.flash) {
				t.Errorf("status %d, body lacks %q: %.200s", resp.StatusCode, tt.flash, b)
			}
		})
	}

	call(t, ts, "GET", "/api/users/"+u.ID, "", &u)
	for _, st := range u.Path.Steps {
		if st.Done {
			t.Errorf("a rejected form marked step %d done", st.SkillID)
		}
	}
}

// countingAdvisor counts Mentor calls, to prove a rejected request never reached the advisor.
type countingAdvisor struct{ calls *atomic.Int32 }

func (c countingAdvisor) Tailor(ctx context.Context, req mentoradv.Request) (mentoradv.Tailoring, error) {
	c.calls.Add(1)
	return echoAdvisor{}.Tailor(ctx, req)
}

func (c countingAdvisor) Ask(ctx context.Context, req mentoradv.Request, q string) (string, error) {
	c.calls.Add(1)
	return "ok", nil
}

// TestFormsRejectOtherContentTypes covers routes whose input is only the URL: ParseForm ignores
// non-form bodies, so the content type itself must be checked before anything runs.
func TestFormsRejectOtherContentTypes(t *testing.T) {
	var calls atomic.Int32
	ts := newServer(t, countingAdvisor{&calls})
	var u userResp
	call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u)
	call(t, ts, "PUT", "/api/users/"+u.ID+"/skills", `[{"skill_id":91,"level":"expert","years":10}]`, nil)
	call(t, ts, "PUT", "/api/users/"+u.ID+"/goal", `{"kind":"stack","skill_ids":[113]}`, &u)
	var before struct{ Revision int }
	call(t, ts, "GET", "/api/users/"+u.ID, "", &before)

	base := ts.URL + "/u/" + u.ID
	tests := []struct{ name, path, ctype, body string }{
		{"multipart skill delete", "/skills/91/delete", "multipart/form-data; boundary=x", "--x--"},
		{"text gap delete", "/gaps/7/delete", "text/plain", "anything"},
		{"JSON tailor", "/tailor", "application/json", "{}"},
		{"body without type", "/tailor", "", "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("POST", base+tt.path, strings.NewReader(tt.body))
			req.Header.Del("Content-Type")
			if tt.ctype != "" {
				req.Header.Set("Content-Type", tt.ctype)
			}
			resp, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnsupportedMediaType {
				t.Errorf("status = %d, want 415", resp.StatusCode)
			}
		})
	}

	var after struct{ Revision int }
	call(t, ts, "GET", "/api/users/"+u.ID, "", &after)
	if after.Revision != before.Revision || calls.Load() != 0 {
		t.Errorf("rejected requests changed state: revision %d -> %d, Mentor calls %d", before.Revision, after.Revision, calls.Load())
	}

	// An empty POST (a form with no fields, as some clients send it) is still fine.
	resp, err := http.Post(base+"/tailor", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || calls.Load() != 1 {
		t.Errorf("empty POST: status %d, Mentor calls %d", resp.StatusCode, calls.Load())
	}
}

func TestEmptyPathPage(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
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
	post("/goal", url.Values{"kind": {"stack"}, "skill_id": {"52"}})
	page := post("/gaps/52/delete", url.Values{})
	for _, want := range []string{"you removed the remaining gaps", "Golang (restore)"} {
		if !strings.Contains(page, want) {
			t.Errorf("emptied path page lacks %q", want)
		}
	}
	for _, bad := range []string{"<progress", "Tailor with Mentor", "already have every skill"} {
		if strings.Contains(page, bad) {
			t.Errorf("emptied path page shows %q", bad)
		}
	}
	if path := get(t, client, userURL+"?tab=path"); !strings.Contains(path, "Your path is empty because you removed the remaining gaps") || strings.Contains(path, "Tailor with Mentor") {
		t.Error("emptied path tab should explain why it is empty")
	}
	post("/gaps/52/restore", url.Values{})
	page = get(t, client, userURL+"?tab=path")
	if !strings.Contains(page, "<progress") || strings.Contains(get(t, client, userURL+"?tab=gaps"), "(restore)") {
		t.Error("restore did not bring the step back")
	}
}

func TestAPIRestoreGap(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	var u struct {
		ID       string `json:"id"`
		Excluded []int  `json:"excluded_gaps"`
		Gaps     []struct {
			SkillID int `json:"skill_id"`
		} `json:"gaps"`
	}
	call(t, ts, "POST", "/api/users", `{"name":"Ada"}`, &u)
	base := "/api/users/" + u.ID
	call(t, ts, "PUT", base+"/goal", `{"kind":"stack","skill_ids":[52]}`, &u)
	if code := call(t, ts, "DELETE", base+"/gaps/52", "", &u); code != http.StatusOK || len(u.Gaps) != 0 || len(u.Excluded) != 1 {
		t.Fatalf("remove: %d %+v", code, u)
	}
	if code := call(t, ts, "POST", base+"/gaps/52/restore", "", &u); code != http.StatusOK || len(u.Gaps) != 1 || len(u.Excluded) != 0 {
		t.Fatalf("restore: %d %+v", code, u)
	}
	if code := call(t, ts, "POST", base+"/gaps/52/restore", "", nil); code != http.StatusNotFound {
		t.Errorf("restoring twice: %d, want 404", code)
	}
}
