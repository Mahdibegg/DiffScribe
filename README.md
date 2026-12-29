# go-mode-diffsum (`gmd`)

go-mode-diffsum is a fast, pure-Go CLI (`gmd`) and optional Discord bot (`gmd-bot`) that turns Git diffs into clean **Conventional Commit** messages and human-readable summaries—using a local LLM (Ollama), cloud APIs (OpenAI, Anthropic, OpenRouter, or any OpenAI-compatible endpoint like Groq), or an AI coding agent's own model.

> **Placeholder Guide:** Anywhere you see `<UPPERCASE_TEXT>` in a command below, replace the entire placeholder (including `<` and `>`) with your own value.

---

## Which Setup Do You Need?

| Who you are | What you need | Jump to |
|---|---|---|
| **Solo developer** (CLI output or direct Discord embeds) | `gmd` + Ollama **or** an API key (no bot required) | [Solo Developer Setup](#2-solo-developer-setup) |
| **Team member** (your team already hosts `gmd-bot`) | `gmd` + your team's Webhook URL (no API keys, no Docker) | [Team Member Setup](#3-team-member-setup-using-an-existing-gmd-bot) |
| **Team host / server admin** (running `gmd-bot` 24/7) | Discord App + Docker (recommended) + LLM config | [Team Host Setup](#4-team-host-setup-running-gmd-bot-247) |
| **AI agent user** (Codex, Claude Code, Cursor) | `gmd` + `skill/gmd/` | [AI Agent Skill](#6-ai-coding-agent-skill) |

---

## 1. Installation

### Option A: Prebuilt Binary (No Go Required)
Download the archive for your OS/architecture from the [GitHub Releases](https://github.com/Mahdibegg/go-mode-diffsum/releases) page, extract `gmd` (or `gmd.exe`), and place it somewhere on your `PATH`.

### Option B: Install with Go (Go 1.22+)
```bash
go install [github.com/Mahdibegg/go-mode-diffsum/cmd/gmd@latest](https://github.com/Mahdibegg/go-mode-diffsum/cmd/gmd@latest)
```

### Option C: Build from Source

**Linux / macOS:**
```bash
git clone [https://github.com/Mahdibegg/go-mode-diffsum.git](https://github.com/Mahdibegg/go-mode-diffsum.git)
cd go-mode-diffsum
make build
# Optional: install gmd to your PATH
make install
```

**Windows (PowerShell):**
```powershell
git clone [https://github.com/Mahdibegg/go-mode-diffsum.git](https://github.com/Mahdibegg/go-mode-diffsum.git)
cd go-mode-diffsum
go build -o gmd.exe ./cmd/gmd
```

Verify installation:
```bash
gmd --version
```

---

## 2. Solo Developer Setup

Config is stored in `~/.config/gmd/config.json` on Linux, `~/Library/Application Support/gmd/config.json` on macOS, or `%APPDATA%\gmd\config.json` on Windows (override anytime with `GMD_CONFIG_PATH`).

By default, `gmd` uses `llm.provider = local` and `llm.model = None`. Pick **one** provider below.

### Option A: Local LLM via Ollama (Free & Private)

1. Install [Ollama](https://ollama.com) and pull a model (for example `llama3.1:8b` or `qwen2.5-coder:7b`):
   ```bash
   ollama pull <MODEL_NAME>
   ```
2. Configure `gmd`:
   ```bash
   gmd config llm.provider local
   gmd config llm.model <MODEL_NAME>
   # Only needed if Ollama is not running on http://localhost:11434:
   # gmd config llm.local_url http://<HOST>:<PORT>
   ```
3. Run it inside any Git repository:
   ```bash
   gmd --staged
   ```

### Option B: Cloud LLM API (OpenAI, Anthropic, OpenRouter, or Custom)

| Provider | `llm.provider` value | Required Environment Variable | Extra Config Key |
|---|---|---|---|
| **OpenAI** | `openai` | `OPENAI_API_KEY` | — (defaults to `gpt-4o-mini`) |
| **Anthropic** | `anthropic` | `ANTHROPIC_API_KEY` | — (defaults to `claude-3-5-sonnet-latest`) |
| **OpenRouter** | `openrouter` | `OPENROUTER_API_KEY` | `llm.model` required |
| **Custom** (Groq, Together, vLLM, etc.) | `custom` | `GMD_API_KEY` | `llm.api_url` and `llm.model` required |

1. **Export your API key** (add this to your `~/.bashrc`, `~/.zshrc`, or Windows Environment Variables to persist it):

   **Linux / macOS (bash/zsh):**
   ```bash
   export <API_KEY_ENV_VAR>="<YOUR_API_KEY>"
   ```

   **Windows (PowerShell — current session):**
   ```powershell
   $env:<API_KEY_ENV_VAR>="<YOUR_API_KEY>"
   ```

   **Windows (PowerShell — persistent for your user):**
   ```powershell
   setx <API_KEY_ENV_VAR> "<YOUR_API_KEY>"
   ```

2. **Configure `gmd`** (pick the block for your provider):

   ```bash
   # OpenAI
   gmd config llm.provider openai
   gmd config llm.model <OPENAI_MODEL_NAME>        # e.g. gpt-4o-mini

   # Anthropic
   gmd config llm.provider anthropic
   gmd config llm.model <ANTHROPIC_MODEL_NAME>     # e.g. claude-3-5-sonnet-latest

   # OpenRouter
   gmd config llm.provider openrouter
   gmd config llm.model <OPENROUTER_MODEL_NAME>    # e.g. anthropic/claude-3.5-sonnet

   # Custom OpenAI-compatible API (example: Groq)
   gmd config llm.provider custom
   gmd config llm.api_url "<YOUR_CHAT_COMPLETIONS_URL>"  # e.g. [https://api.groq.com/openai/v1/chat/completions](https://api.groq.com/openai/v1/chat/completions)
   gmd config llm.model "<CUSTOM_MODEL_NAME>"            # e.g. llama-3.3-70b-versatile
   ```

### Option C: Direct Discord Output (No Bot Needed)

If you want `gmd` to run the LLM on your machine and post the finished commit embed directly to a Discord channel, you only need a channel Webhook URL:

1. In Discord, open **Channel Settings → Integrations → Webhooks → New Webhook → Copy Webhook URL**.
2. Configure `gmd`:
   ```bash
   gmd config discord.webhook_url "<YOUR_DISCORD_WEBHOOK_URL>"
   gmd config user.discord_name "<YOUR_DISPLAY_NAME>"
   ```
3. Send to Discord on demand (or set it as your default output):
   ```bash
   # One-off send
   gmd --staged --output discord

   # Or make Discord your default output
   gmd config output.default discord
   ```

---

## 3. Team Member Setup (Using an Existing `gmd-bot`)

If your team lead or server admin is already running `gmd-bot`, you **do not** need Docker, Ollama, API keys, or a Discord Developer account.

Ask your host for the channel's **Webhook URL**, then run:

```bash
gmd config discord.webhook_url "<TEAM_DISCORD_WEBHOOK_URL>"
gmd config user.discord_name "<YOUR_NAME>"
```

Run in bot mode:
```bash
# One-off run
gmd --staged --mode bot

# Or make bot mode your default so you can just run `gmd` or `gmd --staged`
gmd config mode.default bot
```

> **Tip:** To check which LLM provider and model your team's bot is currently using, type `/model-config` in **any** channel on your Discord server.

---

## 4. Team Host Setup (Running `gmd-bot` 24/7)

Only **one person** hosts `gmd-bot` for a team. The bot holds the Discord Bot Token and LLM credentials centrally, listens for chunked diffs on a dedicated private channel, deletes raw chunks immediately, runs the LLM, and posts the formatted embed back to the channel.

### Step 1: Create the Discord Bot & Channel Webhook

1. Go to the [Discord Developer Portal](https://discord.com/developers/applications) → **New Application** → give it a name.
   *(You do **not** need to verify the app or create a Developer Team for private servers under 100 guilds.)*
2. Open the **Bot** tab:
   * Click **Reset Token** and copy your **`DISCORD_TOKEN`**.
   * Under **Privileged Gateway Intents**, enable **Message Content Intent** and click **Save Changes**.
3. Invite the bot to your server:
   * Open **OAuth2 → URL Generator**.
   * Under **Scopes**, check `bot` and `applications.commands`.
   * Under **Bot Permissions**, check: `View Channels`, `Send Messages`, `Manage Messages`, `Embed Links`, `Read Message History`.
   * Open the generated URL and authorize the bot into your server.
4. Prepare a **private, role-restricted** Discord channel for diffs:
   * Right-click the channel → **Copy Channel ID** (enable *Settings → Advanced → Developer Mode* if you don't see this option). This is your **`DISCORD_CHANNEL_ID`**.
   * Open **Channel Settings → Integrations → Webhooks → New Webhook → Copy Webhook URL**. Share this URL *only* with your trusted teammates.

### Step 2: Configure the Bot's LLM (`config.json`)

Set the provider and model the bot should use (using `gmd`, or by editing a dedicated `config.json` file for the bot):

```bash
# Example: Anthropic
gmd config llm.provider anthropic
gmd config llm.model claude-3-5-sonnet-latest

# Verify exactly what gmd-bot will use (without leaking secrets)
gmd config --list --bot
```

### Step 3: Create a `.env` File

In the `go-mode-diffsum` directory on your host machine, create a `.env` file (never commit this file):

```env
DISCORD_TOKEN=<YOUR_DISCORD_BOT_TOKEN>
DISCORD_CHANNEL_ID=<YOUR_PRIVATE_CHANNEL_ID>

# Uncomment and fill in ONLY the key matching llm.provider in config.json
# (leave all API keys commented out if llm.provider is "local"):
# OPENAI_API_KEY=<YOUR_OPENAI_API_KEY>
# ANTHROPIC_API_KEY=<YOUR_ANTHROPIC_API_KEY>
# OPENROUTER_API_KEY=<YOUR_OPENROUTER_API_KEY>
# GMD_API_KEY=<YOUR_CUSTOM_API_KEY>
```

### Step 4: Run 24/7 with Docker (Recommended)

Docker runs `gmd-bot` inside a minimal, unprivileged (`nonroot`) container that auto-restarts on crashes or PC reboots and rotates logs automatically.

1. **Build the image** (from the repo root):
   ```bash
   docker build -t gmd-bot:local .
   ```

2. **Start the container** (choose the command matching your OS and LLM setup):

   **Linux (Cloud API — OpenAI / Anthropic / OpenRouter / Custom):**
   ```bash
   docker run -d \
     --name gmd-bot \
     --restart unless-stopped \
     --user "$(id -u):$(id -g)" \
     --memory 128m \
     --log-driver local \
     --log-opt max-size=10m \
     --log-opt max-file=3 \
     --env-file .env \
     -e GMD_CONFIG_PATH=/config/config.json \
     -v "$HOME/.config/gmd/config.json:/config/config.json:ro" \
     gmd-bot:local
   ```
   > **Fedora / RHEL (SELinux) note:** Append `,Z` to the volume flag: `-v "$HOME/.config/gmd/config.json:/config/config.json:ro,Z"`.
   > To ensure Docker starts automatically after a Linux reboot, run: `sudo systemctl enable --now docker`.

   **Linux (Local Ollama on the same machine):**
   Add `--network host` so the container can reach `http://localhost:11434`:
   ```bash
   docker run -d \
     --name gmd-bot \
     --restart unless-stopped \
     --network host \
     --user "$(id -u):$(id -g)" \
     --memory 128m \
     --log-driver local \
     --log-opt max-size=10m \
     --log-opt max-file=3 \
     --env-file .env \
     -e GMD_CONFIG_PATH=/config/config.json \
     -v "$HOME/.config/gmd/config.json:/config/config.json:ro" \
     gmd-bot:local
   ```

   **macOS (Docker Desktop):**
   *(If using local Ollama on macOS, set `gmd config llm.local_url http://host.docker.internal:11434` first.)*
   ```bash
   docker run -d \
     --name gmd-bot \
     --restart unless-stopped \
     --memory 128m \
     --log-driver local \
     --log-opt max-size=10m \
     --log-opt max-file=3 \
     --env-file .env \
     -e GMD_CONFIG_PATH=/config/config.json \
     -v "$HOME/Library/Application Support/gmd/config.json:/config/config.json:ro" \
     gmd-bot:local
   ```

   **Windows (PowerShell + Docker Desktop):**
   *(If using local Ollama on Windows, set `gmd config llm.local_url http://host.docker.internal:11434` first.)*
   ```powershell
   docker run -d `
     --name gmd-bot `
     --restart unless-stopped `
     --memory 128m `
     --log-driver local `
     --log-opt max-size=10m `
     --log-opt max-file=3 `
     --env-file .env `
     -e GMD_CONFIG_PATH=/config/config.json `
     -v "$env:APPDATA\gmd\config.json:/config/config.json:ro" `
     gmd-bot:local
   ```

3. **Check status & view logs anytime:**
   ```bash
   docker ps
   docker logs -f gmd-bot        # Press Ctrl+C to detach without stopping the bot
   ```

4. **Updating config or code later:**
   * Edited `config.json`: `docker restart gmd-bot`
   * Edited Go code or `.env`: `docker build -t gmd-bot:local . && docker rm -f gmd-bot` then re-run your `docker run` command.

### Alternative: Run `gmd-bot` Directly (Without Docker)

**Linux / macOS:**
```bash
go build -o gmd-bot ./cmd/gmd-bot
set -a && source .env && set +a
./gmd-bot
```

**Windows (PowerShell):**
```powershell
go build -o gmd-bot.exe ./cmd/gmd-bot
Get-Content .env | ForEach-Object {
  if ($_ -match '^([^#=]+)=(.*)$') { [Environment]::SetEnvironmentVariable($matches[1].Trim(), $matches[2].Trim()) }
}
.\gmd-bot.exe
```

### Verify the Bot in Discord
Go to **any** channel on your server (even outside `DISCORD_CHANNEL_ID`) and run:
```text
/model-config
```
The bot will reply with an embed showing its active provider, model, and endpoint (never exposing API keys or tokens).

---

## 5. Everyday Usage & CLI Reference

### Common Workflows
```bash
# Analyze unstaged changes and print commit + summary
gmd

# Analyze staged changes
gmd --staged

# Pipe commit message directly into git commit
gmd --staged --commit-only | git commit -F -

# Summarize a past commit or branch diff
gmd --ref HEAD~1
gmd --ref main..HEAD --summary-only

# Send only the summary to Discord
gmd --staged --summary-only --output discord

# Pipe a diff from stdin
git diff HEAD~2 | gmd --stdin

# Preview execution plan & diff stats offline (no API calls, no Discord sends)
gmd --staged --dry-run

# Machine-readable JSON output (warnings go to stderr, stdout is pure JSON)
gmd --staged --json
```

### CLI Flags

| Flag | Description |
|---|---|
| `--staged` | Analyze staged (`git diff --cached`) changes |
| `--ref <ref>` | Analyze a Git ref or range (e.g. `HEAD~1`, `main..HEAD`) |
| `--stdin` | Read a unified diff from standard input |
| `--mode <llm\|bot>` | Override `mode.default` for this run |
| `--provider <name>` | Override `llm.provider` (`local`, `openai`, `anthropic`, `openrouter`, `custom`) |
| `--model <name>` | Override `llm.model` for this run |
| `--output <cli\|discord>` | Override `output.default` for this run |
| `--commit-only` | Output only the formatted commit message (CLI or Discord) |
| `--summary-only` | Output only the plain-English summary (CLI or Discord) |
| `--diff-only` | Output parsed diff, exact `+A/-R` stats, and commit rules with zero LLM calls |
| `--json` | Emit strict machine-readable JSON to `stdout` |
| `--dry-run` | Show execution plan and diff stats without calling an LLM or Discord |
| `--version` | Print the installed `gmd` version |

### Configuration Commands

```bash
gmd config --list                # Show keys relevant to your active mode & provider (webhooks masked)
gmd config --list --all          # Show all config keys (webhooks masked)
gmd config --list --bot          # Show bot-hosting keys + set/missing checks for required env vars
gmd config --list --show-secrets # Show unmasked webhook URL
gmd config <KEY>                 # Get a single config value
gmd config <KEY> <VALUE>         # Set a config value
gmd config --unset <KEY>         # Reset a key back to its default
```

---

## 6. AI Coding Agent Skill

go-mode-diffsum ships a portable Agent Skill in `skill/gmd/SKILL.md` compatible with **Codex**, **Claude Code**, and **Cursor**. It supports two workflows:

1. **Delegated Mode (`gmd --staged --json`):** Uses your configured Ollama or cloud LLM provider.
2. **Host-Agent Mode (`gmd --staged --diff-only --json`):** Runs completely offline with zero API keys or Ollama—`gmd` computes exact `+A/-R` stats, changed files, and commit rules, and the AI coding agent drafts the commit using its own model.

See [`skill/README.md`](skill/README.md) for copy/symlink installation instructions for each agent.

---

## 7. Additional Information: Security & Privacy

* **Transient diffs in Discord (`--mode bot`):** When running `gmd --mode bot`, raw Git diff chunks are posted to your configured Discord channel and deleted by `gmd-bot` within milliseconds. Because messages still transit Discord's servers briefly, always point `gmd-bot` at a **private, role-restricted channel**, do not add third-party message-logging bots to that channel, and never run `--mode bot` on diffs containing `.env` files, API keys, or secrets.
* **Webhook URLs are secrets:** Treat `discord.webhook_url` like a password—anyone with the URL can post to that channel. Never commit `config.json` or paste unmasked webhook URLs in public issues. If a webhook URL leaks, delete and regenerate it in Discord immediately.
* **Keep `.env` out of Git:** Your `.env` file holds `DISCORD_TOKEN` and LLM API keys and is ignored by `.gitignore`. Never commit it or bake it into a Docker image.
* **Bot network footprint:** `gmd-bot` makes outbound-only TLS connections to Discord and your LLM provider—it opens no inbound ports and requires no port forwarding.