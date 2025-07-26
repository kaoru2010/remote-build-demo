# Claude AI Assistant Rules

## Language Preference

- Always respond in Japanese (日本語で回答してください)

## Git Command Preferences

- When running git diff commands, always use `git --no-pager diff` instead of `git diff` to prevent the pager from causing input waiting and blocking terminal output
- Apply `--no-pager` flag to other git commands that typically use a pager: `git log`, `git show`, etc.
- When demonstrating git commit with here documents, use the format:
  ```bash
  git commit -F - <<'COMMIT'
  commit message here
  COMMIT
  ```
- Prefer specific file paths over `git add .` to avoid accidentally committing unrelated files
- Always show `git status` first, then use explicit file paths: `git add file1.go file2.go dir/file3.go`

## Directory Navigation Rules

- When changing directories for command execution, use subshells to avoid affecting subsequent commands: `(cd target/dir && command)`
- Alternatively, use absolute paths when possible to avoid directory changes
- Before directory changes, optionally show current location with `pwd` for clarity
- Avoid using `&` (background execution) mixed with `cd` commands as it can cause unexpected behavior
- When multiple commands require different directories, prefer explicit directory specification over multiple `cd` commands

## Development Workflow

- Run auto-formatting (`pnpm format:all`) before committing
- Split commits into logical, single-responsibility units
- Use conventional commit message format (feat:, fix:, docs:, style:, etc.)
