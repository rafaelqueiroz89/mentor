package mentor_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/rafaelqueiroz89/mentor/internal/mentor"
	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// path is JavaScript -> Node.js -> Next.js, with graph prerequisites.
var path = []mentor.PathStep{
	{SkillID: 7, Name: "JavaScript", Hours: 40},
	{SkillID: 33, Name: "Node.js", Hours: 24, Prerequisites: []int{7}},
	{SkillID: 113, Name: "Next.js", Hours: 24, Prerequisites: []int{33, 7}},
}

func tailoring(ids ...int) mentor.Tailoring {
	t := mentor.Tailoring{Summary: "ok"}
	for _, id := range ids {
		t.Steps = append(t.Steps, mentor.TailoredStep{SkillID: id, Hours: 10, Note: "note"})
	}
	return t
}

func TestValidate(t *testing.T) {
	tooLong := tailoring(7, 33, 113)
	tooLong.Steps[0].Note = strings.Repeat("x", mentor.MaxNoteLen+1)
	badHours := tailoring(7, 33, 113)
	badHours.Steps[1].Hours = 0
	longVideo := tailoring(7, 33, 113)
	longVideo.Steps[0].VideoQuery = strings.Repeat("go ", mentor.MaxVideoQuery)
	markupVideo := tailoring(7, 33, 113)
	markupVideo.Steps[2].VideoQuery = "<script>next.js</script>"

	tests := []struct {
		name    string
		in      mentor.Tailoring
		wantErr string
	}{
		{"valid", tailoring(7, 33, 113), ""},
		{"missing step", tailoring(7, 33), "got 2 steps"},
		{"invented skill", tailoring(7, 33, 999), "not on the path"},
		{"duplicate", tailoring(7, 33, 33), "listed twice"},
		{"prerequisite after child", tailoring(33, 7, 113), "Node.js placed before its prerequisite JavaScript"},
		{"zero hours", badHours, "hours"},
		{"long note", tooLong, "too long"},
		{"long video query", longVideo, "video query"},
		{"markup in video query", markupVideo, "not plain text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mentor.Validate(tt.in, path)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, mentor.ErrInvalidOutput) || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() = %v, want ErrInvalidOutput mentioning %q", err, tt.wantErr)
			}
		})
	}
}

func TestApplyKeepsDoneStateAndReorders(t *testing.T) {
	steps := []profile.Step{
		{SkillID: 1, Name: "a", Hours: 10, Done: true, Reason: "r1"},
		{SkillID: 2, Name: "b", Hours: 20},
	}
	got := mentor.Apply(mentor.Tailoring{Steps: []mentor.TailoredStep{
		{SkillID: 2, Hours: 5, Note: " skim it ", VideoQuery: " goroutines for C# developers "},
		{SkillID: 1, Hours: 8},
	}}, steps)
	if len(got) != 2 || got[0].SkillID != 2 || got[0].Hours != 5 || got[0].MentorNote != "skim it" || got[0].VideoQuery != "goroutines for C# developers" {
		t.Fatalf("Apply() first step = %+v", got[0])
	}
	if !got[1].Done || got[1].Reason != "r1" {
		t.Errorf("Apply() lost done state or reason: %+v", got[1])
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		err  error
		want mentor.Reason
	}{
		{fmt.Errorf("x: %w", mentor.ErrDisabled), mentor.ReasonDisabled},
		{fmt.Errorf("x: %w", context.DeadlineExceeded), mentor.ReasonTimeout},
		{fmt.Errorf("x: %w", context.Canceled), mentor.ReasonCanceled},
		{fmt.Errorf("x: %w", mentor.ErrInvalidOutput), mentor.ReasonInvalid},
		{fmt.Errorf("x: %w", mentor.ErrUnavailable), mentor.ReasonAPI},
		{errors.New("anything else"), mentor.ReasonAPI},
	}
	for _, tt := range tests {
		if got := mentor.Classify(tt.err); got != tt.want {
			t.Errorf("Classify(%v) = %s, want %s", tt.err, got, tt.want)
		}
	}
}

// fakeClaude serves the Messages API with a canned reply and records the last request body.
type fakeClaude struct {
	status    int
	failFirst int // answer the first failFirst calls with 529 overloaded
	text      string
	stop      string
	delay     time.Duration
	calls     int
	lastBody  map[string]any
	lastAuth  string
}

func (f *fakeClaude) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls++
	f.lastAuth = r.Header.Get("Authorization")
	body, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(body, &f.lastBody)
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After-Ms", "1") // keep SDK retries fast in tests
	if f.calls <= f.failFirst {
		w.WriteHeader(529)
		fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`)
		return
	}
	if f.status != 0 && f.status != http.StatusOK {
		w.WriteHeader(f.status)
		fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`)
		return
	}
	stop := f.stop
	if stop == "" {
		stop = "end_turn"
	}
	resp := map[string]any{
		"id": "msg_test", "type": "message", "role": "assistant", "model": mentor.DefaultModel,
		"content":     []map[string]any{{"type": "text", "text": f.text}},
		"stop_reason": stop,
		"usage":       map[string]any{"input_tokens": 10, "output_tokens": 20},
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func newClaude(t *testing.T, f *fakeClaude) *mentor.Claude {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return mentor.NewClaude("test-key", "", log, option.WithBaseURL(srv.URL))
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestClaudeTailor(t *testing.T) {
	req := mentor.Request{UserName: "Ada", Goal: "Next.js", Steps: path}
	tests := []struct {
		name       string
		fake       fakeClaude
		timeout    time.Duration
		wantReason mentor.Reason // empty means success
	}{
		{name: "valid answer", fake: fakeClaude{text: mustJSON(t, tailoring(7, 33, 113))}},
		{name: "not JSON", fake: fakeClaude{text: "Sure! Here is your plan..."}, wantReason: mentor.ReasonInvalid},
		{name: "fails validation", fake: fakeClaude{text: mustJSON(t, tailoring(113, 33, 7))}, wantReason: mentor.ReasonInvalid},
		{name: "refusal", fake: fakeClaude{stop: "refusal"}, wantReason: mentor.ReasonInvalid},
		{name: "truncated", fake: fakeClaude{stop: "max_tokens", text: `{"summary":`}, wantReason: mentor.ReasonInvalid},
		{name: "client error", fake: fakeClaude{status: http.StatusBadRequest}, wantReason: mentor.ReasonAPI},
		{name: "slow server", fake: fakeClaude{delay: 2 * time.Second}, timeout: 100 * time.Millisecond, wantReason: mentor.ReasonTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.fake
			c := newClaude(t, &f)
			ctx := context.Background()
			if tt.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tt.timeout)
				defer cancel()
			}
			got, err := c.Tailor(ctx, req)
			if tt.wantReason == "" {
				if err != nil {
					t.Fatalf("Tailor() error = %v", err)
				}
				if len(got.Steps) != 3 || got.Summary != "ok" {
					t.Errorf("Tailor() = %+v", got)
				}
				return
			}
			if err == nil {
				t.Fatalf("Tailor() = %+v, want error with reason %s", got, tt.wantReason)
			}
			if r := mentor.Classify(err); r != tt.wantReason {
				t.Errorf("Classify(%v) = %s, want %s", err, r, tt.wantReason)
			}
		})
	}
}

func TestClaudeSendsModelSchemaAndKey(t *testing.T) {
	f := fakeClaude{text: mustJSON(t, tailoring(7, 33, 113))}
	c := newClaude(t, &f)
	if _, err := c.Tailor(context.Background(), mentor.Request{Steps: path}); err != nil {
		t.Fatal(err)
	}
	if f.lastBody["model"] != mentor.DefaultModel {
		t.Errorf("model = %v, want %s", f.lastBody["model"], mentor.DefaultModel)
	}
	oc, _ := f.lastBody["output_config"].(map[string]any)
	format, _ := oc["format"].(map[string]any)
	if format["type"] != "json_schema" || oc["effort"] != "low" {
		t.Errorf("output_config = %v, want json_schema format and low effort", oc)
	}
	if f.lastAuth != "Bearer test-key" {
		t.Errorf("Authorization header = %q", f.lastAuth)
	}
}

func TestClaudeAsk(t *testing.T) {
	f := fakeClaude{text: "  Start with Node.js: build a tiny HTTP server.  "}
	c := newClaude(t, &f)
	got, err := c.Ask(context.Background(), mentor.Request{Steps: path}, "what next?")
	if err != nil || got != "Start with Node.js: build a tiny HTTP server." {
		t.Fatalf("Ask() = %q, %v", got, err)
	}

	empty := fakeClaude{text: "   "}
	if _, err := newClaude(t, &empty).Ask(context.Background(), mentor.Request{}, "q"); mentor.Classify(err) != mentor.ReasonInvalid {
		t.Errorf("empty answer error = %v, want invalid", err)
	}
}

func TestOfflineAndFaulty(t *testing.T) {
	ctx := context.Background()
	req := mentor.Request{Steps: path}
	if _, err := (mentor.Offline{}).Tailor(ctx, req); mentor.Classify(err) != mentor.ReasonDisabled {
		t.Errorf("Offline.Tailor error = %v, want disabled", err)
	}

	tests := []struct {
		fault mentor.Fault
		want  mentor.Reason
	}{
		{mentor.FaultTimeout, mentor.ReasonTimeout},
		{mentor.FaultError, mentor.ReasonAPI},
		{mentor.FaultInvalid, mentor.ReasonInvalid},
	}
	for _, tt := range tests {
		t.Run(string(tt.fault), func(t *testing.T) {
			f := mentor.Faulty{Next: mentor.Offline{}, Fault: tt.fault}
			ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
			if _, err := f.Tailor(ctx, req); mentor.Classify(err) != tt.want {
				t.Errorf("Tailor error = %v, want %s", err, tt.want)
			}
			if _, err := f.Ask(ctx, req, "q"); mentor.Classify(err) != tt.want {
				t.Errorf("Ask error = %v, want %s", err, tt.want)
			}
		})
	}
	if _, err := mentor.ParseFault("explode"); err == nil {
		t.Error("ParseFault(explode) succeeded")
	}
}

func TestFaultyWithoutNextActsOffline(t *testing.T) {
	_, err := mentor.Faulty{}.Tailor(context.Background(), mentor.Request{})
	if mentor.Classify(err) != mentor.ReasonDisabled {
		t.Errorf("Faulty{} error = %v, want disabled", err)
	}
}

// TestClaudeRetriesOnce checks the client's retry budget: one retry rescues a single overloaded
// answer, and a second failure is reported as an API error instead of retrying forever.
func TestClaudeRetriesOnce(t *testing.T) {
	req := mentor.Request{Steps: path}
	tests := []struct {
		name       string
		failFirst  int
		wantCalls  int
		wantReason mentor.Reason // empty means success
	}{
		{"one overload then success", 1, 2, ""},
		{"overloaded twice", 5, 2, mentor.ReasonAPI},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fakeClaude{text: mustJSON(t, tailoring(7, 33, 113)), failFirst: tt.failFirst}
			_, err := newClaude(t, &f).Tailor(context.Background(), req)
			if got := mentor.Classify(err); err != nil && got != tt.wantReason || err == nil && tt.wantReason != "" {
				t.Errorf("Tailor() error = %v, want reason %q", err, tt.wantReason)
			}
			if f.calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", f.calls, tt.wantCalls)
			}
		})
	}

	f := fakeClaude{failFirst: 5}
	if _, err := newClaude(t, &f).Ask(context.Background(), req, "q"); mentor.Classify(err) != mentor.ReasonAPI || !strings.Contains(mentor.Detail(err), "529") {
		t.Errorf("Ask() on overload error = %v, want an API error naming HTTP 529", err)
	}
}

func TestErrorCarriesDetail(t *testing.T) {
	cause := errors.New("connection reset")
	tests := []struct {
		name       string
		err        error
		kind       error
		reason     mentor.Reason
		detail     string
		causeFound bool
	}{
		{"api status", fmt.Errorf("tailor: %w", &mentor.Error{Op: "claude tailor", Kind: mentor.ErrUnavailable, Detail: "HTTP 529"}),
			mentor.ErrUnavailable, mentor.ReasonAPI, "HTTP 529", false},
		{"invalid with cause", &mentor.Error{Kind: mentor.ErrInvalidOutput, Detail: "not the expected JSON", Cause: cause},
			mentor.ErrInvalidOutput, mentor.ReasonInvalid, "not the expected JSON", true},
		{"plain sentinel has no detail", fmt.Errorf("x: %w", mentor.ErrDisabled), mentor.ErrDisabled, mentor.ReasonDisabled, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !errors.Is(tt.err, tt.kind) || mentor.Classify(tt.err) != tt.reason || mentor.Detail(tt.err) != tt.detail {
				t.Errorf("Is=%v Classify=%q Detail=%q", errors.Is(tt.err, tt.kind), mentor.Classify(tt.err), mentor.Detail(tt.err))
			}
			if errors.Is(tt.err, cause) != tt.causeFound {
				t.Errorf("errors.Is(cause) = %v", !tt.causeFound)
			}
		})
	}
}
