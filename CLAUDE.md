# OpenPaw

## Architecture & Build Pipeline

OpenPaw is a **single-binary Go application** with an embedded React frontend: a chief-of-staff team of agents (Chief, Scout, Critic, Foreman) that sits beside Build. Coding goes to Build via `build_dispatch`. OpenPaw never grows its own coding, terminal, tool-builder or dashboard features.

**Brain rule:** OpenPaw keeps no memory or knowledge store of its own. Agents reach the user's MCP servers (Brain, shipd, farmwork...) through per-agent Connections read from `~/.claude.json` at run time (`internal/providers/usermcp.go`, `internal/agents/connections.go`); only Chief in a live chat may write to the Brain. Each agent's own expertise lives in its folder (`SOUL.md`, `RUNBOOK.md`); shared work goes in the Team folder.

**Hermes rule:** Hermes (the user's remote agent server, e.g. Enki) is one teammate, not an engine: `internal/providers/hermes.go` talks to its `/v1/runs` API and sends the chat history each run. Address in settings (`hermes_url`), token from `OPENPAW_HERMES_TOKEN` or Keychain `openpaw-hermes` (written via stdin, never argv). Never the default or utility engine; never falls back to another engine. Settings finds Hermes on the tailnet (`/health` says `hermes-agent`) and Connect reads `API_SERVER_KEY` from `~/.hermes/.env` over the user's SSH (tailnet machines only), straight into the Keychain. When Hermes asks to approve a risky command in a live chat (`AgentConfig.Attended`), the chat shows an Allow / Deny card and the answer goes to its `/v1/runs/{id}/approval`; scheduled and delegated runs auto-deny and name the command in the reply.

**Room rule (v3):** one team, one forever room. Workspaces are gone: the Default workspace row stays as the internal scope, `ActiveWorkspaceID()` always returns it, and `agents.FoldWorkspaces` merges any older ones into it at startup. Never add a workspace switcher back. The room (`chat_threads.is_room`, `GET /chat/room`); the chat page is that room, and older chats open from the Past chats menu. Rooms never compact or delete messages. Each run gets the last 10 messages plus a "Team room memory" section: the running digest (`room_digest`, folded in the background by the utility engine) and FTS recall from `chat_messages_fts`. Room routing: @mention (slug or display name), else Chief. Chief runs the room; a tagged teammate answers that message only and never takes over. The UI loads 10 messages and pages back with `?limit=&before=`. When Build doesn't answer, agents may code directly if asked.

**Delegation rule:** `delegate_task` runs teammates in the background by default (own context, `Manager.StopBackground` on Stop, `LiveSubAgents` in thread status) so the lead replies at once; `wait: true` blocks for quick opinions only. Background teammates never block the composer.

**Engine rule:** each chat can pick its engine and model from the composer (`chat_threads.engine`/`model`, `PUT /chat/threads/{id}/engine`). Blank means the agent's own engine. The override applies after the agent's provider and never to Hermes chats.

**Reports rule:** Settings → Notifications "Send reports to Build" (`reports_to_build`) hides OpenPaw's Inbox and posts each new report to Build's `POST /api/reports` (`ForwardReportToBuild`); turning it on first checks Build answers and sends unread reports across. The scheduler stays in OpenPaw.

**agy rule:** reach Antigravity only via `agy acp` agent turns. Never call it for one-shot utility work, never read its OAuth tokens, never spoof clientInfo. Utility calls go to `ProviderRouter.Utility()` (claude-code → codex).

### Stack
| Layer | Tech | Location |
|-------|------|----------|
| Backend | Go 1.25 + chi router + SQLite | `cmd/openpaw/`, `internal/` |
| Frontend | React 19 + TypeScript 5.9 + Tailwind v4 | `web/frontend/src/` |
| Embedding | `go:embed all:frontend/dist` | `web/embed.go` |
| AI Engines | `claude`, `codex`, `agy` CLIs only (no API keys) | `internal/providers/`, `internal/agents/` |
| Build bridge | Dispatch/read Build sessions at `:7420` | `internal/agents/build.go` |
| Database | SQLite (WAL mode, embedded migrations) | `internal/database/` |

### Build Order (IMPORTANT)

The frontend is embedded into the Go binary via `go:embed`. This means:

1. **Frontend changes require rebuilding the frontend FIRST**: `cd web/frontend && npm run build`
2. **Then rebuild the Go binary**: `CGO_ENABLED=1 go build -o openpaw ./cmd/openpaw`
3. **Or use**: `just build` (does both in order)

```bash
# After frontend-only changes:
just frontend-build    # Rebuild React → web/frontend/dist/

# After Go-only changes:
just go-build          # Rebuild binary (uses existing dist/)

# After changes to both:
just build             # Frontend build → Go build (full pipeline)

# Build and run immediately:
just run               # Full build + execute binary
```

### Development Mode

For development, run frontend and backend separately:
- `just dev` — Vite dev server on `:5173` with HMR (proxies `/api` to `:8080`)
- `just serve` — Go backend on `:8080`
- `just dev-full` — Both in parallel
- `just install-service` — launchd service on `:41295` (loopback + tailnet IP, data `~/.openpaw`), served as `http://paw.go/`

### Database

- SQLite file at `./data/openpaw.db`
- Migrations in `internal/database/migrations/` (numbered `NNN_name.sql`)
- Auto-run on startup, tracked in `schema_migrations` table
- `just db-info` / `just db-reset` / `just db-migrations`

### Key Conventions

- **No ORM** — raw SQL with `?` placeholders
- **UUIDs** for all IDs (`github.com/google/uuid`)
- **JSON responses** via `writeJSON()` / `writeError()` helpers
- **Audit logging** via `logAudit()` for significant actions
- **CSS custom properties** (`var(--op-*)`) for all colors — never hardcode
- **Lucide React** is the only icon library
- **API wrapper** in `web/frontend/src/lib/api.ts` — never use raw `fetch`

---

## Skills (Auto-Activate on Phrases)

Skills auto-activate when you use these phrases. Workflow details are in `.claude/skills/`.

| Phrase | Skill | What Happens |
|--------|-------|--------------|
| **open the farm** | farm-audit | Audit systems, update FARMHOUSE.md |
| **count the herd** | farm-inspect | Full code inspection (no push) |
| **go to market** | market | i18n + accessibility audit |
| **go to production** | production | BROWNFIELD update, strategy check |
| **I have an idea for...** | garden | Plant idea in GARDEN.md |
| **water the garden** | garden | Generate 10 new ideas |
| **compost this...** | garden | Move idea to COMPOST.md |
| **let's research...** | research | Create/update _RESEARCH/ doc |

---

## Slash Commands (Explicit)

| Command | What It Does |
|---------|--------------|
| `/push` | Lint, test, build, commit, push |
| `/office` | Interactive strategy setup |

---

## Project-Specific Agents

| Agent | Purpose |
|-------|---------|
| `fullstack-agent` | End-to-end features: migration → handler → route → page → nav |
| `go-handler-agent` | Go HTTP handlers following chi/helpers/audit patterns |
| `page-builder` | React pages with design tokens and existing component library |
| `migration-agent` | SQLite migrations following numbered convention |
| `prompt-engineer` | Agent system prompts, SOUL/RUNBOOK files |
| `theme-agent` | OKLCH color system, design tokens, theming pipeline |
| `websocket-agent` | WebSocket hub extensions and real-time features |

---

## Plan Mode Protocol

When entering Plan Mode:

1. **Save Plan**: Write to `_PLANS/<FEATURE_NAME>.md` (SCREAMING_SNAKE_CASE)
2. **Confirm**: Ask "Ready to start implementing?" - wait for explicit yes

---

## Project Configuration

- **Lint:** `cd web/frontend && npm run lint`
- **Vet:** `go vet -tags fts5 ./...`
- **Test:** `go test -tags fts5 ./...`
- **Frontend Build:** `cd web/frontend && npm run build`
- **Go Build:** `CGO_ENABLED=1 go build -tags fts5 -o openpaw ./cmd/openpaw`
- **Full Build:** `just build` (frontend → Go)
- **Dead Code:** `cd web/frontend && npx knip`
- **Quality Gate:** `just quality` (lint + vet + test + build)

---

## Quick Reference

```bash
just --list        # See all commands
just info          # Show project paths and config
just routes        # Show all API routes
ls .claude/skills  # See available skills
ls .claude/agents  # See available agents
```
