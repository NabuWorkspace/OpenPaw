-- Work the staff handed to Build. dedupe_key makes build_dispatch idempotent:
-- a retried tool call returns the existing Build session instead of a second one.
CREATE TABLE IF NOT EXISTS build_dispatches (
    id TEXT PRIMARY KEY,
    dedupe_key TEXT NOT NULL UNIQUE,
    session_id TEXT NOT NULL,
    title TEXT NOT NULL,
    cwd TEXT NOT NULL DEFAULT '',
    harness TEXT NOT NULL DEFAULT '',
    agent_role_slug TEXT NOT NULL DEFAULT '',
    thread_id TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_build_dispatches_created ON build_dispatches(created_at DESC);
