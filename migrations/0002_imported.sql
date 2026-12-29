-- 1 while a session is known only from Claude Code's own files.
ALTER TABLE sessions ADD COLUMN imported INTEGER NOT NULL DEFAULT 0;
