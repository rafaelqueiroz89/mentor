#!/usr/bin/env bash
# PreToolUse hook for Bash: before any `git commit`, scan the staged diff for secrets.
# Exit code 2 blocks the tool call and shows stderr to the agent.
input="$(cat)"
case "$input" in
  *"git commit"*) ;;
  *) exit 0 ;;
esac

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

# Patterns: Anthropic/OpenAI style keys, AWS keys, private key blocks, assigned API keys.
pattern='(sk-ant-[A-Za-z0-9_-]{10,}|sk-[A-Za-z0-9]{32,}|AKIA[0-9A-Z]{16}|-----BEGIN [A-Z ]*PRIVATE KEY-----|ANTHROPIC_API_KEY *= *["'"'"']?[A-Za-z0-9_-]{8,})'

hits="$(git diff --cached -U0 | grep -E '^\+' | grep -Ev '^\+\+\+' | grep -En "$pattern")"
if [ -n "$hits" ]; then
  echo "secret-scan: possible secret in staged changes, commit blocked:" >&2
  echo "$hits" | cut -c1-120 >&2
  exit 2
fi

staged_env="$(git diff --cached --name-only | grep -E '(^|/)\.env' )"
if [ -n "$staged_env" ]; then
  echo "secret-scan: .env file staged, commit blocked: $staged_env" >&2
  exit 2
fi
exit 0
