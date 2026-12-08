package web_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"testing"

	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
)

// newBrowser returns a client with its own cookie jar. ts.Client() returns the same client on
// every call, so two "browsers" built from it would share one jar.
func newBrowser(t *testing.T, ts interface{ Client() *http.Client }) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: ts.Client().Transport, Jar: jar}
}

// noFollow returns a client that reports redirects instead of following them.
func noFollow(ts interface{ Client() *http.Client }) *http.Client {
	return &http.Client{
		Transport:     ts.Client().Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// TestFormNextIsPerRequest checks that one form's "next" never changes where the next request
// on the same route goes, in sequence or concurrently.
func TestFormNextIsPerRequest(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := noFollow(ts)
	var ids []string
	for _, name := range []string{"Ada", "Grace"} {
		resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {name}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		id := strings.TrimPrefix(strings.SplitN(resp.Header.Get("Location"), "/setup", 2)[0], "/u/")
		ids = append(ids, id)
	}
	setGoal := func(id, next string) string {
		t.Helper()
		form := url.Values{"kind": {"stack"}, "skill_id": {"52"}}
		if next != "" {
			form.Set("next", next)
		}
		resp, err := client.PostForm(ts.URL+"/u/"+id+"/goal", form)
		if err != nil {
			t.Error(err)
			return ""
		}
		resp.Body.Close()
		return resp.Header.Get("Location")
	}

	steps := []struct{ id, next, want string }{
		{ids[0], "setup-review", "/u/" + ids[0] + "/setup?step=review"},
		{ids[0], "", "/u/" + ids[0] + "?tab=path"},
		{ids[1], "", "/u/" + ids[1] + "?tab=path"},
		{ids[1], "https://evil.example", "/u/" + ids[1] + "?tab=path"},
		{ids[0], "gaps", "/u/" + ids[0] + "?tab=gaps"},
		{ids[1], "", "/u/" + ids[1] + "?tab=path"},
	}
	for i, st := range steps {
		if got := setGoal(st.id, st.next); got != st.want {
			t.Errorf("step %d (next=%q): Location %q, want %q", i, st.next, got, st.want)
		}
	}

	// The same route with different destinations at once: each response goes where it asked.
	nexts := []string{"setup-review", "", "gaps", "ask", "", "setup-goal"}
	want := map[string]string{"setup-review": "/setup?step=review", "": "?tab=path", "gaps": "?tab=gaps",
		"ask": "?tab=ask", "setup-goal": "/setup?step=goal"}
	var wg sync.WaitGroup
	for round := range 10 {
		for i, next := range nexts {
			wg.Go(func() {
				id := ids[(round+i)%2]
				if got := setGoal(id, next); got != "/u/"+id+want[next] {
					t.Errorf("concurrent next=%q: Location %q", next, got)
				}
			})
		}
	}
	wg.Wait()
}

// TestWizardEmptyPathSaysWhy checks that the wizard and the dashboard agree on why a path is empty.
func TestWizardEmptyPathSaysWhy(t *testing.T) {
	ts := newServer(t, mentoradv.Offline{})
	client := newBrowser(t, ts)
	resp, err := client.PostForm(ts.URL+"/users", url.Values{"name": {"Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	userURL := profileURL(t, resp)
	for _, step := range []struct {
		path string
		form url.Values
	}{
		{"/goal", url.Values{"kind": {"stack"}, "skill_id": {"52"}}},
		{"/gaps/52/delete", url.Values{}},
	} {
		resp, err := client.PostForm(userURL+step.path, step.form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	for _, page := range []string{"/setup?step=review", "?tab=path"} {
		body := get(t, client, userURL+page)
		if !strings.Contains(body, "you removed the remaining gaps") || strings.Contains(body, "already have every skill") {
			t.Errorf("%s: empty path should say the gaps were removed", page)
		}
	}
}
