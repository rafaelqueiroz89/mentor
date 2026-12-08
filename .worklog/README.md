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
| Extensions built, if any | Shown in the demo video: setup wizard and tabbed dashboard; path as a carousel of step cards; curated official docs and a tailored YouTube search per step; on-demand fault injection (`-fault`) to show each LLM failure; a CSS-animated wizard on the home page and while Mentor is thinking; dark mode. Also built: a REST API alongside the UI; strict CSP, Origin check, Host allow-list and loopback default; a pre-commit secret-scan hook with its own test; CI with the race detector; an opt-in live Claude test |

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
- **Commits:** `6e14f14`, `d1ae410`
- **Looking back:** Same choice. The 1.22 patterns covered every route; the only hand-written plumbing is a ~40-line JSON helper.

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
- **Commits:** `6e14f14`, `de80573`
- **Looking back:** Same choice for a demo. With real users I would move to SQLite behind the same interface.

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
- **Commits:** `0351cb4`, `5085f74`
- **Looking back:** Same choice. With more time: per-skill base hours instead of two flat values.

### D4. Official Anthropic Go SDK instead of hand-rolled HTTP

- **When:** day 1
- **Area:** agent feature, dependencies
- **Context:** Mentor calls the Claude Messages API. D1 keeps dependencies minimal.
- **Options considered:** raw `net/http` against `/v1/messages`; the official `anthropic-sdk-go`.
- **Choice:** the official SDK (`claude-opus-5-5`, structured JSON output, low effort, one retry).
- **Why:** typed errors (`*anthropic.Error` with status and request id), retries with backoff and
  a maintained request shape. Trade-off: it is the one non-stdlib dependency and pulls in a few
  transitive modules. The SDK never leaks past `internal/mentor`: callers see only sentinel
  errors, so swapping it for raw HTTP later touches one file.
- **Agent's role:** the agent recommended the SDK and offered raw HTTP as the alternative; I
  approved the SDK.
- **Commits:** `5f613b1`
- **Looking back:** Same choice. Keeping the SDK inside one file made the fake-server tests easy.

### D5. The LLM may only reorder and annotate; everything else falls back

- **When:** day 1
- **Area:** agent feature, failure handling
- **Context:** judges score the agent feature, including when the LLM call fails. The LLM must
  add value (cross-language transfer the graph cannot see) without ever breaking the path.
- **Options considered:** let the LLM generate the path from scratch; let it edit the
  deterministic path freely; constrain it to reorder, re-estimate and annotate the given steps.
- **Choice:** constrained tailoring. The model gets the deterministic path with each step's
  prerequisites and must return exactly the same skills. `mentor.Validate` rejects invented,
  missing or duplicate skills, a skill placed before its prerequisite, hours outside 1-200 and
  overlong text. Every failure maps to one `Reason` (disabled, timeout, canceled, api, invalid),
  and the caller keeps the deterministic path and shows a notice naming the reason. SDK errors
  are logged with status and request id, never shown raw. `MENTOR_FAULT=timeout|error|invalid`
  injects each failure on demand for the demo and tests.
- **Why:** the deterministic path is always correct by construction; the LLM can only make it
  more personal. A validated, narrow contract makes "the LLM was wrong" a normal, testable case.
- **Agent's role:** the agent proposed the contract and the fault injector; tests drive a fake
  Messages API through success, invalid JSON, wrong order, refusal, truncation, HTTP error and
  timeout.
- **Commits:** `5f613b1`, `1cc4c4f`, `5085f74`
- **Looking back:** Same choice. The validator caught a real class of bug in review (order and missing steps); a next step would be letting Mentor propose extra skills as suggestions the user accepts.

### D6. One server-rendered page per user, forms only, API alongside

- **When:** day 1
- **Area:** interface
- **Context:** the demo is a 3-minute screen recording that must show all five capabilities, and
  judges read the Go, not a front-end.
- **Options considered:** a JSON API plus a JS single-page app; `html/template` pages with plain
  forms; API only, demoed with curl.
- **Choice:** both a REST API (`/api/...`, JSON, unknown fields rejected) and an `html/template`
  UI that puts profile, gaps, path, progress and "Ask Mentor" on one page per user. Forms use
  POST-redirect-GET; validation errors come back as a flash banner. The only JavaScript disables
  the Mentor buttons and shows "Mentor is thinking..." while a call runs. Templates and CSS are
  embedded, so the binary is self-contained.
- **Why:** one page keeps the whole story on screen for the video; plain forms are trivially
  testable with `httptest`; the API proves the same use cases are reachable programmatically.
  A Mentor failure is a normal 200 with `path.mentor.ok=false` and a reason, never a 5xx.
  Trade-off: full page reloads, fine for this scale.
- **Agent's role:** the agent built both layers on the same `app.Service` and drove the UI in a
  browser to check the fallback banner before committing.
- **Commits:** `4636930`, `5e803d6`
- **Looking back:** Same choice. With more time: HTMX-style partial updates instead of full reloads.

### D7. Treat the browser as hostile and the UI as part of the product

- **When:** day 1, after a Codex rating of the whole repo (8/10)
- **Area:** HTTP layer, front-end, package boundaries
- **Context:** the first build passed review, but a strict rating found forms that still changed
  state when their body was malformed, no security headers, an Origin check that ignored the
  scheme, inputs without labels, and web handlers reaching through `app` into the planner.
- **Options considered:** leave it (a local demo tool); add a CSRF token and a JS front-end;
  harden the stdlib server and the templates in place.
- **Choice:** harden in place. `web` declares the `Service` interface it consumes; middleware is
  chained explicitly (recover, log, security headers with a CSP that allows no inline code, Host
  allow-list on loopback against DNS rebinding, `Sec-Fetch-Site` and full-origin check, body
  limit). Every UI form goes through one adapter that parses the body before the handler runs.
  Templates gained labels, `aria-pressed` toggles, `<progress>`, shared partials and no inline
  script; CSS gained dark mode, focus styles and a 375px layout. A saved answer is marked stale
  after any change. CI runs `go test -race`.
- **Why:** each item is small in code and closes a real hole or a real usability gap; no new
  dependency. Trade-off: a custom hostname or a TLS proxy needs the Host list adjusted.
- **Agent's role:** Codex rated the repo and listed what kept it from 9/10; Claude implemented
  the changes, checked the UI at 375px in dark mode, and Codex re-rated the result.
- **Commits:** `8ec17bc` (tagged); the work itself is in `a517327`, `c105e5c`, `99279e7`, which predate the entry and carry no trailer (see the note at the end)
- **Looking back:** Should have started with the CSP: it forced the cleaner template structure.

### D8. Gap removals keep their provenance; empty paths say why

- **When:** day 1, after the second Codex rating (8.5/10)
- **Area:** domain logic, HTTP layer
- **Context:** Restore turned a goal requirement into a permanent manual gap, and an empty path
  could not tell "you know everything" from "you removed the rest".
- **Options considered:** keep one gap list with origins; keep `AddedGaps` and `RemovedGaps` but
  give each operation one meaning.
- **Choice:** removing a manual gap only undoes the addition; only a goal requirement is recorded
  as removed; Restore only clears that record. The planner reports which removals actually empty
  the path, and the UI, API and fallback answer use that. UI forms must be URL-encoded (or empty).
- **Why:** keeps the stored data minimal and every operation reversible. Trade-off: none found.
- **Agent's role:** Codex's second rating found the Restore bug and the ambiguous empty path.
  Claude reproduced both in tests first, weighed the two options, and implemented the second.
- **Commits:** `2c012e6`
- **Looking back:** same choice. A test over random add, remove and restore sequences would have
  caught it before the review did.

### D9. A first-use wizard, a tabbed dashboard, and a home page that knows only you

- **When:** day 2, after demoing the 9/10 build to myself
- **Area:** UI, HTTP layer
- **Context:** The one-page dashboard showed every form at once, even after setup was done, and
  the home page listed every profile in the store (duplicates and half-finished ones included).
  It worked, and it passed review, but as a user I found it confusing.
- **Options considered:** client-side tabs in JavaScript; separate pages per section;
  server-side tabs and wizard steps chosen by query parameter, with the same forms.
- **Choice:** server-side. `/u/{id}/setup` is a three-step wizard (skills, goal, path preview with
  Tailor); `/u/{id}?tab=` is a dashboard with four tabs. Forms say where to return in a `next` field
  that is only a key into a fixed table (`returnTo`), never a URL. Tabs and steps are typed string
  constants (`tab`, `setupStep`) with the step choice in a pure, table-tested `pickStep`. A cookie
  remembers this browser's profile, so the home page says "Welcome back" with your progress and
  never lists anyone else; it is a convenience, not a login. The logo was animated with SMIL; D11 replaced it with a plain monochrome mark.
- **Why:** keeps D6 (no JavaScript needed, POST-redirect-GET) and D7 (strict CSP, no open
  redirects) while making the first visit a guided flow. Trade-off: one more round trip per tab.
- **Agent's role:** I steered by using the app, not by reading the code: "too simple", "do not put
  things on screen once I have enrolled", "this does not make sense" (the profile list). Claude
  built each change, clicked through it in a browser in both themes, and added tests. After the
  organisers said idiom is scored, I asked for an idiom pass: Claude replaced string-built URLs
  with `net/url`, stringly-typed tabs with typed constants, template arithmetic (`list`, `inc`)
  with a Go-side stepper model, and mode-string sniffing with an explicit `Options.Live`.
- **Commits:** `8834a25` (tagged); the first UI work is in `61d5865`, `6b136ff`, `d5f139a`, which
  predate the entry and carry no trailer (see the note at the end)
- **Looking back:** I should have used the app as a newcomer before asking for ratings: the
  reviews scored the code well and missed that the first screen made no sense.

### D10. Official links are curated; videos are a search, tailored by Mentor

- **When:** day 2, the evening before the deadline
- **Area:** domain data, LLM integration, UI
- **Context:** A path step said what to learn but not where. I wanted each step to link to official
  material and to videos.
- **Options considered:** let Claude return URLs; curate links by hand; for videos, store
  video links per skill, or link a YouTube search.
- **Choice:** `resources.json` holds hand-curated official links (docs, specs, RFCs) for 84 of the
  100 skills, embedded like `skills.json` and validated at startup (known skill, https, a title).
  Broad topics with no official source (Design, QA, DevOps) get none rather than a guess. Every
  URL was fetched once to check it responds. Videos are a YouTube search, never a video id. When
  Mentor tailors the path it also returns a `video_query` per step, fitted to the learner (for a C#
  developer: "golang for C# developers"); it is validated like the notes (length, no markup).
- **Why:** a model asked for URLs will sometimes invent one, and a dead link on a learning path
  costs trust. A search cannot go dead, and the tailored query is where the LLM adds value.
  Trade-off: links can move; the startup check catches typos, not moved pages.
- **Agent's role:** I asked for "official links" and "suggested YouTube videos"; Claude proposed
  searches instead of video ids, checked all 95 URLs, fixed 10 that had moved, and ran the
  tailoring live (the first live call returned 1 of 11 steps and was correctly discarded).
- **Commits:** `02cb855`
- **Looking back:** same choice. With more time, a scheduled job that re-checks every link, since
  the startup check catches typos but not pages that moved.

### D11. A task-list design instead of a generated-looking one

- **When:** day 2, the evening before the deadline
- **Area:** UI
- **Context:** After the "vibrant" pass, the UI looked machine-made: gradients, purple, emoji,
  pill tabs, a hero section and an animated logo. My verdict was "the design is too AI". The first
  redo (cream paper, serif headings, muted green) was rejected as "too Claude": that palette and
  type are the documented look of Claude's own interface.
- **Options considered:** tone the vibrant theme down; an editorial paper-and-serif look (tried,
  rejected); borrow from non-AI references for task lists: public-service design systems
  (GOV.UK task list) and developer roadmaps (roadmap.sh).
- **Choice:** a hand-written, utilitarian stylesheet, still plain CSS with no build step. White
  page, a black top bar, bold system sans, one blue for links and actions, yellow for keyboard focus
  and for the next step, green only for done. The path is a carousel of step cards (scroll snap, arrow buttons, a numbered strip coloured
  by status, opening at the next step, no visible scrollbars, at my request); each card has a 2px
  checkbox, title, hours, a square status tag (Done, Next, To do) and Mentor's note in a grey panel.
  Buttons are square and solid with a hard bottom edge; inputs have 2px borders. The dashboard has
  a side navigation of five sections (Progress became its own). The fallback is a notice with a
  thick left rule and the reason in one sentence. Dark mode follows `prefers-color-scheme`. The
  animated logos are gone; the hat is inline SVG in the bar.
- **Why:** a learning path is a checklist someone works through over weeks; the task-list pattern
  is proven for exactly that, and high contrast with a visible yellow focus helps keyboard users.
  Trade-off: plainer than a marketing page.
- **Agent's role:** I gave both verdicts and asked Claude to look at similar designs on the web.
  Claude searched, compared the references, rewrote the CSS and templates, kept every label and
  accessibility hook, and checked light, dark and a 375px viewport. Codex's review of the first redo
  flagged faint checkbox borders and dimmed done steps; the final stylesheet has neither.
- **Commits:** `44e0a2c`, `d8b0ed7`, `c4db107`
- **Looking back:** the structure (carousel, status tags, focus handling) survived into D12; only
  the styling changed. Next time I would pick a visual reference before the first redesign.

### D12. Gumroad's look and feel

- **When:** day 2, the evening before the deadline
- **Area:** UI
- **Context:** After D11 I asked for Gumroad's look and feel instead.
- **Options considered:** keep the D11 task-list style; adopt Gumroad's visual language.
- **Choice:** Claude read Gumroad's computed styles and rebuilt the stylesheet on them: off-white
  page (#f4f4f0), white cards with 1px black borders and rounded corners, regular-weight geometric
  sans (Avenir where installed; Gumroad's own font is licensed, so only its fallback stack is used),
  black primary buttons, pink (#ff90e8) and yellow (#ffc900) accents, and the element that lifts
  with a hard 4px black shadow on hover. Layout, carousel, labels and accessibility hooks from D11
  are unchanged; no logo, artwork or copy was taken. Dark mode inverts to black with white rules.
- **Why:** my call on look and feel. Trade-off: the hover lift is motion, so it is off under
  `prefers-reduced-motion`.
- **Agent's role:** I named the reference and asked for its look and feel; Claude read the live
  site's computed styles in a browser, rebuilt the stylesheet, and Codex reviewed it with no
  findings. At my request Claude then added a wizard beside "Welcome back" and as the overlay
  while Mentor is thinking: inline SVG animated in CSS (`c69b8e9`, `2506819`, `c73d352`).
- **Commits:** `e1fe3b1`
- **Looking back:** borrowing a known product's visual language was the quickest way to stop the
  UI looking generated. With more time I would grow a look of its own from it.

## Anything else

- Every meaningful change was reviewed by Claude and Codex independently, then reconciled in a
  consensus round (`/myskills-review`). The two rounds raised 23 items; 22 were fixed in `5085f74`
  and `5e803d6`, the last (a listing of the static folder) in `a517327`; the notable ones were a hook that echoed the secret it blocked, explicit goal
  skills lost when also a prerequisite, and stale LLM answers saved after the path changed.
- Limits: one process and one JSON file; no login (local tool, loopback only); hour estimates
  are coarse by design and the LLM refines them.
- The Claude integration is tested against a fake Messages API (including retries), and was run
  live on 2026-12-07: a senior C# developer's 64h path became 40h, a beginner's 90h, all
  answers valid (see [reviews.md](reviews.md)). Rerun: `MENTOR_LIVE=1 go test -run Live -v ./internal/mentor/`.
- A third pass asked Codex to rate the whole repo out of 10 and list what would raise it; D7 is
  the result. Ratings are in [reviews.md](reviews.md).
- Round 4 (after D9) scored 8.5: it found a shared-variable bug in the new form adapter that the
  race detector could not see without concurrent requests. Fixed with a test that reproduces it;
  see [reviews.md](reviews.md). Round 5 confirmed the fixes: 9/10.
- The brief's 200-line cap on this log was lifted by the organisers on day 2, so D9 is written in
  full rather than trimmed.
- Session log: [sessions/claude-code-main.md](sessions/claude-code-main.md) is the main Claude Code
  session, exported from the tool's `.jsonl` as Markdown. Local paths, usernames, emails,
  account/org/session ids and any key or token are replaced with placeholders, and the file was
  checked against every stored secret before commit. Long tool output is cut; images and the
  model's hidden reasoning are left out.
- Demo video: [docs/demo.mp4](../docs/demo.mp4), 2:09. It was recorded from the real app in headless
  Edge, driven over the DevTools protocol by a throwaway script, with a fresh demo profile (no
  real data). Captions and the pink pointer are an overlay added only for the recording. Live
  Claude for the agent scenes, then `-fault error` for the fallback; waits for Claude are sped up.
- Traceability: D7 and D9 were logged minutes to an hour after their first code commits
  (`a517327`, `c105e5c`, `99279e7`; `61d5865`, `6b136ff`, `d5f139a`), and those commits carry no
  trailer. The history was left as it is rather than rewritten; each entry names those commits.
