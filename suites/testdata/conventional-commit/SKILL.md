# conventional-commit

When writing a commit message or branch name:

- Use Conventional Commits: `<type>(<scope>)!?: <subject>`.
- Types: feat, fix, refactor, build, ci, chore, docs, style, perf, test.
- Dependency upgrades are `build`, never `chore`.
- Subject: imperative mood, lowercase first letter, no trailing period.
- Breaking changes: `!` after the type or scope, plus a `BREAKING CHANGE:` footer.
- Never add AI attribution trailers (no `Co-authored-by` for an assistant).
