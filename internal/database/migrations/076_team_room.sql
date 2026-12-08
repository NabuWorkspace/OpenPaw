-- The team room: one forever chat per workspace. Messages are never deleted;
-- older ones are folded into room_digest (digest_through = id of the newest
-- message folded in) and found again through chat_messages_fts.
ALTER TABLE chat_threads ADD COLUMN is_room INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chat_threads ADD COLUMN room_digest TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_threads ADD COLUMN digest_through TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_threads_room
    ON chat_threads(workspace_id) WHERE is_room = 1;

-- chat_messages has a TEXT primary key, so its implicit rowid is not stable
-- across VACUUM. The index keeps its own copy keyed by that rowid for cheap
-- trigger lookups, and stores message_id so recall always joins on the real id.
CREATE VIRTUAL TABLE IF NOT EXISTS chat_messages_fts USING fts5(
    content,
    message_id UNINDEXED,
    thread_id UNINDEXED,
    tokenize = 'porter unicode61'
);

INSERT INTO chat_messages_fts(rowid, content, message_id, thread_id)
    SELECT rowid, content, id, thread_id FROM chat_messages;

CREATE TRIGGER IF NOT EXISTS chat_messages_fts_ai AFTER INSERT ON chat_messages BEGIN
    INSERT OR REPLACE INTO chat_messages_fts(rowid, content, message_id, thread_id)
        VALUES (new.rowid, new.content, new.id, new.thread_id);
END;

CREATE TRIGGER IF NOT EXISTS chat_messages_fts_ad AFTER DELETE ON chat_messages BEGIN
    DELETE FROM chat_messages_fts WHERE rowid = old.rowid AND message_id = old.id;
END;

CREATE TRIGGER IF NOT EXISTS chat_messages_fts_au AFTER UPDATE OF content ON chat_messages BEGIN
    UPDATE chat_messages_fts SET content = new.content
        WHERE rowid = old.rowid AND message_id = old.id;
END;
