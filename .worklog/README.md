# Work log

Decisions that shaped Mentor and why. Each decision ID appears as a `Decision: Dn` trailer on the
commits that carry it out (`git log --grep="Decision: D3" --oneline`).

## About your build

| | |
|---|---|
| Stack you built in | Go 1.27 (home stack: C# / .NET, distance: medium) |
| Interface (API, CLI, UI, other) | REST API + server-rendered web UI (`html/template`) |
| Coding agent(s) and model(s) | Claude Code (Claude Opus 5.5); Codex as independent reviewer via `/myskills-review` |
| LLM used in the agent feature | Claude API, `claude-opus-5-5`, via the official Go SDK |
| Extensions built, if any | |

## Decisions

### D1. Stdlib-first Go with small internal packages

- **When:** day 1
- **Area:** architecture
- **Context:** judges score how idiomatic the Go is; I come from ASP.NET where a framework and DI
  container would be the default.
- **Options considered:** a router/framework (chi, gin, echo) with layered "services"; stdlib
  `net/http` with Go 1.22 method+path patterns and plain constructor wiring.
- **Choice:** stdlib only (`net/http`, `html/template`, `log/slog`, `encoding/json`, `embed`),
  one package per concern under `internal/`, pure logic (`skills`, `plan`) separate from I/O.
- **Why:** 1.22 routing covers everything a router gave me; fewer dependencies to review; pure
  packages make table-driven tests trivial. Trade-off: a bit more hand-written JSON plumbing.
- **Agent's role:** I asked for a plan first and approved the package layout before any code.
- **Commits:**
- **Looking back:**

### D2. JSON file storage behind a small interface

- **When:** day 1
- **Area:** data
- **Context:** profiles, goals and paths must persist across restarts; single user per profile,
  low write volume, demo on one machine.
- **Options considered:** SQLite via a pure-Go driver (modernc.org/sqlite); in-memory only; one
  JSON file with atomic writes.
- **Choice:** one JSON file (`data/mentor.json`), guarded by a mutex, written to a temp file and
  renamed. The app layer depends on a `Store` interface it defines itself.
- **Why:** zero dependencies, the file is readable on screen during the demo, and the data is a
  handful of documents with no queries. The pure-Go SQLite driver is a large dependency tree for
  no gain here. Trade-off: whole-file rewrites and one process only, fine at this scale; the
  interface keeps a SQLite swap local to one package.
- **Agent's role:** the agent weighed both in its plan and recommended JSON; I approved the plan.
- **Commits:**
- **Looking back:**

### D3. Deterministic gaps and estimates from the graph alone

- **When:** day 1
- **Area:** domain logic
- **Context:** the path must work with no LLM at all (it is the fallback), and the graph only has
  `parent_id`, no prerequisites or effort data.
- **Options considered:** let the LLM decide gaps and hours; a hand-written prerequisite table;
  derive everything from `parent_id` with a few explicit rules.
- **Choice:** goal skills plus their ancestors (root first) are the requirements. A skill is known
  at intermediate or above; a prerequisite also counts as known when the user knows a descendant
  (TypeScript covers JavaScript). Hours: 40h for a root, 24h for a child, then the single best
  transfer discount (known sibling x0.6 or x0.5 with 3+ years, known parent x0.75, known child
  x0.5) and x0.5 for a skill already started. Every step carries a sentence explaining its hours.
  Recompute keeps done steps that are still on the path and records added/removed/kept.
- **Why:** explainable and testable rules beat clever ones for a fallback. One discount at a time
  keeps the "why" readable. Trade-off: the graph cannot see cross-language transfer (C# to Go),
  which is exactly the gap the LLM fills (D5).
- **Agent's role:** the agent drafted the rules and the per-step explanation text so the
  demo can show why an estimate is low; I approved them as part of the plan.
- **Commits:**
- **Looking back:**
