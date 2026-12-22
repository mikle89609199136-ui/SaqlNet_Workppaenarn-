# CraneApp — Codex instructions

## Before making changes

- Work from the repository root and inspect `git status --short --branch`, the current branch, and recent history. Preserve existing user changes.
- Read `README.md`, `docs/development-rules.md`, and the task-relevant documentation before editing.
- Confirm the current code and configuration. Historical context, audits, and prior conversation notes are not proof of current behavior or production state.
- Start working branches from `dev`. Keep `master` for reviewed, tested release code. Do not create pull requests unless asked.
- First describe the finding and proposed change for discussion. Avoid unrelated refactors.

## Scope and safeguards

- Frontend work is in scope. Do not modify Go or Rust backend code, migrations, production infrastructure, or live data without explicit owner approval.
- Never commit secrets, credentials, private keys, environment files, user data, or private project context.
- Do not change repository visibility, permissions, deployment settings, domains, or external services without explicit approval.
- Do not make security or E2EE claims without current code and test evidence.

## Validation

- Use the exact commands documented in `docs/development-rules.md` and the relevant package files.
- Test the changed behavior in the UI when the environment permits.
- Report commands run, results, and any checks that could not be completed. Review the final diff for unrelated files and sensitive data.
