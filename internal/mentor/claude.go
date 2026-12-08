package mentor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultModel is the Claude model Mentor uses unless configured otherwise.
const DefaultModel = "claude-opus-5-5"

const tailorSystem = `You are Mentor, a senior engineer who coaches developers moving into a new stack.
You receive the learner's known skills (with level and years) and a learning path computed from a
skill graph. The graph only knows parent/child links, so it misses transfer between languages and
ecosystems (for example C# to Go, Java to Kotlin, SQL Server to PostgreSQL).

Tailor the path:
- Return every step exactly once, using the same skill_id values. Do not add or remove skills.
- Keep prerequisites first: every skill_id in a step's "prerequisites" must come before that step.
- Within that rule, reorder for momentum: quick wins and foundations first.
- Adjust hours (1-200) to this learner. Cut hours where they already know an equivalent concept
  from another language or tool, and say which one.
- note: one or two short sentences, written to the learner. Say what to skip or skim because they
  already know it, and what is genuinely new for them. No markdown.
- video_query: a YouTube search of 3 to 8 plain words for videos on what is new for this learner
  in this step, for example "goroutines and channels for C# developers". No quotes or URLs.
- summary: two or three sentences on the overall plan for this person. No markdown.`

const askSystem = `You are Mentor, a senior engineer coaching a developer through the learning path
below. Answer the learner's question in at most 120 words, in plain text without markdown
headings. Ground the answer in their known skills, their goal and their progress on the path.
When they ask what to do next, name the next unfinished step and a concrete first exercise.
If the question is not about learning or their career, steer back to the path in one sentence.`

// tailorSchema constrains the model's JSON output for Tailor.
var tailorSchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"required":             []string{"summary", "steps"},
	"properties": map[string]any{
		"summary": map[string]any{"type": "string"},
		"steps": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"skill_id", "hours", "note", "video_query"},
				"properties": map[string]any{
					"skill_id":    map[string]any{"type": "integer"},
					"hours":       map[string]any{"type": "integer"},
					"note":        map[string]any{"type": "string"},
					"video_query": map[string]any{"type": "string"},
				},
			},
		},
	},
}

// Claude is an Advisor backed by the Claude Messages API.
type Claude struct {
	client anthropic.Client
	model  string
	log    *slog.Logger
}

// NewClaude returns an Advisor that calls Claude with the given API key. Extra options are
// passed to the SDK client (tests use them to point at a fake server). The SDK retries once;
// the caller's context deadline bounds the total time, retries included.
func NewClaude(apiKey, model string, log *slog.Logger, opts ...option.RequestOption) *Claude {
	if model == "" {
		model = DefaultModel
	}
	base := []option.RequestOption{option.WithAPIKey(apiKey), option.WithMaxRetries(1)}
	return &Claude{
		client: anthropic.NewClient(append(base, opts...)...),
		model:  model,
		log:    log,
	}
}

// Tailor asks Claude to reorder and annotate the path, and validates the answer.
func (c *Claude) Tailor(ctx context.Context, req Request) (Tailoring, error) {
	input, err := json.Marshal(req)
	if err != nil {
		return Tailoring{}, fmt.Errorf("encode tailor request: %w", err)
	}
	text, err := c.call(ctx, "tailor", tailorSystem, string(input), 8000, anthropic.OutputConfigParam{
		Effort: anthropic.OutputConfigEffortLow,
		Format: anthropic.JSONOutputFormatParam{Schema: tailorSchema},
	})
	if err != nil {
		return Tailoring{}, err
	}
	var t Tailoring
	if err := json.Unmarshal([]byte(text), &t); err != nil {
		return Tailoring{}, &Error{Kind: ErrInvalidOutput, Detail: "not the expected JSON", Cause: err}
	}
	if err := Validate(t, req.Steps); err != nil {
		return Tailoring{}, err
	}
	return t, nil
}

// Ask answers a free-form question about the learner's path.
func (c *Claude) Ask(ctx context.Context, req Request, question string) (string, error) {
	input, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("encode ask request: %w", err)
	}
	prompt := "Learner context (JSON):\n" + string(input) + "\n\nQuestion: " + question
	text, err := c.call(ctx, "ask", askSystem, prompt, 4000, anthropic.OutputConfigParam{
		Effort: anthropic.OutputConfigEffortLow,
	})
	if err != nil {
		return "", err
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > MaxAnswerLen {
		return "", invalidf("answer is empty or longer than %d chars", MaxAnswerLen)
	}
	return text, nil
}

// call runs one Messages request and returns the concatenated text. It turns every failure into
// one of the package's sentinel errors or a context error, logging the raw cause, so callers
// never see SDK types and nothing from the request (or the key) reaches the UI.
func (c *Claude) call(ctx context.Context, op, system, user string, maxTokens int64, out anthropic.OutputConfigParam) (string, error) {
	msg, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        c.model,
		MaxTokens:    maxTokens,
		System:       []anthropic.TextBlockParam{{Text: system}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(user))},
		OutputConfig: out,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("claude %s: %w", op, ctxErr)
		}
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			c.log.Warn("claude API error", "op", op, "status", apiErr.StatusCode, "request_id", apiErr.RequestID)
			return "", &Error{Op: "claude " + op, Kind: ErrUnavailable, Detail: fmt.Sprintf("HTTP %d", apiErr.StatusCode)}
		}
		c.log.Warn("claude transport error", "op", op, "err", err)
		return "", &Error{Op: "claude " + op, Kind: ErrUnavailable, Detail: "network error"}
	}

	c.log.Info("claude call", "op", op, "model", c.model, "stop_reason", msg.StopReason,
		"input_tokens", msg.Usage.InputTokens, "output_tokens", msg.Usage.OutputTokens)
	switch msg.StopReason {
	case anthropic.StopReasonRefusal:
		return "", &Error{Op: "claude " + op, Kind: ErrInvalidOutput, Detail: "the model declined"}
	case anthropic.StopReasonMaxTokens:
		return "", &Error{Op: "claude " + op, Kind: ErrInvalidOutput, Detail: "answer was cut off"}
	}
	var b strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	return b.String(), nil
}
