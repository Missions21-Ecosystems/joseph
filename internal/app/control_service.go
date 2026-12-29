package app

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

var (
	// ErrOffline means the machine's runner isn't connected.
	ErrOffline = errors.New("Joseph's runner on that machine isn't connected")
	// ErrGone means the request was already settled.
	ErrGone = errors.New("Claude is no longer waiting for that")
	// ErrControlOff means Joseph may only watch.
	ErrControlOff = errors.New("Joseph only watches here")
	// ErrUnknownRunner asks a runner to introduce itself again.
	ErrUnknownRunner = errors.New("unknown runner")
)

const (
	pollWait = 25 * time.Second
	offline  = 40 * time.Second // a runner polls more often than this
	lookWait = 8 * time.Second
	stale    = 2 * time.Minute // an undelivered command is dropped after this
)

// ControlService passes what people ask to the runners. Its state is only in
// memory: after a restart the runners report theirs again.
type ControlService struct {
	sessions *SessionService
	on       bool

	mu      sync.Mutex
	runners map[string]*link
	looks   map[string]chan domain.View // by command ID
}

type link struct {
	state domain.Runner
	seen  time.Time
	queue []domain.Command
	wake  chan struct{}
}

// NewControlService: on is false when Joseph can be reached from other
// machines, where one password is too little to guard a shell.
func NewControlService(sessions *SessionService, on bool) *ControlService {
	return &ControlService{sessions: sessions, on: on, runners: map[string]*link{}, looks: map[string]chan domain.View{}}
}

func (c *ControlService) On() bool { return c.on }

// Report replaces what is known about a runner.
func (c *ControlService) Report(host string, r domain.Runner) error {
	if !c.on {
		return ErrControlOff
	}
	c.mu.Lock()
	l := c.runners[host]
	if l == nil {
		l = &link{wake: make(chan struct{}, 1)}
		c.runners[host] = l
	}
	l.state, l.seen = r, c.sessions.now()
	c.mu.Unlock()
	c.sessions.notify()
	return nil
}

// Next waits for a runner's next command. The command stays queued until the
// runner asks again with its ID, so one lost on the way is sent again. It
// returns nil when there is nothing yet.
func (c *ControlService) Next(ctx context.Context, host, done string) (*domain.Command, error) {
	if !c.on {
		return nil, ErrControlOff
	}
	timeout := time.NewTimer(pollWait)
	defer timeout.Stop()
	for {
		c.mu.Lock()
		l := c.runners[host]
		if l == nil {
			c.mu.Unlock()
			return nil, ErrUnknownRunner
		}
		now := c.sessions.now()
		l.seen = now
		l.queue = slices.DeleteFunc(l.queue, func(m domain.Command) bool { return m.ID == done || now.Sub(m.At) > stale })
		if len(l.queue) > 0 {
			m := l.queue[0]
			c.mu.Unlock()
			return &m, nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			return nil, nil
		case <-l.wake:
		}
	}
}

func (c *ControlService) send(host string, m domain.Command) error {
	if !c.on {
		return ErrControlOff
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.runners[host]
	if l == nil || c.sessions.now().Sub(l.seen) > offline {
		return ErrOffline
	}
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	m.At = c.sessions.now()
	l.queue = append(l.queue, m)
	select {
	case l.wake <- struct{}{}:
	default:
	}
	return nil
}

// Machine is a connected runner, for the New session form.
type Machine struct {
	Host      string
	Folders   []string
	Untrusted []string
}

func (m Machine) Trusts(folder string) bool { return !slices.Contains(m.Untrusted, folder) }

// Machines lists the connected runners.
func (c *ControlService) Machines() []Machine {
	c.mu.Lock()
	defer c.mu.Unlock()
	var list []Machine
	for host, l := range c.runners {
		if c.sessions.now().Sub(l.seen) <= offline {
			list = append(list, Machine{host, l.state.Folders, l.state.Untrusted})
		}
	}
	slices.SortFunc(list, func(a, b Machine) int { return strings.Compare(a.Host, b.Host) })
	return list
}

// Running returns the session as its runner reports it, or nil when no runner
// has it, and whether that machine's runner is connected.
func (c *ControlService) Running(host, id string) (running *domain.RunnerSession, connected bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.runners[host]
	if l == nil || c.sessions.now().Sub(l.seen) > offline {
		return nil, false
	}
	for _, s := range l.state.Sessions {
		if s.ID == id {
			return &s, true
		}
	}
	return nil, true
}

func usable(text string, images []domain.Image) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" && len(images) == 0 {
		return "", fmt.Errorf("%w: write something first", ErrInvalid)
	}
	return text, nil
}

// Start opens a new session and returns its ID.
func (c *ControlService) Start(ctx context.Context, host string, m domain.Command) (string, error) {
	text, err := usable(m.Text, m.Images)
	if err != nil {
		return "", err
	}
	known := slices.ContainsFunc(c.Machines(), func(x Machine) bool { return x.Host == host && slices.Contains(x.Folders, m.Folder) })
	if !known {
		return "", fmt.Errorf("%w: choose one of the folders", ErrInvalid)
	}
	m.Kind, m.SessionID, m.Text = domain.CommandStart, uuid.NewString(), text
	// Saved first, so the session exists before its first event arrives.
	err = c.sessions.change(ctx, m.SessionID, true, func(s *domain.Session, now time.Time, _ bool) *domain.Entry {
		return s.Launch(host, path.Base(strings.ReplaceAll(m.Folder, "\\", "/")), firstLine(text), now)
	})
	if err == nil {
		err = c.send(host, m)
	}
	return m.SessionID, err
}

func firstLine(text string) string {
	if text == "" {
		return "(photo)"
	}
	return text
}

// Prompt sends a message to a session, continuing it first if need be.
func (c *ControlService) Prompt(ctx context.Context, id, text string, images []domain.Image, mode domain.Mode) error {
	text, err := usable(text, images)
	if err != nil {
		return err
	}
	return c.toSession(ctx, id, domain.Command{Kind: domain.CommandPrompt, Text: text, Images: images, Mode: mode}, "")
}

// Stop interrupts what a session is doing.
func (c *ControlService) Stop(ctx context.Context, id string) error {
	return c.toSession(ctx, id, domain.Command{Kind: domain.CommandStop}, "You pressed Stop")
}

// Close ends a session Joseph runs. It can be continued later.
func (c *ControlService) Close(ctx context.Context, id string) error {
	return c.toSession(ctx, id, domain.Command{Kind: domain.CommandClose}, "You closed the session")
}

func (c *ControlService) toSession(ctx context.Context, id string, m domain.Command, note string) error {
	s, err := c.sessions.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	m.SessionID = id
	if err := c.send(s.Host, m); err != nil || note == "" {
		return err
	}
	return c.note(ctx, id, domain.EntryYou, note)
}

func (c *ControlService) note(ctx context.Context, id string, kind domain.EntryKind, text string) error {
	return c.sessions.change(ctx, id, false, func(_ *domain.Session, now time.Time, _ bool) *domain.Entry {
		return &domain.Entry{At: now, Kind: kind, Text: text}
	})
}

// Decide settles a request. answers holds one answer per question, in order;
// words is what to tell Claude when refusing.
func (c *ControlService) Decide(ctx context.Context, id, requestID string, allow bool, answers []string, words string) error {
	s, err := c.sessions.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	running, connected := c.Running(s.Host, id)
	if !connected {
		return ErrOffline
	}
	var req *domain.Request
	if running != nil {
		for _, r := range running.Requests {
			if r.ID == requestID {
				req = &r
			}
		}
	}
	if req == nil {
		return ErrGone
	}
	m := domain.Command{Kind: domain.CommandDecide, SessionID: id, RequestID: requestID, Allow: allow, Text: strings.TrimSpace(words)}
	said := m.Text
	if allow && len(req.Questions) > 0 {
		m.Answers = map[string]string{}
		for i, q := range req.Questions {
			if i >= len(answers) || strings.TrimSpace(answers[i]) == "" {
				return fmt.Errorf("%w: answer every question", ErrInvalid)
			}
			m.Answers[q.Question] = answers[i]
		}
		said = strings.Join(answers[:len(req.Questions)], "; ")
	}
	if !c.take(s.Host, id, requestID) {
		return ErrGone // pressed twice, or in two windows
	}
	if err := c.send(s.Host, m); err != nil {
		return err
	}
	return c.sessions.change(ctx, id, false, func(v *domain.Session, now time.Time, _ bool) *domain.Entry {
		return v.Settle(*req, allow, said, now)
	})
}

// take removes a request so it can be settled only once.
func (c *ControlService) take(host, id, requestID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.runners[host]
	if l == nil {
		return false
	}
	for i := range l.state.Sessions {
		s := &l.state.Sessions[i]
		if s.ID != id {
			continue
		}
		n := len(s.Requests)
		s.Requests = slices.DeleteFunc(slices.Clone(s.Requests), func(r domain.Request) bool { return r.ID == requestID })
		return len(s.Requests) < n
	}
	return false
}

// Look asks a runner to read something and waits for the answer.
func (c *ControlService) Look(ctx context.Context, host string, m domain.Command) (domain.View, error) {
	m.Kind, m.ID = domain.CommandLook, uuid.NewString()
	answer := make(chan domain.View, 1)
	c.mu.Lock()
	c.looks[m.ID] = answer
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.looks, m.ID)
		c.mu.Unlock()
	}()
	if err := c.send(host, m); err != nil {
		return domain.View{}, err
	}
	select {
	case v := <-answer:
		return v, nil
	case <-ctx.Done():
		return domain.View{}, ctx.Err()
	case <-time.After(lookWait):
		return domain.View{}, ErrOffline
	}
}

// Answer delivers what a runner read. One nobody waits for any more is dropped.
func (c *ControlService) Answer(id string, v domain.View) error {
	if !c.on {
		return ErrControlOff
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.looks[id]; ch != nil {
		select {
		case ch <- v:
		default:
		}
	}
	return nil
}

// AddMessage puts a runner's message on a session's timeline.
func (c *ControlService) AddMessage(ctx context.Context, id string, m domain.Message) error {
	if !c.on {
		return ErrControlOff
	}
	return c.sessions.change(ctx, id, false, func(s *domain.Session, now time.Time, _ bool) *domain.Entry {
		if m.Ended && s.State != domain.StateEnded {
			s.Close(now)
		}
		kind := domain.EntrySaid
		if m.Problem {
			kind = domain.EntryProblem
		}
		return &domain.Entry{At: now, Kind: kind, Text: domain.ClipText(domain.Mask(m.Text), 20000)}
	})
}
