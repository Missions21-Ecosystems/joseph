-- Sessions, their subagents, and the short timeline shown on a session's page.
-- Timestamps are fixed-width UTC strings so they sort as text.
CREATE TABLE sessions (
    id           TEXT PRIMARY KEY,
    host         TEXT NOT NULL DEFAULT '',
    project      TEXT NOT NULL DEFAULT '',
    current_dir  TEXT NOT NULL DEFAULT '',
    branch       TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL DEFAULT '',
    task         TEXT NOT NULL DEFAULT '',
    model        TEXT NOT NULL DEFAULT '',
    last_message TEXT NOT NULL DEFAULT '',
    background   INTEGER NOT NULL DEFAULT 0,
    state        TEXT NOT NULL,
    detail       TEXT NOT NULL DEFAULT '',
    pending      TEXT NOT NULL DEFAULT '',
    since        TEXT NOT NULL,
    started_at   TEXT NOT NULL,
    seen_at      TEXT NOT NULL,
    ended_at     TEXT
);
CREATE INDEX sessions_seen ON sessions(seen_at);

CREATE TABLE agents (
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    id         TEXT NOT NULL,
    type       TEXT NOT NULL DEFAULT '',
    state      TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    pending    TEXT NOT NULL DEFAULT '',
    since      TEXT NOT NULL,
    PRIMARY KEY (session_id, id)
);

CREATE TABLE entries (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    at         TEXT NOT NULL,
    kind       TEXT NOT NULL,
    agent      TEXT NOT NULL DEFAULT '',
    text       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX entries_session ON entries(session_id, id);
