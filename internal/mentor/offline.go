package mentor

import (
	"context"
	"fmt"
)

// Offline is the Advisor used when no API key is configured. Every call fails with ErrDisabled,
// which callers turn into the deterministic path plus a notice.
type Offline struct{}

// Tailor always fails with ErrDisabled.
func (Offline) Tailor(context.Context, Request) (Tailoring, error) {
	return Tailoring{}, fmt.Errorf("tailor: %w: ANTHROPIC_API_KEY is not set", ErrDisabled)
}

// Ask always fails with ErrDisabled.
func (Offline) Ask(context.Context, Request, string) (string, error) {
	return "", fmt.Errorf("ask: %w: ANTHROPIC_API_KEY is not set", ErrDisabled)
}

// Fault names a failure mode Faulty can inject.
type Fault string

// Injectable faults, for demos and tests of the fallback path.
const (
	FaultNone    Fault = ""
	FaultTimeout Fault = "timeout" // hang until the caller's deadline
	FaultError   Fault = "error"   // fail like an API outage
	FaultInvalid Fault = "invalid" // answer with output that fails validation
)

// ParseFault validates a fault name.
func ParseFault(s string) (Fault, error) {
	switch f := Fault(s); f {
	case FaultNone, FaultTimeout, FaultError, FaultInvalid:
		return f, nil
	default:
		return "", fmt.Errorf("unknown fault %q: want timeout, error or invalid", s)
	}
}

// Faulty wraps an Advisor and injects a failure, so the fallback can be shown on demand
// (MENTOR_FAULT=timeout) without unplugging the network. With no fault it delegates to Next,
// or behaves like Offline when Next is nil.
type Faulty struct {
	Next  Advisor
	Fault Fault
}

func (f Faulty) next() Advisor {
	if f.Next == nil {
		return Offline{}
	}
	return f.Next
}

// Tailor injects the configured fault, or delegates when there is none.
func (f Faulty) Tailor(ctx context.Context, req Request) (Tailoring, error) {
	switch f.Fault {
	case FaultTimeout:
		<-ctx.Done()
		return Tailoring{}, fmt.Errorf("tailor (injected): %w", ctx.Err())
	case FaultError:
		return Tailoring{}, &Error{Op: "tailor (injected)", Kind: ErrUnavailable, Detail: "HTTP 529"}
	case FaultInvalid:
		// Drop the last step: the kind of mistake validation exists to catch.
		t := Tailoring{Summary: "Injected invalid answer."}
		for _, s := range req.Steps[:max(0, len(req.Steps)-1)] {
			t.Steps = append(t.Steps, TailoredStep{SkillID: s.SkillID, Hours: s.Hours})
		}
		if err := Validate(t, req.Steps); err != nil {
			return Tailoring{}, fmt.Errorf("tailor (injected): %w", err)
		}
		return t, nil
	}
	return f.next().Tailor(ctx, req)
}

// Ask injects the configured fault, or delegates when there is none.
func (f Faulty) Ask(ctx context.Context, req Request, q string) (string, error) {
	switch f.Fault {
	case FaultTimeout:
		<-ctx.Done()
		return "", fmt.Errorf("ask (injected): %w", ctx.Err())
	case FaultError:
		return "", &Error{Op: "ask (injected)", Kind: ErrUnavailable, Detail: "HTTP 529"}
	case FaultInvalid:
		return "", &Error{Op: "ask (injected)", Kind: ErrInvalidOutput, Detail: "empty answer"}
	}
	return f.next().Ask(ctx, req, q)
}
