# OpenPaw v3: the team room

One forever chat per workspace where you talk with Chief and the team, Slack style.
Discussion, data and ideas live here; real coding is dispatched to Build.

## Why it works without compaction (from nabu.sh)
Every run is stateless and gets a small fresh packet instead of the transcript:
1. the last 10 room messages (or the side thread's messages)
2. a running room digest, folded forward in the background, never deleting a message
3. recall: full-text search over older room messages for the new message's terms
4. open work: tasks and schedules (already in agent tools)

Messages are never deleted or replaced. The UI loads the last 10 and pages back.

## Backend
- Migration: `chat_threads.is_room`, `room_digest`, `digest_through`; FTS5 `chat_messages_fts` + triggers + backfill.
- `GET /chat/room`: the workspace's room (created on first use, titled "Team").
- `GET /chat/threads/{id}/messages?limit=N&before=<msgID>`: newest N before the cursor, ascending.
- Room runs: digest + recall go into the system prompt; no auto-compaction for rooms.
- Digest: after a reply, when 20+ messages sit outside the 10-message window and past the
  watermark, fold them into the digest with the utility engine (one at a time per room).
- Routing in the room: @mention, else whoever answered in the last 20 minutes, else Chief.
- Build: when Build doesn't answer, the prompt says agents may code directly if asked.

## Frontend
- Sidebar: slim Slack-style rail, icon over label, workspace badge on top, no collapse.
- Chat: the room only. No chat list, no right panel, no pin or compaction UI, no context ring.
- Header: room name, avatar group of the team (working agent glows), past chats menu.
- Side threads stay (push panel). Past chats open read-only from the menu.
- Messages: last 10, "Show earlier" keeps the scroll position.
