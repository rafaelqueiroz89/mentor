# Codex Adversarial Review

Target: branch diff against f3f06c2
Verdict: needs-attention

Do not ship yet: the secret hook exposes credentials, gap analysis can omit explicit requirements, and delayed answers can contradict the current path. The supplied passing checks do not cover these cases.

Findings:
- [high] R1: Secret detection prints the detected credential (.claude/hooks/secret-scan.sh:17-18)
  The hook prints matching diff lines to stderr before blocking the commit. A read-only probe with a synthetic API-key assignment reproduced the complete value in the output. Truncating to 120 characters exposes short credentials completely and longer credentials partially, copying secrets into the agent transcript despite CLAUDE.md's prohibition.
  Recommendation: Report only file locations and detection categories, without matched content. Add a synthetic-secret test asserting that neither stdout nor stderr contains the credential.
- [medium] R2: Prerequisite deduplication suppresses explicit goal skills (internal/plan/gaps.go:57-63)
  An ID becomes seen before its origin-dependent coverage check. For someone who knows TypeScript, goal skills [Next.js, JavaScript] produce only [Node.js, Next.js]: JavaScript is first skipped as a covered prerequisite, then ignored as an explicit requirement. Reversing the goal list includes JavaScript. Thus selection order changes required skills and hour totals; manually adding the skipped ancestor also fails.
  Recommendation: Determine explicit goal/manual requirements before evaluating prerequisite coverage, then deduplicate and order the resulting requirements. Add tests for both goal permutations and explicit ancestor additions.
- [medium] R3: Ask persists answers computed from an obsolete path (internal/app/mentor.go:153-160)
  Ask snapshots the user before the advisor call, builds even its timeout fallback from that snapshot, and unconditionally saves the answer onto the latest user. If SetGoal or SetStepDone completes during the call, the saved answer can recommend a removed or completed step without a stale notice. Unlike Tailor, Ask has no freshness check; existing app tests do not exercise this interleaving.
  Recommendation: Check a revision covering goal, skills, gaps and completion state inside the update lock. Discard stale model output with a notice and generate fallback text from the current user. Add controlled interleaving tests for successful and timed-out calls.

Next steps:
- Fix R1–R3, add the targeted regression tests, and rerun vet and the full test suite.
