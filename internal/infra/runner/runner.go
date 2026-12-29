// Package runner runs Claude Code sessions on this machine for Joseph. It
// talks to Claude Code the way the Agent SDK does: JSON lines on stdin and
// stdout, with permission requests sent to "stdio".
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// ErrUnknownRunner is what an API returns when Joseph has forgotten us.
var ErrUnknownRunner = errors.New("unknown runner")

// API is Joseph's side of the connection.
type API interface {
	Report(ctx context.Context, r domain.Runner) error
	// Next waits for a command; nil means none yet.
	Next(ctx context.Context, done string) (*domain.Command, error)
	AddMessage(ctx context.Context, sessionID string, m domain.Message) error
	Answer(ctx context.Context, commandID string, v domain.View) error
}

const (
	maxSessions = 8
	idleLimit   = 2 * time.Hour // an unused session is closed; it can be continued
)

// Runner holds the sessions it started.
type Runner struct {
	API       API
	Claude    string // path of the claude program
	ClaudeDir string // ~/.claude
	StateFile string // ~/.claude.json, which says what folders are trusted

	mu        sync.Mutex
	folders   []string
	untrusted []string
	sessions  map[string]*session
	changed   chan struct{}
	wg        sync.WaitGroup

	planMu   sync.Mutex
	lastPlan planUse
}

// Run serves Joseph until ctx ends, then closes its sessions.
func (r *Runner) Run(ctx context.Context) error {
	r.sessions, r.changed = map[string]*session{}, make(chan struct{}, 1)
	r.findFolders()
	reported := make(chan struct{})
	go func() { defer close(reported); r.report(ctx) }()
	r.touch()

	done, failing := "", false
	for ctx.Err() == nil {
		m, err := r.API.Next(ctx, done)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if errors.Is(err, ErrUnknownRunner) {
				r.touch()
			} else if !failing {
				slog.Warn("can't reach Joseph; trying again", "err", err)
				failing = true
			}
			sleep(ctx, 2*time.Second)
			continue
		}
		if failing {
			slog.Info("connected to Joseph again")
			failing = false
		}
		if m == nil || m.ID == done {
			continue
		}
		done = m.ID
		if m.Kind == domain.CommandLook {
			go func() { // reading must not hold up a Stop
				if err := r.API.Answer(ctx, m.ID, r.look(ctx, *m)); err != nil && ctx.Err() == nil {
					slog.Warn("view lost", "err", err)
				}
			}()
			continue
		}
		if err := r.do(ctx, *m); err != nil {
			slog.Warn("command failed", "kind", m.Kind, "session", m.SessionID, "err", err)
			r.say(m.SessionID, domain.Message{Problem: true, Ended: m.Kind == domain.CommandStart, Text: err.Error()})
		}
	}
	<-reported
	r.mu.Lock()
	for _, s := range r.sessions {
		s.close()
	}
	r.mu.Unlock()
	r.wg.Wait()
	return nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (r *Runner) touch() {
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

// report tells Joseph what runs here, whenever that changes.
func (r *Runner) report(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			r.findFolders()
			r.closeIdle()
		case <-r.changed:
		}
		if err := r.API.Report(ctx, r.state()); err != nil && ctx.Err() == nil {
			sleep(ctx, 2*time.Second)
			r.touch()
		}
	}
}

func (r *Runner) state() domain.Runner {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := domain.Runner{Folders: r.folders, Untrusted: r.untrusted}
	for _, s := range r.sessions {
		st.Sessions = append(st.Sessions, s.state())
	}
	return st
}

func (r *Runner) closeIdle() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.sessions {
		if s.idleFor() > idleLimit {
			s.close()
		}
	}
}

func (r *Runner) say(id string, m domain.Message) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.API.AddMessage(ctx, id, m); err != nil {
		slog.Warn("message lost", "session", id, "err", err)
	}
}

func (r *Runner) get(id string) *session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessions[id]
}

func (r *Runner) do(ctx context.Context, m domain.Command) error {
	s := r.get(m.SessionID)
	switch m.Kind {
	case domain.CommandStart:
		r.mu.Lock()
		ok := slices.Contains(r.folders, m.Folder)
		r.mu.Unlock()
		if !ok {
			return errors.New("that folder isn't one a session may start in")
		}
		return r.launch(m, m.Folder, "--session-id", m.SessionID)
	case domain.CommandPrompt:
		if s != nil {
			return s.prompt(m)
		}
		return r.resume(ctx, m)
	}
	if s == nil {
		return errors.New("Joseph isn't running that session")
	}
	switch m.Kind {
	case domain.CommandStop:
		return s.interrupt()
	case domain.CommandDecide:
		return s.decide(m)
	case domain.CommandClose:
		s.close()
		return nil
	}
	return fmt.Errorf("this josephctl doesn't know %q; install the current one", m.Kind)
}

// resume continues a conversation nobody has open.
func (r *Runner) resume(ctx context.Context, m domain.Command) error {
	file, err := r.transcript(m.SessionID)
	if err != nil {
		return fmt.Errorf("%w, so it can't be continued", err)
	}
	open, err := OpenSessions(ctx, r.Claude)
	if err != nil {
		return fmt.Errorf("couldn't check whether this session is open elsewhere, so nothing was sent: %w", err)
	}
	if open[m.SessionID] {
		return errors.New("This session is still open in VS Code or a terminal. Close it there, then send again. Nothing was sent.")
	}
	folder := sessionFolder(file)
	if _, err := os.Stat(folder); err != nil {
		return errors.New("the folder this session worked in is gone")
	}
	return r.launch(m, folder, "--resume", m.SessionID)
}

// OpenSessions asks Claude Code which sessions are running on this machine.
func OpenSessions(ctx context.Context, claude string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, claude, "agents", "--json").Output()
	if err != nil {
		return nil, err
	}
	var list []struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, err
	}
	open := map[string]bool{}
	for _, s := range list {
		open[s.SessionID] = true
	}
	return open, nil
}

// findFolders lists where sessions have been started before, and the
// repositories directly inside those folders.
func (r *Runner) findFolders() {
	home, _ := os.UserHomeDir()
	files, _ := filepath.Glob(filepath.Join(r.ClaudeDir, "projects", "*", "*.jsonl"))
	found := map[string]bool{}
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), "agent-") {
			continue
		}
		d := sessionFolder(f)
		if d == "" || found[d] || strings.HasPrefix(d, os.TempDir()) {
			continue
		}
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			continue
		}
		found[d] = true
		if d == home {
			continue
		}
		inside, _ := filepath.Glob(filepath.Join(d, "*", ".git"))
		for _, g := range inside {
			found[filepath.Dir(g)] = true
		}
	}
	list := make([]string, 0, len(found))
	for d := range found {
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b string) int { // the whole home folder last
		if (a == home) != (b == home) {
			if a == home {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	untrusted := slices.DeleteFunc(slices.Clone(list), r.trusted)
	r.mu.Lock()
	r.folders, r.untrusted = list, untrusted
	r.mu.Unlock()
}

// sessionFolder is the folder a session file belongs to: Claude Code names the
// file's directory after it.
func sessionFolder(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	want, first := filepath.Base(filepath.Dir(file)), ""
	dec := json.NewDecoder(f)
	for range 2000 {
		var l struct {
			CWD string `json:"cwd"`
		}
		if dec.Decode(&l) != nil {
			break
		}
		if l.CWD == "" {
			continue
		}
		if slug(l.CWD) == want {
			return l.CWD
		}
		if first == "" {
			first = l.CWD
		}
	}
	return first
}

func slug(dir string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			return c
		}
		return '-'
	}, dir)
}

// FindClaude returns the claude program's full path.
func FindClaude() (string, error) {
	p, err := exec.LookPath("claude")
	if err != nil {
		return "", errors.New("can't find the claude program")
	}
	p, err = filepath.Abs(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("can't find the claude program")
	}
	return p, err
}
