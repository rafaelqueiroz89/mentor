# Mentor: agent instructions

Mentor is a Go service (REST API + server-rendered UI) that turns a skill profile and a goal
into a learning path, with a Claude-powered "Mentor" that tailors the path and answers
questions. Built for the Proxify "Go beyond your stack" hackathon; the brief is `CHALLENGE.md`.

## Rules

- Go 1.22+ idioms only: stdlib `net/http` routing patterns, `context` on every I/O call,
  `log/slog`, errors wrapped with `%w`, small packages under `internal/`, table-driven tests.
- Dependencies: stdlib plus the official `anthropic-sdk-go`. Ask before adding anything else.
- Keep pure logic (`internal/plan`, `internal/skills`) free of I/O so it stays easy to test.
- The LLM is optional. Every Mentor call has a deterministic fallback and a user-visible notice.
  Never let an LLM failure surface as a 500.
- Secrets: read `ANTHROPIC_API_KEY` from the environment only. Never write keys to code,
  fixtures, logs, stored data or docs. The pre-commit hook in `.claude/hooks/` scans staged diffs.
- Before each commit: `gofmt -l .` is empty, `go vet ./...` and `go test ./...` pass.
- Git: small commits pushed to `main`; never squash, rebase or force-push. Tag commits that carry
  out a logged decision with a `Decision: Dn` trailer and log the decision in `.worklog/README.md`
  in the same or an earlier commit. The organisers lifted the 200-line cap; keep entries concise anyway. No AI attribution trailers.

## Layout

```
cmd/mentor            main: config, wiring, graceful shutdown
skills.go             embeds skills.json (the skill graph)
internal/skills       graph: lookup, ancestors via parent_id, siblings, children
internal/profile      domain types (User, Goal, Path, Step)
internal/plan         gap analysis, path building, estimates, recompute (pure)
internal/store        JSON file store with atomic writes
internal/mentor       Advisor interface, Claude implementation, fault injection
internal/app          use cases: orchestrates store, plan and Mentor with fallback
internal/web          REST handlers and html/template UI
```

## Commands

```
go run ./cmd/mentor          # http://localhost:8080
go test ./...
go vet ./...
```
