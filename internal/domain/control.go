package domain

import (
	"strings"
	"time"
)

// A Runner is josephctl on a machine, running Claude Code sessions for Joseph.
// These types are the wire format between the two (docs/openapi.yaml).
type Runner struct {
	Folders   []string        `json:"folders"`             // where a new session may start
	Untrusted []string        `json:"untrusted,omitempty"` // of those, not trusted in Claude Code: started without their own settings
	Sessions  []RunnerSession `json:"sessions"`
}

// RunnerSession is a session the runner has running.
type RunnerSession struct {
	ID       string    `json:"id"`
	Busy     bool      `json:"busy"`
	Requests []Request `json:"requests,omitempty"`
}

// Request is something Claude can't go on without: a permission, an answer or
// a plan to approve.
type Request struct {
	ID        string     `json:"id"`
	Tool      string     `json:"tool"`
	Summary   string     `json:"summary,omitempty"`
	Body      string     `json:"body,omitempty"` // the whole command, change or plan
	Questions []Question `json:"questions,omitempty"`
}

type Question struct {
	Question string   `json:"question"`
	Multi    bool     `json:"multi,omitempty"`
	Options  []Option `json:"options,omitempty"`
}

type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Plan says the request is a plan to approve.
func (r Request) Plan() bool { return r.Tool == "ExitPlanMode" }

// CommandKind says what a person asked of a runner.
type CommandKind string

const (
	CommandStart  CommandKind = "start"
	CommandPrompt CommandKind = "prompt" // continues the session first if it isn't running
	CommandStop   CommandKind = "stop"
	CommandDecide CommandKind = "decide"
	CommandClose  CommandKind = "close"
	CommandLook   CommandKind = "look" // read something; answered with a View
)

// Mode is how much a session asks before acting.
type Mode string

const (
	ModeAsk   Mode = "ask"   // before every command and every edit
	ModeEdits Mode = "edits" // before every command
	ModeAuto  Mode = "auto"  // Claude Code's auto mode, with the person's own settings
)

// ParseMode falls back to the strictest.
func ParseMode(s string) Mode {
	if m := Mode(s); m == ModeEdits || m == ModeAuto {
		return m
	}
	return ModeAsk
}

// Command is one thing a person asked a runner to do.
type Command struct {
	ID        string            `json:"id"`
	Kind      CommandKind       `json:"kind"`
	SessionID string            `json:"session_id"`
	Folder    string            `json:"folder,omitempty"`
	Model     string            `json:"model,omitempty"`
	Mode      Mode              `json:"mode,omitempty"`
	Text      string            `json:"text,omitempty"`
	Images    []Image           `json:"images,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
	Allow     bool              `json:"allow,omitempty"`
	Answers   map[string]string `json:"answers,omitempty"` // question → answer
	Look      LookKind          `json:"look,omitempty"`
	Path      string            `json:"path,omitempty"` // inside the folder, or a file's full path
	At        time.Time         `json:"-"`
}

type Image struct {
	Type string `json:"type"` // image/png and the like
	Data []byte `json:"data"` // base64 on the wire
}

// LookKind says what to read. Views are shown and forgotten, never stored.
type LookKind string

const (
	LookConversation LookKind = "conversation"
	LookChanges      LookKind = "changes"
	LookFiles        LookKind = "files"
	LookFile         LookKind = "file" // Path is absolute
	LookUsage        LookKind = "usage"
)

// View is a runner's answer to a look.
type View struct {
	Problem string  `json:"problem,omitempty"`
	Folder  string  `json:"folder,omitempty"`
	Entries []Entry `json:"entries,omitempty"`
	Earlier bool    `json:"earlier,omitempty"` // the conversation started before the first entry
	Files   []File  `json:"files,omitempty"`
	Diff    string  `json:"diff,omitempty"`
	Text    string  `json:"text,omitempty"`    // a file's contents
	Clipped bool    `json:"clipped,omitempty"` // only its beginning
	Image   *Image  `json:"image,omitempty"`
	Usage   *Usage  `json:"usage,omitempty"`
}

// Usage is how much of the plan is used, and the tokens Claude Code's files on
// the machine account for.
type Usage struct {
	Limits  []Limit  `json:"limits,omitempty"`
	Notes   string   `json:"notes,omitempty"`   // the rest of what /usage says
	Problem string   `json:"problem,omitempty"` // why there are no limits
	Days    []Tokens `json:"days"`              // the last seven, newest first
	Models  []Tokens `json:"models"`
	Session *Tokens  `json:"session,omitempty"`
}

type Limit struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Note    string `json:"note,omitempty"`
}

type Tokens struct {
	Name     string `json:"name,omitempty"`
	Requests int    `json:"requests"`
	Output   int64  `json:"output"`
	Input    int64  `json:"input"`  // new to the model
	Cached   int64  `json:"cached"` // read again from the cache
}

func (t *Tokens) Add(o Tokens) {
	t.Requests += o.Requests
	t.Output += o.Output
	t.Input += o.Input
	t.Cached += o.Cached
}

// File is one name in a folder.
type File struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir,omitempty"`
	New  bool   `json:"new,omitempty"` // in Changes: not yet known to git
}

// Message is what a runner adds to a session's timeline.
type Message struct {
	Text    string `json:"text"`
	Problem bool   `json:"problem,omitempty"` // something went wrong; otherwise Claude said it
	Ended   bool   `json:"ended,omitempty"`   // the session is no longer running
}

// Launch readies a session Joseph is about to start, before its first event.
func (s *Session) Launch(host, project, prompt string, now time.Time) *Entry {
	s.Host, s.Project, s.CurrentDir, s.Task = host, project, project, Clip(Mask(prompt), 400)
	s.Title = Clip(s.Task, 80)
	s.SeenAt = now
	s.Actor.set(StateWorking, "Starting", now)
	return &Entry{At: now, Kind: EntryNote, Text: "Started from Joseph"}
}

// Settle records a person's decision on a request. Claude Code reports no
// event for one, so this is what turns the card from "Needs you" to working.
func (s *Session) Settle(r Request, allow bool, answers string, now time.Time) *Entry {
	who := &s.Actor
	if who.State != StateWaiting {
		for i := range s.Agents {
			if s.Agents[i].State == StateWaiting && strings.HasPrefix(s.Agents[i].Pending, r.Tool) {
				who = &s.Agents[i].Actor
				break
			}
		}
	}
	doing := firstOf(who.Pending, r.Tool)
	who.set(StateWorking, "Thinking", now)
	text := "You refused " + doing
	switch {
	case allow && len(r.Questions) > 0:
		text = "You answered: " + answers
	case allow && r.Plan():
		text = "You approved the plan"
	case allow:
		text = "You approved " + doing
		who.Detail = doing
	case len(r.Questions) > 0:
		text = "You skipped the question"
	case r.Plan():
		text = "You sent the plan back"
	}
	if !allow && answers != "" {
		text += ": " + answers
	}
	return &Entry{At: now, Kind: EntryYou, Text: Clip(Mask(text), 400)}
}
