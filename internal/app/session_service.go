// Package app holds Joseph's use cases.
package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// ErrInvalid marks an event that can't be used.
var ErrInvalid = errors.New("invalid event")

const (
	// boardWindow drops sessions silent for a day from the board, which covers
	// machines switched off without a SessionEnd.
	boardWindow   = 24 * time.Hour
	historyPage   = 100
	timelineLimit = 300
)

// SessionService records events and answers the pages.
type SessionService struct {
	repo SessionRepo
	now  func() time.Time

	write sync.Mutex // one event at a time: each is load, apply, save

	mu   sync.Mutex
	subs map[chan struct{}]bool
}

func NewSessionService(repo SessionRepo, now func() time.Time) *SessionService {
	if now == nil {
		now = time.Now
	}
	return &SessionService{repo: repo, now: now, subs: map[chan struct{}]bool{}}
}

// Record folds an event into its session.
func (s *SessionService) Record(ctx context.Context, ev domain.Event) error {
	ev.Normalize()
	if ev.SessionID == "" || ev.Name == "" {
		return fmt.Errorf("%w: session_id and name are required", ErrInvalid)
	}
	return s.change(ctx, ev.SessionID, true, func(v *domain.Session, now time.Time, _ bool) *domain.Entry {
		return v.Apply(ev, now)
	})
}

// Import adds a session from before Joseph was connected. Repeating it changes
// nothing, or brings the session up to date.
func (s *SessionService) Import(ctx context.Context, p domain.Past) error {
	p.Normalize()
	if p.SessionID == "" || p.StartedAt.IsZero() || p.SeenAt.Before(p.StartedAt) || p.SeenAt.After(s.now().Add(time.Hour)) {
		return fmt.Errorf("%w: needs an id, and started_at no later than seen_at", ErrInvalid)
	}
	return s.change(ctx, p.SessionID, true, func(v *domain.Session, _ time.Time, created bool) *domain.Entry {
		return v.Import(p, created)
	})
}

// Close takes a session off the board.
func (s *SessionService) Close(ctx context.Context, id string) error {
	return s.change(ctx, id, false, func(v *domain.Session, now time.Time, _ bool) *domain.Entry { return v.Close(now) })
}

func (s *SessionService) change(ctx context.Context, id string, create bool, f func(v *domain.Session, now time.Time, created bool) *domain.Entry) error {
	s.write.Lock()
	defer s.write.Unlock()
	now := s.now().UTC()
	v, err := s.repo.Get(ctx, id)
	created := create && errors.Is(err, ErrNotFound)
	if created {
		v, err = domain.NewSession(id, now), nil
	}
	if err != nil {
		return err
	}
	entry := f(v, now, created)
	if err := s.repo.Save(ctx, v, entry); err != nil {
		return err
	}
	s.notify()
	return nil
}

// Board returns the open sessions, those needing a person first.
func (s *SessionService) Board(ctx context.Context) ([]*domain.Session, error) {
	list, err := s.repo.ListOpen(ctx, s.now().Add(-boardWindow))
	if err != nil {
		return nil, err
	}
	domain.SortForBoard(list)
	return list, nil
}

// RecentlyClosed returns the last sessions that aren't open.
func (s *SessionService) RecentlyClosed(ctx context.Context, n int) ([]*domain.Session, error) {
	list, _, err := s.History(ctx, time.Time{})
	closed := list[:0]
	for _, v := range list {
		if v.State == domain.StateEnded && len(closed) < n {
			closed = append(closed, v)
		}
	}
	return closed, err
}

// History returns a page of sessions, open or not, last heard from before the
// given time (zero: now), and whether there are older ones.
func (s *SessionService) History(ctx context.Context, before time.Time) (list []*domain.Session, more bool, err error) {
	if before.IsZero() {
		before = s.now().Add(time.Hour)
	}
	list, err = s.repo.ListRecent(ctx, before, historyPage+1)
	if len(list) > historyPage {
		return list[:historyPage], true, err
	}
	return list, false, err
}

// Session returns one session and its timeline, newest entry first.
func (s *SessionService) Session(ctx context.Context, id string) (*domain.Session, []domain.Entry, error) {
	v, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	entries, err := s.repo.Entries(ctx, id, timelineLimit)
	return v, entries, err
}

// Purge forgets sessions not heard from for keep.
func (s *SessionService) Purge(ctx context.Context, keep time.Duration) (int64, error) {
	return s.repo.Purge(ctx, s.now().Add(-keep))
}

// Subscribe returns a channel that receives after every change, and a function
// to stop. Changes that arrive faster than they are read are merged.
func (s *SessionService) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.subs[ch] = true
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

func (s *SessionService) notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
