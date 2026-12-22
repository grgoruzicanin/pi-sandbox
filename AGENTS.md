## Project Status

This project is not yet released, so breaking changes are acceptable. Do not write migration code, add backward compatibility layers, or include migration notes in documentation.

## Git Commit Rules

- Use Conventional Commits when asked to generate a commit message.
- Format: `type: description` (no scope, body, footers, or breaking-change syntax).
- Keep descriptions concise, lowercase, and imperative.
- `style` refers to **code formatting**, not UI styling.
- **Only stage and commit changes when explicitly requested.**
- **Only push to remote when explicitly requested.**
- Use default Git authorship; do not add co-authors or attribution.

### Commit Types

- `build` — Build system or dependencies. Example: `build: upgrade expo`
- `chore` — Maintenance tasks. Example: `chore: update dependencies`
- `ci` — CI configuration or scripts. Example: `ci: add github workflow`
- `docs` — Documentation only. Example: `docs: update readme`
- `feat` — New feature. Example: `feat: add login page`
- `fix` — Bug fix. Example: `fix: handle null response`
- `perf` — Performance improvement. Example: `perf: optimize queries`
- `refactor` — Code restructuring without behavior changes. Example: `refactor: simplify validation`
- `revert` — Revert previous commit. Example: `revert: remove login changes`
- `style` — Code formatting only, not UI styling. Example: `style: format imports`
- `test` — Add or fix tests. Example: `test: add auth tests`