#!/usr/bin/env bash
# PreToolUse hook for Bash: before any `git commit`, scan the staged diff for secrets.
# Exit code 2 blocks the tool call and shows stderr to the agent. It reports only the file
# and the kind of secret, never the matched text, so a blocked secret does not end up in the
# agent transcript or logs.
input="$(cat)"
case "$input" in
  *"git commit"*) ;;
  *) exit 0 ;;
esac

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

kinds=(
  'Anthropic API key|sk-ant-[A-Za-z0-9_-]{10,}'
  'OpenAI-style API key|sk-[A-Za-z0-9]{32,}'
  'AWS access key|AKIA[0-9A-Z]{16}'
  'private key block|-----BEGIN [A-Z ]*PRIVATE KEY-----'
  'ANTHROPIC_API_KEY assignment|ANTHROPIC_API_KEY *[:=] *["'"'"']?[A-Za-z0-9_-]{8,}'
)

found=0
while IFS= read -r file; do
  added="$(git diff --cached -U0 -- "$file" | grep -E '^\+' | grep -Ev '^\+\+\+')"
  for entry in "${kinds[@]}"; do
    if printf '%s\n' "$added" | grep -Eq -e "${entry#*|}"; then
      echo "secret-scan: possible ${entry%%|*} in staged changes to $file" >&2
      found=1
    fi
  done
done < <(git diff --cached --name-only --diff-filter=ACMR)

if git diff --cached --name-only | grep -Eq '(^|/)\.env'; then
  echo "secret-scan: a .env file is staged" >&2
  found=1
fi

if [ "$found" -ne 0 ]; then
  echo "secret-scan: commit blocked. Unstage the secret and read keys from the environment." >&2
  exit 2
fi
exit 0
