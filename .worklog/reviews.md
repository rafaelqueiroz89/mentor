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

## Round 2 (after `8ec17bc`): 8.5/10

| Dimension | Score |
|---|---:|
| Repository structure and package boundaries | 9 |
| Idiomatic Go and design patterns | 8.5 |
| HTTP layer | 8.5 |
| LLM integration and failure handling | 9 |
| Front-end | 8 |
| Tests | 8.5 |
| Documentation and process | 8.5 |

It found three regressions from round 1 and asked for six changes. D8 was logged first (`7aa96cf`),
then `2c012e6` did:

| ID | Request | Done |
|---|---|---|
| S1 | Refuse non-form bodies on form routes | 415 before any handler runs; tests assert no state change and no Mentor call |
| S2 | Restore must keep gap provenance | remove un-adds manual gaps; restore only clears the removal; goal-change test |
| S3 | Consistent empty paths | planner reports removals that matter; no `<progress max=0>` or Tailor on an empty path |
| S4 | Live evidence | live test uses the app's 20s deadline; still needs a personal key |
| S5 | Audit trail | the raw reviews below |
| S6 | Configured loopback host | `127.0.0.2` etc. accepted, foreign hosts still refused |

Driving the UI in a browser after these changes found one more bug no test had caught:
`Referrer-Policy: no-referrer` makes Chrome send `Origin: null` on same-origin form posts, so every
UI form returned 403. Fixed in `2c012e6` (`same-origin`).

## Raw reviews

The files in [reviews/](reviews/) are the reviewers' own words, with local paths removed. Line
numbers point at the code as it was then.

| File | What |
|---|---|
| `1-core-*.md` | Review of the core packages (Claude, Codex, consensus); fixes in `5085f74` |
| `2-http-*.md` | Review of the HTTP layer and main; fixes in `5e803d6` |
| `3-rating-prompt.md` | The rating prompt used for every round |
| `3-rating-round1.md`, `4-rating-round2.md`, `5-rating-round3.md` | Codex's ratings, rounds 1 to 3 |

## Round 3 (after `6f809d9`): 9/10

| Dimension | Score |
|---|---:|
| Repository structure and package boundaries | 9 |
| Idiomatic Go and design patterns | 8.5 |
| HTTP layer | 9 |
| LLM integration and failure handling | 9 |
| Front-end | 8.5 |
| Tests | 8.5 |
| Documentation and process | 9 |

Codex found no production regression and confirmed every round-2 request done. It flagged that the
live test gave Tailor and Ask one shared 20s deadline; each now gets its own, as in the app. Its
remaining suggestions (keep form input after a validation error, more outcome assertions in the
concurrency test) are listed as follow-ups. Full text: [reviews/5-rating-round3.md](reviews/5-rating-round3.md).

## Live Claude run (2026-12-07)

The opt-in live test and the app were run against the real API (`claude-opus-5-5`) with a real key.

| Learner | Graph path | Tailored | Tailor call | Ask call |
|---|---:|---:|---:|---:|
| Senior C# developer (10y C#, 8y ASP.NET Core), Go + GraphQL | 64h | 40h | 6.7s | 3.7s |
| Beginner (HTML, 6 months), same path | 64h | 90h | 4.1s | 3.4s |
| App, "Go backend developer" role, C# expert + MSSQL | 340h | 184h | 10.5s | ~10s |

Both answers passed `mentor.Validate` with no fallback. The notes were specific to each person:
for the C# developer, "skim syntax, structs, interfaces and packages… spend real time on goroutines,
channels, explicit error returns"; for the beginner, "Go will be your first real programming
language… your HTML background does not transfer much here". The key never appeared in the logs.

## Rating round 4 (2026-12-08): after the wizard, tabs and idiom pass

The organisers said idiom in the chosen stack is scored, so this prompt asked Codex to judge
whether a fluent Go developer would have written the code, looking hardest at the new UI code.
Prompt: [reviews/6-rating-prompt.md](reviews/6-rating-prompt.md).

**Overall: 8.5/10** (down from 9).

| Dimension | Score |
|---|---:|
| Structure and package boundaries | 9 |
| Idiomatic Go | 8 |
| HTTP layer | 8.5 |
| LLM integration and failure handling | 9.5 |
| Front-end | 8.5 |
| Tests | 8.5 |
| Documentation and process | 9 |

The drop came from a real bug in the new code, which Claude confirmed with a failing test.
`form()` assigned the per-request `next` to the variable its closure captured, so a wizard
post changed where later posts on that route redirected, even for other users, and concurrent
posts raced on it. CI's race detector missed it because no test sent concurrent form posts.
The test that two "browsers" were independent also shared one client, because `ts.Client()`
returns the same client on every call.

Fixed after the round (verified by Claude against the code, each with a test):

| ID | Change |
|---|---|
| S1 | The redirect target is a local per request; a test runs the sequence that exposed it and 60 concurrent posts |
| S2 | `newBrowser` gives each test client its own cookie jar; forgetting in one browser is checked not to affect another |
| S3 | One `emptyPath` partial and a Go-side `whyEmpty`: the wizard no longer says "you have every skill" after you removed the gaps |
| S4 | `mentor.Error` carries the user-safe detail; `Detail` uses `errors.AsType` instead of a regex over the message |
| S7 | The access log records the status the client actually got, and sits outside the recoverer so panics are logged as 500 |
| S8 | The reduced-motion logo only changes opacity and colour |

Not done, listed as follow-ups: keep form input after a validation error (S5), an explicit deep
copy instead of a JSON round trip in the store (S6), and a typed reason on `MentorStatus` (the
second half of S4). Codex also noted D9 was logged after its main commits, against the
same-or-earlier rule; history is not rewritten here, so that stands. Full text:
[reviews/6-rating-round4.md](reviews/6-rating-round4.md).

## Rating round 5 (2026-12-08): after the round-4 fixes

Same prompt as round 4, told what was fixed and what was not, and asked to verify each fix and judge
the whole repo again.

**Overall: 9/10.** Idiomatic Go went from 8 to 9, the HTTP layer from 8.5 to 9, tests from 8.5 to 9.

Codex confirmed S1, S2, S3, S7 and S8 fixed, S4 partly fixed as stated, and found no regression from
the fixes. Its remaining suggestions are the open items from round 4 (an explicit deep copy in the
store, keeping form input after a validation error, a typed Mentor reason), a test that pauses a
Tailor call to prove what survives a concurrent edit, and including the agent session logs.
Full text: [reviews/7-rating-round5.md](reviews/7-rating-round5.md).
