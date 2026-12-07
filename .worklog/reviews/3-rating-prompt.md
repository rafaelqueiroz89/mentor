You are a strict senior Go reviewer judging a hackathon entry. Do not modify any file.

Repository: the current directory (Go 1.27 module github.com/rafaelqueiroz89/mentor). Read CHALLENGE.md (the brief),
CLAUDE.md (the rules), README.md, .worklog/README.md, and all code under cmd/, internal/, skills.go, plus the
frontend in internal/web/templates and internal/web/static.

The product: a REST API plus a server-rendered html/template UI that turns a skill profile and a goal into a
learning path, with a Claude-powered "Mentor" that tailors the path and answers questions, with a deterministic
fallback when the LLM is off, times out or errors.

Facts you cannot check yourself (verified outside your sandbox and true): `gofmt -l .` is empty, `go vet ./...` is
clean, `go test ./...` passes in all 8 packages. A live Claude call has not yet been run with a real key.

Rate the project out of 10 on each dimension, with one or two sentences of evidence (file:line) each:
1. Repository structure and package boundaries (Go project layout, dependency direction, cohesion).
2. Idiomatic Go and design patterns (interfaces at the consumer, small interfaces, constructors/options,
   error handling with %w and sentinels, context use, concurrency safety, slog).
3. HTTP layer (routing, middleware, status codes, validation, security headers, timeouts).
4. LLM integration and failure handling (fallback, validation of model output, timeouts, observability).
5. Frontend (template structure and reuse, accessibility, semantic HTML, CSS organisation, progressive enhancement,
   no-JS behaviour, responsive layout).
6. Tests (coverage of the important paths, table-driven style, determinism, test helpers).
7. Documentation and process (README, decision log, commit history readability, agent configuration).

Then give ONE overall score out of 10 (not an average: how a demanding judge would score it).

Finally list, ordered by impact on the score, the concrete changes that would bring the overall score to 9/10 or
higher. For each: ID (S1, S2, ...), file(s), what to change, and why it raises the score. Be specific; skip
cosmetic nitpicks that would not move a judge. Mark anything that would be a behaviour change risk.

End with a single line exactly: OVERALL: <n>/10
