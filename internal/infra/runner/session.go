package runner

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// session is one claude process.
type session struct {
	id  string
	cmd *exec.Cmd

	write sync.Mutex
	stdin io.WriteCloser

	mu       sync.Mutex
	busy     bool
	closing  bool
	used     time.Time
	requests []pending
	stops    int
}

type pending struct {
	domain.Request
	input json.RawMessage // goes back to Claude Code as it came
}

// askFirst makes Claude Code ask even where the person's own settings would
// allow: an ask rule wins over any allow rule.
var askFirst = map[domain.Mode][]string{
	domain.ModeAsk:   {"Bash", "PowerShell", "Monitor", "Edit", "Write", "NotebookEdit"},
	domain.ModeEdits: {"Bash", "PowerShell", "Monitor"},
}

func arguments(m domain.Command) []string {
	mode := domain.ParseMode(string(m.Mode))
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--permission-prompt-tool", "stdio", // not in the CLI's documentation; the Agent SDK uses it
		"--permission-mode", map[domain.Mode]string{domain.ModeAsk: "default", domain.ModeEdits: "acceptEdits", domain.ModeAuto: "auto"}[mode]}
	if ask := askFirst[mode]; ask != nil {
		b, _ := json.Marshal(map[string]any{"permissions": map[string]any{"ask": ask}})
		args = append(args, "--settings", string(b))
	}
	if slices.Contains([]string{"opus", "sonnet", "haiku"}, m.Model) {
		args = append(args, "--model", m.Model)
	}
	return args
}

// cleanEnv leaves out what is set when josephctl itself was started from a
// Claude Code session.
func cleanEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "CLAUDECODE=") || strings.HasPrefix(kv, "CLAUDE_CODE_")
	})
}

func (r *Runner) launch(m domain.Command, folder string, which ...string) error {
	r.mu.Lock()
	n := len(r.sessions)
	r.mu.Unlock()
	if n >= maxSessions {
		return fmt.Errorf("Joseph already runs %d sessions here; close one first", n)
	}
	args := append(arguments(m), which...)
	if !r.trusted(folder) {
		// Claude Code doesn't ask about trust in this mode, and a repository's
		// own settings can run commands. So those aren't read.
		args = append(args, "--setting-sources", "user")
	}
	cmd := exec.Command(r.Claude, args...)
	cmd.Dir = folder
	cmd.Env = cleanEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("Claude Code didn't start: %w", err)
	}
	s := &session{id: m.SessionID, cmd: cmd, stdin: stdin, used: time.Now()}
	r.mu.Lock()
	r.sessions[s.id] = s
	r.mu.Unlock()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.listen(s, stdout)
		err := cmd.Wait()
		r.mu.Lock()
		delete(r.sessions, s.id)
		r.mu.Unlock()
		s.mu.Lock()
		closing := s.closing
		s.mu.Unlock()
		if err != nil && !closing {
			r.say(s.id, domain.Message{Problem: true, Ended: true,
				Text: "Claude Code stopped by itself: " + strings.TrimSpace(err.Error()+" "+stderr.String())})
		}
		r.touch()
	}()
	r.touch()
	return s.prompt(m)
}

// tail keeps the end of what a program wrote.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 1000 {
		t.b = bytes.Clone(t.b[len(t.b)-1000:])
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

type output struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
	Parent    string `json:"parent_tool_use_id"`
	Request   struct {
		Subtype     string          `json:"subtype"`
		Tool        string          `json:"tool_name"`
		Input       json.RawMessage `json:"input"`
		Description string          `json:"description"`
	} `json:"request"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func (r *Runner) listen(s *session, stdout io.Reader) {
	in := bufio.NewReaderSize(stdout, 1<<20)
	for {
		raw, err := in.ReadBytes('\n')
		var o output
		if json.Unmarshal(raw, &o) == nil {
			r.hear(s, o)
		}
		if err != nil {
			return
		}
	}
}

func (r *Runner) hear(s *session, o output) {
	switch o.Type {
	case "assistant":
		if o.Parent != "" {
			return // a subagent talking to itself
		}
		s.mu.Lock()
		s.busy = true // also when Claude Code starts a turn by itself
		s.mu.Unlock()
		var parts []struct{ Type, Text string }
		_ = json.Unmarshal(o.Message.Content, &parts)
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				r.say(s.id, domain.Message{Text: p.Text})
			}
		}
	case "control_request":
		if o.Request.Subtype != "can_use_tool" {
			_ = s.send(map[string]any{"type": "control_response", "response": map[string]any{
				"subtype": "error", "request_id": o.RequestID, "error": "not supported"}})
			return
		}
		s.mu.Lock()
		s.requests = append(s.requests, pending{describe(o), o.Request.Input})
		s.mu.Unlock()
	case "control_cancel_request":
		s.take(o.RequestID)
	case "result":
		s.mu.Lock()
		s.busy, s.requests, s.used = false, nil, time.Now()
		s.mu.Unlock()
	default:
		return
	}
	r.touch()
}

// describe shows a person everything they'd be agreeing to. Nothing is masked:
// text made to look like a secret could hide a command. Requests are only ever
// held in memory.
func describe(o output) domain.Request {
	req := domain.Request{ID: o.RequestID, Tool: o.Request.Tool, Summary: domain.Clip(visible(o.Request.Description), 300)}
	var in struct {
		Command   string `json:"command"`
		Path      string `json:"file_path"`
		Old       string `json:"old_string"`
		New       string `json:"new_string"`
		Content   string `json:"content"`
		Plan      string `json:"plan"`
		Questions []struct {
			Question string          `json:"question"`
			Multi    bool            `json:"multiSelect"`
			Options  []domain.Option `json:"options"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(o.Request.Input, &in)
	rest := map[string]json.RawMessage{}
	_ = json.Unmarshal(o.Request.Input, &rest)
	body, shown := "", []string{}
	switch o.Request.Tool {
	case "AskUserQuestion":
		for _, q := range in.Questions {
			req.Questions = append(req.Questions, domain.Question{Question: q.Question, Multi: q.Multi, Options: q.Options})
		}
	case "ExitPlanMode":
		body = in.Plan
	case "Bash", "PowerShell":
		body, shown = in.Command, []string{"command"}
	case "Edit":
		body = in.Path + "\n\n" + prefix("- ", in.Old) + "\n" + prefix("+ ", in.New)
		shown = []string{"file_path", "old_string", "new_string"}
	case "Write":
		body, shown = in.Path+"\n\n"+in.Content, []string{"file_path", "content"}
	}
	if len(shown) > 0 {
		var said string
		if json.Unmarshal(rest["description"], &said) == nil && said == o.Request.Description {
			shown = append(shown, "description")
		}
		for _, k := range shown {
			delete(rest, k)
		}
		for _, k := range slices.Sorted(maps.Keys(rest)) {
			body = k + ": " + string(rest[k]) + "\n" + body
		}
	}
	if body == "" && len(req.Questions) == 0 {
		var b bytes.Buffer
		if json.Indent(&b, o.Request.Input, "", "  ") == nil {
			body = b.String()
		}
	}
	body = visible(body)
	if n := len(body) - maxBody; n > 0 {
		body = fmt.Sprintf("WARNING: too long to show. %d more bytes follow the part below.\n\n%s", n, strings.ToValidUTF8(body[:maxBody], ""))
	}
	req.Body = body
	return req
}

const maxBody = 200_000

// visible spells out characters that could hide or reorder what is shown.
func visible(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c != '\n' && c != '\t' && (unicode.IsControl(c) || unicode.Is(unicode.Cf, c)) {
			fmt.Fprintf(&b, "[U+%04X]", c)
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

func prefix(mark, s string) string {
	if s == "" {
		return mark
	}
	return mark + strings.ReplaceAll(s, "\n", "\n"+mark)
}

func (s *session) state() domain.RunnerSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := domain.RunnerSession{ID: s.id, Busy: s.busy}
	for _, p := range s.requests {
		st.Requests = append(st.Requests, p.Request)
	}
	return st
}

func (s *session) idleFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return 0
	}
	return time.Since(s.used)
}

func (s *session) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.write.Lock()
	defer s.write.Unlock()
	if _, err := s.stdin.Write(append(b, '\n')); err != nil {
		return errors.New("the session has ended; send that again to continue it")
	}
	return nil
}

func (s *session) prompt(m domain.Command) error {
	var content []map[string]any
	for _, img := range m.Images {
		content = append(content, map[string]any{"type": "image",
			"source": map[string]any{"type": "base64", "media_type": img.Type, "data": img.Data}}) // []byte becomes base64
	}
	if m.Text != "" {
		content = append(content, map[string]any{"type": "text", "text": m.Text})
	}
	s.mu.Lock()
	s.busy, s.used = true, time.Now()
	s.mu.Unlock()
	return s.send(map[string]any{"type": "user", "parent_tool_use_id": nil, "session_id": s.id,
		"message": map[string]any{"role": "user", "content": content}})
}

func (s *session) interrupt() error {
	s.mu.Lock()
	s.stops++
	id := fmt.Sprintf("joseph-stop-%d", s.stops)
	s.mu.Unlock()
	return s.send(map[string]any{"type": "control_request", "request_id": id, "request": map[string]any{"subtype": "interrupt"}})
}

func (s *session) take(id string) *pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.requests, func(p pending) bool { return p.ID == id })
	if i < 0 {
		return nil
	}
	p := s.requests[i]
	s.requests = slices.Delete(s.requests, i, i+1)
	return &p
}

func (s *session) decide(m domain.Command) error {
	p := s.take(m.RequestID)
	if p == nil {
		return errors.New("Claude was no longer waiting for that decision")
	}
	answer := map[string]any{"behavior": "deny", "message": "The user refused this."}
	if m.Text != "" {
		answer["message"] = "The user refused this and said: " + m.Text
	}
	if m.Allow {
		input := map[string]json.RawMessage{}
		_ = json.Unmarshal(p.input, &input)
		if m.Answers != nil {
			b, err := json.Marshal(maps.Clone(m.Answers))
			if err != nil {
				return err
			}
			input["answers"] = b
		}
		answer = map[string]any{"behavior": "allow", "updatedInput": input}
	}
	return s.send(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": m.RequestID, "response": answer}})
}

// close lets Claude Code finish properly: it ends when its input does.
func (s *session) close() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.closing = true
	busy := s.busy
	s.mu.Unlock()
	if busy {
		_ = s.interrupt()
	}
	s.write.Lock()
	s.stdin.Close()
	s.write.Unlock()
	time.AfterFunc(5*time.Second, func() { _ = s.cmd.Process.Kill() })
}
