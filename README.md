# MyMentor

[![ci](https://github.com/rafaelqueiroz89/mentor/actions/workflows/ci.yml/badge.svg)](https://github.com/rafaelqueiroz89/mentor/actions/workflows/ci.yml)

Learning paths for developers moving into a new stack. Built in **Go** (standard library
net/http routing, Go 1.27) for the Proxify "Go beyond your stack" hackathon. The brief is in
[CHALLENGE.md](CHALLENGE.md); the decisions behind the build are in [.worklog/README.md](.worklog/README.md).

You tell Mentor what you know (skills, levels, years) and where you want to go (a role, a stack
or a project). It finds the gaps in the skill graph, orders them into a path with time estimates,
tracks your progress, and uses Claude to tailor the path to you: what you can skim because you
already know it from another language, and what is really new. When the LLM is missing, slow,
down or wrong, Mentor keeps working on the deterministic path and says why.

## Demo video

[docs/demo.mp4](docs/demo.mp4) (2:09, no audio) is a screen recording of the running app with a
made-up profile. Captions name each capability as it appears: the skill profile and goal, gap
analysis (removing and adding a gap), the learning path, progress and the recompute after a
change, and Mentor tailoring the path and answering a question with live Claude. The app is then
restarted with `-fault error` to show the fallback when the Claude call fails. Long waits for
Claude are sped up.

## The five capabilities

| Capability | Where |
|---|---|
| Skill profile: skills, level, years, goal | Setup wizard, "Profile & goal" tab; `PUT /api/users/{id}/skills`, `PUT /api/users/{id}/goal` |
| Gap analysis from `skills.json` (`parent_id`), add/remove skills | "Gaps" tab; `GET/POST /api/users/{id}/gaps`, `DELETE /api/users/{id}/gaps/{skillID}`, `POST .../gaps/{skillID}/restore` |
| Learning path with time estimates, the reason for each, official docs and a YouTube search per step | "Learning path" tab; `GET /api/users/{id}/path` |
| Progress: mark done, what's next, recompute on change | step checkboxes, "Path recomputed because..." line; `PUT/DELETE .../path/steps/{skillID}/done`, `GET .../next` |
| Agent feature: Mentor (Claude) tailors the path and answers questions | "Tailor with Mentor" (wizard and path tab), "Ask Mentor" tab; `POST .../path/tailor`, `POST .../ask` |

## Run it locally

Requirements: Go 1.27 or newer (`go.mod` says 1.27.4; an older `go` with the default
`GOTOOLCHAIN=auto` downloads it). No database, no other services.

```powershell
git clone https://github.com/rafaelqueiroz89/mentor.git
cd mentor
$env:ANTHROPIC_API_KEY = "<your key>"   # optional: without it Mentor runs offline
go run ./cmd/mentor
```

On macOS or Linux: `export ANTHROPIC_API_KEY=...` then `go run ./cmd/mentor`.

Open <http://127.0.0.1:8080>, create a profile, add a few skills, pick a goal, then press
**Tailor with Mentor**. Data is saved to `data/mentor.json` (git-ignored).

### Configuration

Every flag has an environment variable; flags win.

| Flag | Environment | Default | Meaning |
|---|---|---|---|
| `-addr` | `MENTOR_ADDR` | `127.0.0.1:8080` | listen address (loopback: see below) |
| `-data` | `MENTOR_DATA` | `data/mentor.json` | data file |
| `-model` | `MENTOR_MODEL` | `claude-opus-5-5` | Claude model |
| `-timeout` | `MENTOR_LLM_TIMEOUT` | `20s` | deadline for one Mentor call, retries included |
| `-fault` | `MENTOR_FAULT` | (none) | inject a Mentor failure: `timeout`, `error` or `invalid` |
| | `ANTHROPIC_API_KEY` | (none) | Claude API key, read from the environment only |

### Seeing the fallback

Mentor never turns an LLM problem into an error page. Each case keeps the graph-based path and
shows a banner naming the reason (the API returns the same in `path.mentor`):

```powershell
Remove-Item Env:ANTHROPIC_API_KEY; go run ./cmd/mentor   # disabled: no key
go run ./cmd/mentor -timeout 1ms                          # timeout (with a key set)
go run ./cmd/mentor -fault error                          # API outage (HTTP 529)
go run ./cmd/mentor -fault invalid                        # answer fails validation
```

What Claude is allowed to do is narrow on purpose: reorder the given steps (prerequisites must
stay first), re-estimate hours (1-200) and add a short note. Missing, invented or duplicated
skills, a broken order or oversized text are rejected and the deterministic path is kept. "Ask
Mentor" falls back to an answer built from your path (next step, progress, what follows).

## API examples

```bash
curl -s -X POST localhost:8080/api/users -d '{"name":"Ada"}'          # -> {"id":"...", ...}
ID=<id from above>
curl -s -X PUT localhost:8080/api/users/$ID/skills \
  -d '[{"skill_id":91,"level":"expert","years":10},{"skill_id":68,"level":"advanced","years":8}]'
curl -s -X PUT localhost:8080/api/users/$ID/goal -d '{"kind":"role","target":"go-backend"}'
curl -s localhost:8080/api/users/$ID/gaps
curl -s -X POST localhost:8080/api/users/$ID/path/tailor               # Mentor, or fallback + reason
curl -s -X PUT localhost:8080/api/users/$ID/path/steps/52/done         # Golang done
curl -s localhost:8080/api/users/$ID/next
curl -s -X POST localhost:8080/api/users/$ID/ask -d '{"question":"What can I skip?"}'
```

Goals: `{"kind":"role","target":"<key>"}` (keys from `GET /api/roles`),
`{"kind":"stack","skill_ids":[52]}` or `{"kind":"project","target":"CLI tool","skill_ids":[52,377]}`.
Skill ids come from `GET /api/skills`. Errors are JSON `{"error":"..."}` with status 400, 404 or 413. Removing a gap the goal requires
records it in `excluded_gaps`; restoring brings it back as a goal requirement, not a manual one.

## Tests

```powershell
go vet ./...
go test ./...
go test -race ./...                       # needs cgo; CI runs it on every push
bash .claude/hooks/secret-scan_test.sh   # the pre-commit secret hook never echoes secrets
```

Table-driven tests cover the graph, gap rules, estimates, recompute, the JSON store (including
rollback on a failed write), Mentor's validation, a fake Claude server (success, invalid JSON,
wrong order, refusal, truncation, HTTP error, timeout, one retry), every fallback reason for both
Tailor and Ask, edits racing Mentor calls, concurrent use without lost updates, graceful shutdown
with a Mentor call in flight, and the HTTP API, UI and browser protections through `httptest`.
CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs gofmt, vet, the race detector and
the hook test.

A live test calls the real API (it costs a few cents and is skipped by default):

```powershell
$env:MENTOR_LIVE = "1"; go test -run Live -v ./internal/mentor/
```

It tailors the same path for a senior C# developer and a beginner and logs both, so you can see
the personalisation.

## How it is built

```
cmd/mentor            flags + env, wiring, graceful shutdown
skills.go             embeds skills.json
internal/skills       graph: lookup, ancestors via parent_id, siblings, children
internal/profile      domain types (User, Goal, Path, Step)
internal/plan         gap analysis, path order, estimates, recompute (pure functions)
internal/store        JSON file store: mutex, temp file + rename
internal/mentor       Advisor interface, Claude client (official Go SDK), validation, fault injection
internal/app          use cases; calls Mentor with a deadline and falls back
internal/web          REST API + html/template UI; declares the Service interface it consumes
.github/workflows     CI: gofmt, vet, go test -race
```

The home page lists nobody: a cookie remembers the profile this browser created or opened,
so it says "Welcome back" with your progress and a Continue button ("Not you?" forgets it).
The cookie is a convenience, not a login; the profile URL is still the key.
A new profile goes through a three-step setup wizard (skills, goal, path preview) at
`/u/{id}/setup`; once it has a goal, `/u/{id}` is a dashboard with five sections in a side index (`?tab=path`,
`gaps`, `profile`, `progress`, `ask`). Forms say where to return with a `next` field that is looked up in
a fixed table, so it can never redirect off the site.

The UI is plain HTML forms (POST, redirect, GET) and works without JavaScript; one small script
only shows "Mentor is thinking..." during a call. Every control has a label, step toggles expose
`aria-pressed`, progress is a `<progress>` element, and the CSS supports dark mode and phones.

Only one dependency outside the standard library: `github.com/anthropics/anthropic-sdk-go`.
Logs go to stderr through `log/slog`. API keys are never logged or stored.

## Agent setup

Built with Claude Code. The agent configuration is committed: [CLAUDE.md](CLAUDE.md) (project
rules), [.claude/settings.json](.claude/settings.json) (permissions, a gofmt hook after edits and a
pre-commit secret scan in [.claude/hooks](.claude/hooks)). Every meaningful change was reviewed by
Claude and Codex independently before pushing; see the decision log.

## Trust model

Mentor is a local, single-user tool: there is no login. It listens on `127.0.0.1` by default so
only this machine can reach it, and then answers only `localhost`, `127.0.0.1` and `::1` as Host
(DNS rebinding). It refuses state-changing requests from another site (`Sec-Fetch-Site` and the
full `Origin`), caps request bodies at 64 KiB, and sends a Content-Security-Policy that allows no
inline script, plus `nosniff`, `X-Frame-Options: DENY` and `Referrer-Policy: same-origin`. Put
authentication in front of it before exposing it on a network.
