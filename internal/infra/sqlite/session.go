package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// SessionRepo implements app.SessionRepo.
type SessionRepo struct{ db *sql.DB }

var _ app.SessionRepo = (*SessionRepo)(nil)

const sessionColumns = `id, host, project, current_dir, branch, title, task, model, last_message,
	background, state, detail, pending, since, started_at, seen_at, ended_at, imported`

func scanSession(row interface{ Scan(...any) error }) (*domain.Session, error) {
	var s domain.Session
	var since, started, seen string
	var ended sql.NullString
	err := row.Scan(&s.ID, &s.Host, &s.Project, &s.CurrentDir, &s.Branch, &s.Title, &s.Task, &s.Model, &s.LastMessage,
		&s.Background, &s.State, &s.Detail, &s.Pending, &since, &started, &seen, &ended, &s.Imported)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, app.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.Since, s.StartedAt, s.SeenAt = parse(since), parse(started), parse(seen)
	if ended.Valid {
		t := parse(ended.String)
		s.EndedAt = &t
	}
	return &s, nil
}

func (r *SessionRepo) Get(ctx context.Context, id string) (*domain.Session, error) {
	s, err := scanSession(r.db.QueryRowContext(ctx, "SELECT "+sessionColumns+" FROM sessions WHERE id = ?", id))
	if err != nil {
		return nil, err
	}
	return s, r.loadAgents(ctx, []*domain.Session{s})
}

func (r *SessionRepo) Save(ctx context.Context, s *domain.Session, entry *domain.Entry) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ended any
	if s.EndedAt != nil {
		ended = ts(*s.EndedAt)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO sessions ("+sessionColumns+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET host=excluded.host, project=excluded.project, current_dir=excluded.current_dir,
			branch=excluded.branch, title=excluded.title, task=excluded.task, model=excluded.model,
			last_message=excluded.last_message, background=excluded.background, state=excluded.state,
			detail=excluded.detail, pending=excluded.pending, since=excluded.since, started_at=excluded.started_at, seen_at=excluded.seen_at,
			ended_at=excluded.ended_at, imported=excluded.imported`,
		s.ID, s.Host, s.Project, s.CurrentDir, s.Branch, s.Title, s.Task, s.Model, s.LastMessage,
		s.Background, s.State, s.Detail, s.Pending, ts(s.Since), ts(s.StartedAt), ts(s.SeenAt), ended, s.Imported); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM agents WHERE session_id = ?", s.ID); err != nil {
		return err
	}
	for _, a := range s.Agents {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO agents (session_id, id, type, state, detail, pending, since) VALUES (?,?,?,?,?,?,?)",
			s.ID, a.ID, a.Type, a.State, a.Detail, a.Pending, ts(a.Since)); err != nil {
			return err
		}
	}
	if entry != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO entries (session_id, at, kind, agent, text) VALUES (?,?,?,?,?)",
			s.ID, ts(entry.At), entry.Kind, entry.Agent, entry.Text); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *SessionRepo) ListOpen(ctx context.Context, since time.Time) ([]*domain.Session, error) {
	return r.list(ctx, "WHERE ended_at IS NULL AND seen_at >= ?", ts(since))
}

func (r *SessionRepo) ListRecent(ctx context.Context, before time.Time, limit int) ([]*domain.Session, error) {
	return r.list(ctx, "WHERE seen_at < ? ORDER BY seen_at DESC LIMIT ?", ts(before), limit)
}

func (r *SessionRepo) list(ctx context.Context, where string, args ...any) ([]*domain.Session, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+sessionColumns+" FROM sessions "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []*domain.Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // frees the only connection for the next query
	return list, r.loadAgents(ctx, list)
}

func (r *SessionRepo) loadAgents(ctx context.Context, list []*domain.Session) error {
	if len(list) == 0 {
		return nil
	}
	byID := make(map[string]*domain.Session, len(list))
	for _, s := range list {
		byID[s.ID] = s
	}
	// Agents exist only while they run, so this table stays tiny.
	rows, err := r.db.QueryContext(ctx,
		"SELECT session_id, id, type, state, detail, pending, since FROM agents ORDER BY rowid")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sid, since string
		var a domain.Agent
		if err := rows.Scan(&sid, &a.ID, &a.Type, &a.State, &a.Detail, &a.Pending, &since); err != nil {
			return err
		}
		a.Since = parse(since)
		if s := byID[sid]; s != nil {
			s.Agents = append(s.Agents, a)
		}
	}
	return rows.Err()
}

func (r *SessionRepo) Entries(ctx context.Context, sessionID string, limit int) ([]domain.Entry, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT id, at, kind, agent, text FROM entries WHERE session_id = ? ORDER BY id DESC LIMIT ?", sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []domain.Entry
	for rows.Next() {
		var e domain.Entry
		var at string
		if err := rows.Scan(&e.ID, &at, &e.Kind, &e.Agent, &e.Text); err != nil {
			return nil, err
		}
		e.At = parse(at)
		list = append(list, e)
	}
	return list, rows.Err()
}

func (r *SessionRepo) Purge(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE seen_at < ?", ts(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
