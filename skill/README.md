# gmd Agent Skill

`skill/gmd` packages instructions for agents that can run the `gmd` CLI. The skill uses the CLI as its only interface to diff collection and configured-model generation. It does not depend on gmd internals or require a provider key when the host-model path is used.

Source repository: [github.com/Mahdibegg/go-mode-diffsum](https://github.com/Mahdibegg/go-mode-diffsum).

## Install

From the repository root, symlink or copy the `skill/gmd` directory into the skill directory used by your agent.

Codex:

```sh
mkdir -p ~/.agents/skills
ln -s "$PWD/skill/gmd" ~/.agents/skills/gmd
```

Claude Code:

```sh
mkdir -p ~/.claude/skills
ln -s "$PWD/skill/gmd" ~/.claude/skills/gmd
```

Cursor:

```sh
mkdir -p .cursor/skills
ln -s "$PWD/skill/gmd" .cursor/skills/gmd
```

For a copy instead of a symlink, replace `ln -s` with `cp -R "$PWD/skill/gmd" <skill-directory>/gmd`. Cursor skill discovery can vary by version and project setup; place the directory in the skill location supported by your Cursor installation.

## Decoupling contract

The skill invokes `gmd` through its public command-line flags and reads its JSON output. For configured-model generation it consumes `stats`, `files`, `commit`, and `summary` from `gmd --json`. For host-model generation it consumes `stats`, `files`, `diff`, `truncated`, and `commit_rules` from `gmd --diff-only --json`. It does not import Go packages, inspect configuration files, or call model APIs itself. The host-model path needs Git and `gmd` on `PATH`, but no gmd provider configuration or API key.
