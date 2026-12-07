package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freeAddr returns a loopback address with a port that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// TestShutdownLetsMentorFallbackFinish starts the real server with an injected Mentor timeout,
// begins a tailor request, then shuts down mid-call. The client must still get the fallback.
func TestShutdownLetsMentorFallbackFinish(t *testing.T) {
	addr := freeAddr(t)
	env := map[string]string{
		"MENTOR_ADDR":        addr,
		"MENTOR_DATA":        filepath.Join(t.TempDir(), "m.json"),
		"MENTOR_FAULT":       "timeout",
		"MENTOR_LLM_TIMEOUT": "400ms",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, nil, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()

	base := "http://" + addr
	waitReady(t, base+"/healthz")

	id := postJSON(t, base+"/api/users", `{"name":"Ada"}`)["id"].(string)
	req, _ := http.NewRequest(http.MethodPut, base+"/api/users/"+id+"/goal", strings.NewReader(`{"kind":"stack","skill_ids":[52]}`))
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}

	type result struct {
		path map[string]any
		err  error
	}
	tailored := make(chan result, 1)
	go func() {
		resp, err := http.Post(base+"/api/users/"+id+"/path/tailor", "application/json", nil)
		if err != nil {
			tailored <- result{err: err}
			return
		}
		defer resp.Body.Close()
		var p map[string]any
		err = json.NewDecoder(resp.Body).Decode(&p)
		tailored <- result{p, err}
	}()

	time.Sleep(100 * time.Millisecond) // the tailor call is now waiting on Mentor
	cancel()                           // what SIGINT does

	r := <-tailored
	if r.err != nil {
		t.Fatalf("in-flight request was cut off by shutdown: %v", r.err)
	}
	mentor, _ := r.path["mentor"].(map[string]any)
	if mentor["reason"] != "timeout" {
		t.Errorf("tailor response mentor = %v, want the timeout fallback", mentor)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run() = %v, want nil after a clean shutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not return after shutdown")
	}
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	for range 100 {
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server at %s never became ready", url)
}

func postJSON(t *testing.T, url, body string) map[string]any {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
