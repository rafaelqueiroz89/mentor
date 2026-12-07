# Codex Adversarial Review

Target: branch diff against 5085f74
Verdict: needs-attention

Do not ship yet: unauthenticated network exposure, shutdown truncation, and input-validation gaps remain despite passing tests.

Findings:
- [high] R1: Bind the unauthenticated demo to loopback by default (cmd/mentor/main.go:64)
  The default :8080 listens on all interfaces. Any client that can reach this port can enumerate profiles through GET /api/users, overwrite their skills/goals, and invoke Claude using the server's credentials. Handler() installs no authentication or ownership checks; .claude/launch.json explicitly selects the same exposed address.
  Recommendation: Default to 127.0.0.1:8080 in both main and launch.json. Document the local-only trust model and require authentication/authorization before exposing the service to other machines.
- [medium] R2: Allow in-flight Mentor calls to finish during shutdown (cmd/mentor/main.go:155-158)
  Shutdown allows only 10 seconds, while Mentor calls default to 20 seconds. Start a request with -fault timeout and signal shutdown shortly afterward: Shutdown expires before the fallback is generated, run returns an error, and main exits with active connections. The client loses its response instead of receiving the fallback. Existing main tests never exercise run or shutdown.
  Recommendation: Derive the drain deadline from the configured Mentor timeout plus request-processing headroom, and explicitly close remaining connections on expiry. Add a shutdown integration test with an in-flight timeout fault.
- [medium] R3: Require EOF after decoding the JSON value (internal/web/server.go:157-160)
  Decoder.More checks for another container element; it does not validate end-of-input. It returns false for a trailing ] or } and suppresses reader errors. Consequently, PUT /api/users/{id}/skills with []] succeeds and clears the profile despite malformed JSON. A valid value followed by whitespace beyond maxBody also bypasses rejection when More hides the size-limit error.
  Recommendation: Perform a second Decode and require exactly io.EOF. Reject trailing syntax, additional values, and body-reader errors; test malformed suffixes and oversized trailing whitespace, asserting no state changes.
- [medium] R4: Bound form bodies before parsing them (internal/web/ui.go:75-76)
  The 64 KiB limit applies only to JSON decoding. This FormValue call automatically parses multipart uploads, retaining up to 32 MiB of file content in memory and spilling larger files to temporary disk without a total byte limit. An unauthenticated multipart POST /users therefore consumes substantial resources even though the application accepts no files. Concurrent uploads can exhaust memory or temporary storage.
  Recommendation: Apply MaxBytesReader before parsing every form request, reject unsupported multipart uploads, and handle parsing errors explicitly. Test oversized requests without performing mutations.
- [medium] R5: Reject non-finite experience values (internal/web/ui.go:171-175)
  Posting skill_id=91&level=expert&years=NaN for an existing user passes ParseFloat without error. The domain range check also accepts NaN because both comparisons are false. Store.Save then fails while JSON-encoding the profile, producing an internal-error page instead of the promised validation flash. The JSON API cannot introduce this value; the new form parser opens this failure path.
  Recommendation: Reject math.IsNaN and math.IsInf results as errBadRequest before calling UpsertSkill. Add a form regression test confirming a validation message and unchanged stored data.
- [medium] R6: Correct the documented minimum Go version (README.md:25)
  The README promises Go 1.22+, but go.mod requires Go 1.27.4. Following these instructions with Go 1.22 and GOTOOLCHAIN=local fails before building; automatic toolchain selection instead requires obtaining a newer compiler. Passing tests on Go 1.27 do not establish the advertised compatibility.
  Recommendation: Document Go 1.27.4 as the current minimum and explain automatic toolchain downloading if supported. Advertise an older minimum only after aligning go.mod and testing that version.

Next steps:
- Fix the listener default, shutdown budget, and request-validation boundaries.
- Add focused regression tests for the reported failure paths and correct the README requirement.
