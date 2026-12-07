# Repo ratings by Codex

Codex (`gpt-6-astra`, read-only, high effort) was asked to rate the whole repository as a strict
hackathon judge: seven dimensions out of 10, one overall score, and the changes that would raise it
to 9/10. Claude implemented the changes; Codex rated again. Scores are copied from its answers;
local paths are removed.

## Round 1 (after `409f643`): 8/10

| Dimension | Score |
|---|---:|
| Repository structure and package boundaries | 9 |
| Idiomatic Go and design patterns | 8.5 |
| HTTP layer | 7 |
| LLM integration and failure handling | 8 |
| Front-end | 6.5 |
| Tests | 8 |
| Documentation and process | 8.5 |

What it asked for, and what was done (`a517327`, `c105e5c`, `99279e7`):

| ID | Request | Done |
|---|---|---|
| S1 | Prove the live Claude call | opt-in live test; a live run with a real key is recorded below when available |
| S2 | Reject malformed forms before any change | one form adapter parses first; handlers read `PostForm` only; regression tests |
| S3 | Keep advice truthful | stale answers flagged; an emptied path says the user removed the gaps, with restore |
| S4 | Complete the browser boundary | CSP without inline code, nosniff, frame deny, Host allow-list, full-origin and `Sec-Fetch-Site` checks |
| S5 | Accessibility and narrow screens | labels, `aria-pressed`, `<progress>`, alerts, skip link, focus styles, dark mode, 375px checked |
| S6 | Test the remaining edges | Ask fallback table, SDK retry tests, concurrent use test, shutdown test without sleeps, CI with `-race` |
| S7 | Auditable process evidence | this file and the decision log |
