-- A chat can pick its own engine and model from the composer. Blank = each
-- agent answers with its own engine.
ALTER TABLE chat_threads ADD COLUMN engine TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_threads ADD COLUMN model TEXT NOT NULL DEFAULT '';
