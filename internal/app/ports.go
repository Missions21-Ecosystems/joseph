package app

import (
	"context"
	"errors"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// ErrNotFound is returned by repositories when a row doesn't exist.
var ErrNotFound = errors.New("not found")

// SessionRepo stores sessions with their agents and timeline.
type SessionRepo interface {
	Get(ctx context.Context, id string) (*domain.Session, error)
	// Save writes the session and its agents, and appends entry unless nil.
	Save(ctx context.Context, s *domain.Session, entry *domain.Entry) error
	// ListOpen returns sessions not ended and heard from since the given time.
	ListOpen(ctx context.Context, since time.Time) ([]*domain.Session, error)
	// ListRecent returns sessions, open or not, last heard from before the
	// given time, newest first.
	ListRecent(ctx context.Context, before time.Time, limit int) ([]*domain.Session, error)
	// Entries returns the latest entries of a session, newest first.
	Entries(ctx context.Context, sessionID string, limit int) ([]domain.Entry, error)
	// Purge deletes sessions last heard from before the given time.
	Purge(ctx context.Context, before time.Time) (int64, error)
}
