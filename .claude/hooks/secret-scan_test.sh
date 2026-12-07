#!/usr/bin/env bash
# Regression test for secret-scan.sh: a staged synthetic secret must block the commit, and the
# hook's output must never contain the secret itself. Run: bash .claude/hooks/secret-scan_test.sh
set -u
hook="$(cd "$(dirname "$0")" && pwd)/secret-scan.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cd "$tmp" && git init -q

fake="sk-ant-$(head -c 24 /dev/zero | tr '\0' 'x')SYNTHETIC"
printf 'key = "%s"\n-----BEGIN RSA PRIVATE KEY-----\n' "$fake" > leak.txt
git add leak.txt

out="$(printf '{"tool_input":{"command":"git commit -m x"}}' | CLAUDE_PROJECT_DIR="$tmp" bash "$hook" 2>&1)"
code=$?

fail=0
[ "$code" -eq 2 ] || { echo "FAIL: want exit 2, got $code"; fail=1; }
case "$out" in *SYNTHETIC*|*xxxxxxxxxxxx*) echo "FAIL: output leaks the secret"; fail=1 ;; esac
case "$out" in *"Anthropic API key"*) ;; *) echo "FAIL: key kind not reported"; fail=1 ;; esac
case "$out" in *"private key block"*) ;; *) echo "FAIL: private key not reported"; fail=1 ;; esac

out="$(printf '{"tool_input":{"command":"ls"}}' | CLAUDE_PROJECT_DIR="$tmp" bash "$hook" 2>&1)"
[ $? -eq 0 ] || { echo "FAIL: non-commit command was blocked"; fail=1; }

[ "$fail" -eq 0 ] && echo "PASS: secret-scan blocks without echoing secrets"
exit "$fail"
