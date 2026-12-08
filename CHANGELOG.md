# Changelog

## Unreleased

- Chief always answers in the room unless you @mention someone. A tagged teammate answers that message and hands the room back, instead of taking over for 20 minutes.
- Chief replies right away. Teammates it brings in work in the background and post in the room when they're done, so a long job like a blog post no longer holds the chat on "Thinking…". Stop still stops them.
- A teammate that runs out of time, gets cut off or comes back empty now says so in the room instead of vanishing. Enki (Hermes) gets 30 minutes for long remote jobs like writing and publishing a post.
- Tasks mentioned in the room land in a Team list on the Tasks page, and get ticked off when the chat says they're done. Works for every teammate, Enki included. The Tasks page updates live.
- When several agents are working, the lead sits on top and its teammates branch off below it.
- The desktop app is back as a thin 3.0 wrapper and shows the right version on its splash.

## 3.0.0 — One team, one room (2026-12-08)

OpenPaw gets simpler. One chief-of-staff team, one forever chat.

**The team room**
- The chat page is a single room where you talk with Chief and the whole team. It never compacts or deletes anything: each run sees the latest messages plus a running digest and a search of everything older.
- @mention anyone by name, or just keep talking to whoever answered last.
- Older chats open from the Past chats menu.
- Each chat can pick its own engine and model from the composer.

**Simpler**
- Workspaces are gone. One team, one room, one Team folder. Upgrading merges any extra workspaces into the team: their chats become past chats, their lists and Inbox posts move over, workspace-only agents and schedules become team-wide, and their files land in a subfolder of the Team folder.
- The sidebar is a slim rail with the paw at the top.

## 2.1.0 — Works with your Brain (2026-12-07)

OpenPaw stops keeping its own copy of what you know. Your Brain (or any MCP server you already use) is the memory; each agent keeps only its own expertise.

**Your MCP servers, per agent**
- Each agent has Connections: pick from the MCP servers already in your Claude Code config. OpenPaw reads them at run time and never stores secrets.
- Starter defaults: everyone reads the Brain; Scout adds research tools; Foreman adds shipd and farmwork.
- Only Chief, in a live chat, writes to the Brain, and only decisions you state. Teammates and scheduled runs can read but not write.

**Files instead of a knowledge base**
- New Files page: the shared Team folder where agents work together, plus each agent's own folder (SOUL, RUNBOOK and what it keeps for its job).
- RUNBOOK.md is now each agent's working memory, kept short.

**Removed**
- Agent memory databases, nightly Dreaming, the Heartbeat, the knowledge-document library, About You, USER.md and the `!!` context picker. The Brain and schedules cover them.
- Upgrading keeps everything: old memories become `MEMORY-archive.md` in each agent's folder, and documents plus About You move to `Team folder/Knowledge/`.

**Fixes and speed**
- Scheduled runs with nothing to report no longer file empty Inbox posts.
- Engine processes now keep their environment settings (tool timeouts and MCP credentials were being dropped).
- Fewer tools and a shorter prompt on every turn.

## 2.0.0 — Chief of Staff (2026-12-07)

OpenPaw is now a small team of AI agents you talk to in one chat. They run on the AI CLIs you already pay for, and coding work goes to [Build](https://build.wynter.ai) instead of happening inside OpenPaw.

**The huddle**
- Say what you need to Chief. Chief answers, or brings teammates into the same chat.
- Each teammate reads the conversation, answers live in its own voice, and works in parallel with the others. Then Chief makes the call.
- An `@mention` still goes straight to that agent.

**Starter staff**
- **Chief** (Claude Code): default contact, routing, todos, the morning brief.
- **Scout** (Antigravity): research with sources.
- **Critic** (Codex): pressure-tests plans and ends with a verdict.
- **Foreman** (Claude Code): runs the Loop Factory, breaking launches into phases with pass/fail checks and sending each phase to Build.
- Rename, rewrite or add agents anytime. Each has its own personality (`SOUL.md`), runbook, memory and engine.

**CLI engines only**
- Claude Code, Codex and Antigravity (`agy acp`), using your existing subscriptions.
- No API keys, no OpenRouter, no per-token billing.

**Morning brief**
- Chief files a short Decide / Moving / Watch brief to the Inbox at 7:30 every day.

**Build bridge**
- Agents can open Build sessions (retries never double-dispatch), check what's moving, and ping your phone.

**Faster**
- No routing model call before a reply.
- Claude replies stream word by word.
- About 0.2s startup and a gzipped bundle.
- Setup finishes in one click.

**Fixes**
- Claude runs failed on macOS when a workspace had no extra folders.
- Background helper calls (titles, summaries) could edit files. They're now read-only.
- Schedules showed "next run" in the wrong timezone.
- An agent delegating to another agent could deadlock.

**Removed**
- OpenRouter and API keys
- The tools and services library, dashboards and databases
- Studio and image generation
- Terminals and tmux
- Canvas and secrets
- Backups and the auto-updater
- The Tauri desktop app, the npm package and OpenClaw

Your existing data still opens: agents that used OpenRouter fall back to your default engine.

**Install:** `curl -fsSL https://raw.githubusercontent.com/NabuWorkspace/OpenPaw/main/scripts/install.sh | sh`, or download a binary from [Releases](https://github.com/NabuWorkspace/OpenPaw/releases). You need at least one of `claude`, `codex` or `agy` installed and logged in.

## 1.3.7

OpenPaw 1.3.7 makes ongoing work easier to find and removes two startup dead ends:

- **Attached services start with OpenPaw** — Services owned by or granted to an agent now start on launch even when their general library toggle is off, so an attached service is ready without a manual restart.
- **Terminal UI hidden** — Terminal entry points are hidden from navigation and running-activity UI while the underlying implementation remains available for later use.
- **Repository-aware dispatch** — Detached coding sessions accept an explicit working directory and recognize a leading `cd`, so isolated worktrees are created from the repository the task actually names.
- **Visible background chats** — The sidebar and activity dock share one live source for chats that are still working, with a clear spinner even after you navigate away.
- **Useful canvas failures** — Remote previews now explain when a site refuses embedding or a local server is unreachable instead of showing an unexplained blank frame.

## 1.3.6

OpenPaw 1.3.6 is about the work agents start but could not follow through on — sessions they dispatched and then lost track of, prompts they could see but not answer, and pages they built but never looked at:

- **Sessions that report when they finish** — A watched session used to stop being watched as soon as its pane went quiet, which is exactly what a coding agent's pane does while it thinks, so the finish it was armed for was never announced. Watches now run until the command actually exits, then post the exit status and the session's closing output into the chat and ring the notification bell.
- **Talk to a running session** — Answer a prompt a session has stopped on, or add an instruction while it works, from the session card in chat or from the agent's own `tmux_send`. Previously the only way past an interactive prompt was to kill the session and start over, losing everything it had worked out.
- **Read the whole session** — `tmux_logs` and the new output view return a session's full scrollback, so an agent's end-of-run report is readable instead of scrolled away above the visible pane.
- **Isolated parallel dispatch** — `tmux_run` can start work in its own git worktree and branch, so two agents working at once cannot move the branch under each other or sweep away each other's uncommitted files. `worktree_list` and `worktree_remove` clean up afterwards, and refuse to discard unmerged work.
- **Agents can see what they build** — `fetch_url` reaches localhost from outside the agent sandbox, and `screenshot_url` photographs a page so the agent can open the image and look at it before calling the page finished.
- **Credentials without exposure** — `run_with_secrets` puts named secrets into a command's environment without the values ever passing through the agent's context or a visible command line.
- **Fewer walls inside agent sessions** — Local dev servers, database sockets, and TLS verification for tools like `gh` now work from inside a sandboxed Claude Code session, so tests and releases no longer have to be handed back to you.

## 1.3.5

OpenPaw 1.3.5 tightens the desktop workbench and brings the public docs up to date:

- **Global terminal workspace** — Open terminals stay available while you switch project workspaces, survive app restarts, and avoid the blank-terminal and repaint state that could appear during workspace changes.
- **Quieter tmux sessions in chat** — Active coding sessions start in a compact badge and expand only when needed, with the conversation automatically kept above the expanded session panel on desktop and mobile.
- **Context documents in Canvas** — Agents can create and revise durable Context documents, and you can open a document beside chat in Canvas for collaborative editing without exposing unrelated chat threads.
- **Focused multi-agent threads** — Message threads have their own context window, support agent mentions without creating nested threads, and can be resized while participant avatars show who is involved.
- **Provider choice per agent** — Mix OpenRouter, Claude Code, and Codex agents in one workspace, including interactive chat, delegation, schedules, and heartbeat runs.

## 1.3.3

OpenPaw 1.3.3 makes conversations, workspace data, and desktop sessions more flexible:

- **Better database tables** — Sort by any column, resize columns, rename or export tables, import CSV files as new databases, adjust table text size, and page through 10, 50, 100, or a custom number of rows.
- **Companions in chat** — Companion animations now live directly in active AI message avatars, while completed messages stay still. Avatars are tightly cropped, larger, and borderless.
- **Focused message threads** — Start a Slack-style thread from any chat message for a separate context window. Agent-to-agent mentions branch into one focused thread automatically, and mentions made inside it stay in that same thread.
- **Per-agent AI providers** — Configure each agent to inherit the app default or use its own OpenRouter, Claude Code, or Codex provider. Interactive chat, delegation, schedules, and heartbeat runs honor the agent selection.
- **Distinct companion states** — New companions use purpose-built Idle, Thinking, Working, and Talking animations with more expressive, state-specific motion. Existing companion clips remain compatible.
- **More reliable desktop sessions** — Workspace services recover automatically after reopening OpenPaw, custom dashboards can explicitly refresh their latest saved version, and terminal backgrounds blend cleanly with workspace artwork.
- **Safer knowledge workflows** — Dreaming keeps chats and pins intact, dreamed posts have a dedicated Inbox view, and workspace-scoped agent access covers databases, Inbox posts, dashboards, and related services.

## 1.3.0

OpenPaw 1.3.0 adds a faster, more structured way to work with workspace knowledge:

- **Workspace Databases** — Create Airtable-inspired databases with multiple tables, typed columns, searchable rows, inline cell editing, and quick database switching. Databases are isolated to the active workspace.
- **Database-aware agents and automations** — Agents can create, read, search, update, and delete database structures and rows. Scheduled work can save reports or collected data directly into a database.
- **Database-powered dashboards** — Dashboard widgets and custom dashboards can query live workspace database tables, with workspace boundaries enforced server-side.
- **Workspace Command Palette** — Press `Ctrl+P` by default to jump to any OpenPaw screen. Type `!` to search files and folders in the active workspace and its attached directories.
- **Path insertion** — In file-search mode, press `Enter` to open a result or `Shift+Enter` to insert its absolute path into the chat composer, terminal, or active Context editor.
- **Custom app shortcuts** — Change the app-wide super key, edit every navigation binding, enable or disable shortcuts, and show or hide shortcut badges from **Settings → Keyboard**.
- **Agent-managed Inbox** — Agents and the Gateway can search, create, update, archive, restore, mark, and delete workspace Inbox posts. This supports workflows such as summarizing recent reports and archiving them when finished.
- **Polished reading and copying** — Inbox cards now show useful two-line previews, inline chat code has click-to-copy feedback, and secret copying uses a permission-safe fallback for desktop and restricted browser contexts.

