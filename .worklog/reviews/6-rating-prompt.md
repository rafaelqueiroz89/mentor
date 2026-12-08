You are a strict senior Go reviewer judging a hackathon entry. Do not modify any file.

Repository: the current directory (Go 1.27 module github.com/rafaelqueiroz89/mentor). Read CHALLENGE.md (the brief),
CLAUDE.md (the rules), README.md, .worklog/README.md, and all code under cmd/, internal/, skills.go, plus the
frontend in internal/web/templates and internal/web/static.

How the organisers score (from the brief and their Slack answer): the five capabilities must work; then they score
HOW IDIOMATIC THE CODE IS in the chosen stack (Go), how well the agent feature works including when an LLM call
fails, and how the author worked with the coding agent (the work log). The author's home stack is not Go; the
question is whether a fluent Go developer would have written this code.

Facts you cannot check yourself (verified outside your sandbox and true): `gofmt -l .` is empty, `go vet ./...` is
clean, `go test ./...` passes in all packages, and GitHub Actions (gofmt, vet, `go test -race -count=1 ./...`, hook
test) is green on 8834a25 (HEAD). The UI was driven in a real browser after the latest changes (wizard, tabs, home
page, light and dark). A live Claude run was done on 2026-12-07 and again on 2026-12-08 (tailor through the wizard).

Rate out of 10 on each dimension, with one or two sentences of evidence (file:line) each:
1. Repository structure and package boundaries.
2. Idiomatic Go: naming, types (typed constants vs strings), zero values, interfaces at the consumer, small
   interfaces, constructors and options, errors (%w, sentinels, errors.Is/As), context, concurrency safety, slog,
   standard library first (net/url, net/http patterns), no clever code, comments in godoc style.
3. HTTP layer (routing, middleware, status codes, validation, security headers, timeouts, redirects, cookies).
4. LLM integration and failure handling.
5. Frontend (template structure, logic kept out of templates, accessibility, CSS, no-JS behaviour, responsive).
6. Tests (table-driven, helpers with t.Helper, determinism, coverage of the important paths).
7. Documentation and process (README, decision log quality, commit history, how the agent was steered).

Then ONE overall score out of 10 (how a demanding judge would score it, not an average).

Then list, ordered by impact, the concrete changes that would raise the IDIOMATIC GO score and the overall score.
For each: ID (S1, S2, ...), file:line, what to change, why a fluent Go reviewer would want it. Skip cosmetic nitpicks.
Mark anything that risks a behaviour change.

Context: round 3 scored 9/10 (see .worklog/reviews.md and .worklog/reviews/). Since then (git log 00411fb..HEAD): a
visual redesign, a first-use wizard and tabbed dashboard (D9), an animated SVG logo, a home page that remembers only
your own profile via a cookie, and an idiom pass in internal/web (typed tab/setupStep, net/url redirects, pure
pickStep, Options.Live). Look hardest at internal/web/ui.go, server.go, templates/, and wizard_test.go, since that
code is newest.

End with a single line exactly: OVERALL: <n>/10
