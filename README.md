<p align="center">
  <img src="assets/logo.png" alt="OpenPaw" width="400" />
</p>

<p align="center">
  <strong>Your chief of staff: a small team of AI agents with personalities, your Brain, and a morning brief.</strong><br>
  <a href="https://openpaw.wynter.ai">openpaw.wynter.ai</a> · <a href="CHANGELOG.md">What's new</a><br>
  Runs on the CLIs you already pay for (Claude Code, Codex, Antigravity). No API keys.
</p>

---

OpenPaw is a local, single-binary home for a few long-lived agents who know you. Talk to Chief; Chief answers or brings teammates into the same chat, each one replies in its own voice, and Chief makes the call. It is the orchestration layer, **not** a coding harness: coding goes to [Build](https://build.wynter.ai), where OpenPaw's agents dispatch work and read its status back.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/NabuWorkspace/OpenPaw/main/scripts/install.sh | sh
openpaw   # then open http://localhost:41295
```

Or grab a binary from [Releases](https://github.com/NabuWorkspace/OpenPaw/releases). You need at least one of `claude`, `codex` or `agy` installed and logged in. See [CHANGELOG.md](CHANGELOG.md) for what's new.

## The staff

Setup seeds four agents. Rename, rewrite or add more on the Agents page.

| Agent | Engine | Job |
|-------|--------|-----|
| **Chief** | Claude Code | Default agent. Answers, triages, keeps todos, writes the morning brief, hands work to the others. |
| **Scout** | Antigravity (`agy acp`) | Research and fact-finding. |
| **Critic** | Codex | Skeptical review of plans, copy and decisions. |
| **Foreman** | Claude Code | Runs the Loop Factory: phases with pass/fail checks, each sent to Build. |

Each agent has its own folder with `SOUL.md` (personality) and `RUNBOOK.md` (its working notes, which it keeps short), its own MCP connections, and an optional model tier (`haiku`, `sonnet`, `opus` or `fable`, mapped per engine).

## What it does

- **Chat with routing that never guesses.** In the team room Chief answers unless you `@mention` someone, and a tagged teammate answers that message without taking over the chat. No router LLM call, so replies start immediately.
- **The huddle.** Chief brings teammates into the chat with `delegate_task`. They read the conversation, answer live and in parallel under their own names, and Chief adds only the call or next step.
- **Build integration.** `build_dispatch` opens a Build session (idempotent, so a retry never double-dispatches), `build_sessions` reads what is moving, and `notify_phone` pushes through Build to your phone.
- **Your MCP servers, per agent.** Each agent picks from the servers already in your `~/.claude.json` (a Brain, shipd, farmwork, research tools). OpenPaw reads them at run time and never stores their secrets. Teammates read the Brain; only Chief, in a live chat, writes to it.
- **Files.** A shared Team folder where the agents work together, plus each agent's own folder, all viewable and editable on the Files page.
- **Todos, inbox and schedules.** A scheduled run with nothing to say stays quiet instead of filing an empty report.

## Engines

| Engine | CLI | Notes |
|--------|-----|-------|
| `claude-code` | `claude` | Streams token by token. Also handles short utility calls (titles, summaries). |
| `codex` | `codex` | Used as the utility fallback. |
| `agy` | `agy acp` | Agent Client Protocol. Agent turns only, never one-shot helper calls. |

Agent tools reach every CLI through a per-run MCP bridge. agy gets it over stdio via `openpaw mcp-stdio`, and loads your other MCP servers from its own config.

## Run it

```bash
just build             # frontend → Go binary
just run               # build and start on :41295
just install-service   # launchd, always on, loopback + tailnet only, data in ~/.openpaw
just restart-service   # after a rebuild
```

| Env var | Default |
|---------|---------|
| `OPENPAW_PORT` | `41295` |
| `OPENPAW_BIND` | `127.0.0.1` |
| `OPENPAW_REMOTE_ACCESS` | Settings value (`tailscale`, `lan` or off) |
| `OPENPAW_DATA_DIR` | `data/` next to the binary |
| `OPENPAW_BUILD_URL` | `http://127.0.0.1:7420` |
| `OPENPAW_BUILD_TOKEN_FILE` | `~/.build/auth.token` |

## Develop

```bash
just dev-full          # Vite on :5173 + Go on :8080
just quality           # lint + vet + test + build
```

Single Go binary (chi, SQLite WAL, embedded migrations) with an embedded React 19 + Tailwind v4 frontend. See `CLAUDE.md` for conventions.

## License

MIT
