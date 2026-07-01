# Shared git hooks

Per-repo git hooks for this project. Hooks live here (committed) instead of
in `.git/hooks/` (not committed) so the whole team runs the same checks.

## Install (once per clone)

```bash
git config core.hooksPath scripts/githooks
```

This sets `core.hooksPath` in your local `.git/config` only — it is not
shared automatically, so every teammate must run it once.

## Requirements

- **golangci-lint v2.1.5** (matches CI). The pre-commit hook will fail the
  commit if it isn't installed.

  ```bash
  brew install golangci-lint
  # or pin exactly:
  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.1.5
  ```

## What runs

`pre-commit`:
1. `gofmt -l` on staged `.go` files — blocks if anything needs formatting.
2. `golangci-lint run --new-from-rev=HEAD --timeout 2m` — lints only code
   new since `HEAD`, so commits stay fast. CI lints the full tree.

## Bypass

```bash
git commit --no-verify
```

Use sparingly — CI will still run the full lint.
