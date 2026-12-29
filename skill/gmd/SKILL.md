---
name: gmd
description: Generate commit messages, summarize staged or unstaged Git diffs, or prepare a Git commit from the current changes.
compatibility: Requires git and the gmd binary on PATH.
---

# Generate a commit proposal with gmd

Project and installation details: [go-mode-diffsum](https://github.com/Mahdibegg/go-mode-diffsum).

Use this skill when the user asks for a commit message, a summary of Git changes, or help preparing a commit.

1. Run `git status --short` to understand which files are changed and whether changes are staged.
2. If the user specifically asks about staged changes, use `gmd --staged`. Otherwise use `gmd` for the working tree diff. Do not stage files or create a commit unless the user asks.
3. Prefer the configured model path when it is available: run `gmd --staged --json` or `gmd --json` as appropriate, then parse `stats`, `files`, `commit`, and `summary` from the JSON result.
4. Use the host agent model when the configured provider/model is unavailable or unconfigured, or when the user prefers it. Run `gmd --staged --diff-only --json` or `gmd --diff-only --json` with the same source choice. Draft the commit message and summary from the returned `diff`, `stats`, `files`, and `commit_rules`. Strictly follow `commit_rules`, including type priority, imperative bullets, no trailing periods, and no unsupported claims. Pipe the drafted commit message through `gmd format` (for example, `printf '%s' "$DRAFT" | gmd format`) so it follows gmd's exact formatting rules.
5. Show the proposed commit message and summary to the user. Ask for confirmation before running `git commit`; only commit after confirmation.

If either command fails, report the error and do not silently switch diff sources.
