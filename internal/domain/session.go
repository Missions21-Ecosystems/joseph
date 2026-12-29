package domain

import (
	"fmt"
	"slices"
	"time"
)

// State says who has to act next.
type State string

const (
	StateWaiting State = "waiting" // blocked on a person
	StateDone    State = "done"    // finished its turn
	StateWorking State = "working"
	StateIdle    State = "idle"  // open, nothing asked yet
	StateEnded   State = "ended" // closed
)

// Actor is one thread of work: the main conversation or a subagent.
type Actor struct {
	State   State
	Detail  string
	Since   time.Time
	Pending string // the call a waiting actor is blocked on
}

func (a *Actor) set(st State, detail string, now time.Time) {
	if a.State != st {
		a.State, a.Since = st, now
	}
	a.Detail, a.Pending = detail, ""
}

// Agent is a subagent of a session.
type Agent struct {
	ID, Type string
	Actor
}

// Session is one Claude Code session.
type Session struct {
	ID          string
	Host        string
	Project     string // where it started
	CurrentDir  string // where it is working now
	Branch      string
	Title       string
	Task        string // the last thing a person asked
	Model       string
	LastMessage string
	Background  int // shells and the like still running after the turn
	Actor           // the main conversation
	Agents      []Agent

	StartedAt time.Time
	SeenAt    time.Time
	EndedAt   *time.Time
	Imported  bool // known only from Claude Code's files, no event yet
}

// EntryKind sorts timeline entries for display.
type EntryKind string

const (
	EntryPrompt  EntryKind = "prompt"
	EntryTool    EntryKind = "tool"
	EntryWaiting EntryKind = "waiting"
	EntryDone    EntryKind = "done"
	EntryProblem EntryKind = "problem"
	EntryNote    EntryKind = "note"
	EntrySaid    EntryKind = "said" // Claude's words in full, in a session Joseph runs
	EntryYou     EntryKind = "you"  // what a person did in Joseph
)

// Entry is one line of a session's timeline.
type Entry struct {
	ID    string // unique within the session
	At    time.Time
	Kind  EntryKind
	Agent string // subagent type; empty for the main conversation
	Text  string
}

// NewSession starts a session at its first event, whichever that is: Joseph
// may be switched on while sessions are already running.
func NewSession(id string, now time.Time) *Session {
	return &Session{ID: id, StartedAt: now, SeenAt: now, Actor: Actor{State: StateIdle, Since: now}}
}

// Apply folds one event into the session. It returns the timeline entry the
// event deserves, or nil when it says nothing new.
func (s *Session) Apply(ev Event, now time.Time) *Entry {
	s.SeenAt, s.Imported = now, false
	s.describe(ev)

	if ev.Name == "SessionEnd" {
		s.Agents, s.Background, s.EndedAt = nil, 0, &now
		s.Actor.set(StateEnded, "", now)
		return &Entry{At: now, Kind: EntryNote, Text: "Session closed"}
	}
	if s.State == StateEnded { // resumed, or cleared from the board too soon
		s.EndedAt = nil
		s.Actor.set(StateIdle, "Open again", now)
	}

	if ev.Name == "SubagentStop" {
		return s.agentStopped(ev, now)
	}

	who, agentType := &s.Actor, ""
	if ev.AgentID != "" {
		a := s.agent(ev, now)
		who, agentType = &a.Actor, a.Type
	}
	entry := func(k EntryKind, text string) *Entry {
		return &Entry{At: now, Kind: k, Agent: agentType, Text: text}
	}

	switch ev.Name {
	case "SessionStart":
		if ev.Kind == "compact" { // happens in the middle of a turn
			return entry(EntryNote, "Conversation compacted")
		}
		s.Agents, s.Background = nil, 0
		s.Actor.set(StateIdle, "Ready for a task", now)
		return entry(EntryNote, "Session started")
	case "UserPromptSubmit":
		who.set(StateWorking, "Thinking", now)
		// Empty when Claude Code started the turn itself.
		if ev.Prompt == "" {
			return nil
		}
		s.Task, s.LastMessage = ev.Prompt, ""
		return entry(EntryPrompt, ev.Prompt)
	case "PreToolUse":
		switch {
		case ev.Tool == "AskUserQuestion":
			return s.block(who, "Question: "+ev.Detail, ev, now, entry)
		case ev.Tool == "ExitPlanMode":
			return s.block(who, "Has a plan for you to approve", ev, now, entry)
		case who.State != StateWaiting: // a parallel call must not hide a request
			who.set(StateWorking, ev.call(), now)
		}
		return entry(EntryTool, ev.call())
	case "PostToolUse", "PostToolUseFailure":
		if who.State != StateWaiting || who.Pending == ev.call() {
			who.set(StateWorking, "Thinking", now)
		}
		if ev.Name == "PostToolUseFailure" {
			return entry(EntryProblem, "Failed: "+ev.call())
		}
	case "PostToolBatch": // every call is settled, refused ones included
		who.set(StateWorking, "Thinking", now)
	case "PermissionRequest":
		if who.State == StateWaiting && who.Pending == ev.call() {
			return nil // the question or plan already shown
		}
		return s.block(who, "Approve "+ev.call(), ev, now, entry)
	case "PermissionDenied":
		return entry(EntryProblem, "Auto mode refused "+ev.call())
	case "Notification":
		return s.notified(ev, now, entry)
	case "Stop":
		if ev.AgentID != "" {
			return nil
		}
		if ev.Background != nil {
			s.Background = ev.Background.Other
			if ev.Background.Agents == 0 {
				s.Agents = nil // clears any whose stop was never reported
			}
		}
		s.LastMessage = ev.Message
		s.Actor.set(StateDone, "Your turn", now)
		return entry(EntryDone, firstOf(ev.Message, "Finished"))
	case "StopFailure":
		who.set(StateWaiting, "Stopped on an error: "+firstOf(ev.Message, ev.Kind, "unknown"), now)
		return entry(EntryProblem, who.Detail)
	case "Interrupt":
		s.Agents = nil
		s.Actor.set(StateIdle, "Interrupted", now)
		return entry(EntryNote, "Interrupted")
	}
	return nil
}

// Close takes a session off the board by hand, for one whose machine died
// before it could say goodbye. Any later event brings it back.
func (s *Session) Close(now time.Time) *Entry {
	s.Agents, s.Background, s.EndedAt = nil, 0, &now
	s.Actor.set(StateEnded, "", now)
	return &Entry{At: now, Kind: EntryNote, Text: "Cleared from the board"}
}

func (s *Session) describe(ev Event) {
	keep := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	keep(&s.Host, ev.Host)
	keep(&s.Title, ev.Title)
	if ev.AgentID == "" {
		keep(&s.Model, ev.Model)
		if ev.Project != "" {
			s.CurrentDir, s.Branch = ev.Project, ev.Branch
		}
	}
	if s.Project == "" {
		s.Project = ev.Project
	}
}

func (s *Session) agent(ev Event, now time.Time) *Agent {
	i := slices.IndexFunc(s.Agents, func(a Agent) bool { return a.ID == ev.AgentID })
	if i < 0 {
		i = len(s.Agents)
		s.Agents = append(s.Agents, Agent{ID: ev.AgentID, Type: "subagent",
			Actor: Actor{State: StateWorking, Detail: "Starting", Since: now}})
	}
	if ev.AgentType != "" {
		s.Agents[i].Type = ev.AgentType
	}
	return &s.Agents[i]
}

func (s *Session) agentStopped(ev Event, now time.Time) *Entry {
	i := slices.IndexFunc(s.Agents, func(a Agent) bool { return a.ID == ev.AgentID })
	if i < 0 {
		return nil // Claude Code's own helpers stop without ever starting
	}
	kind := s.Agents[i].Type
	s.Agents = slices.Delete(s.Agents, i, i+1)
	return &Entry{At: now, Kind: EntryDone, Agent: kind, Text: firstOf(ev.Message, "Finished")}
}

func (s *Session) block(who *Actor, detail string, ev Event, now time.Time, entry func(EntryKind, string) *Entry) *Entry {
	who.set(StateWaiting, detail, now)
	who.Pending = ev.call()
	return entry(EntryWaiting, detail)
}

func (s *Session) notified(ev Event, now time.Time, entry func(EntryKind, string) *Entry) *Entry {
	switch ev.Kind {
	case "permission_prompt":
		// Doesn't say which agent it is for, and PermissionRequest normally
		// got here first. Only trust it when nothing else could own it.
		if len(s.Agents) > 0 || s.State == StateWaiting {
			return nil
		}
		s.Actor.set(StateWaiting, "Needs your approval", now)
	case "elicitation_dialog", "elicitation_url_dialog", "agent_needs_input":
		s.Actor.set(StateWaiting, "Needs your input", now)
	case "quota_auto_resume_stale", "quota_auto_resume_disabled":
		s.Actor.set(StateWaiting, "Paused at the usage limit", now)
	case "idle_prompt":
		if s.State == StateWorking { // its Stop never arrived
			s.Actor.set(StateDone, "Your turn", now)
		}
		return nil
	default:
		return nil
	}
	return entry(EntryWaiting, s.Detail)
}

// Overall is the state of the whole card: anyone waiting on a person wins,
// then anyone still working.
func (s *Session) Overall() Actor {
	c := s.Actor
	for _, a := range s.Agents {
		switch {
		case a.State == StateWaiting && c.State != StateWaiting:
			c = Actor{State: StateWaiting, Since: a.Since, Detail: "A subagent needs you"}
		case a.State == StateWorking && (c.State == StateDone || c.State == StateIdle):
			c = Actor{State: StateWorking, Since: a.Since, Detail: plural(len(s.Agents), "subagent") + " still running"}
		}
	}
	return c
}

var rank = map[State]int{StateWaiting: 0, StateDone: 1, StateWorking: 2, StateIdle: 3, StateEnded: 4}

// SortForBoard puts what needs a person first and, within a state, whatever
// has been there longest.
func SortForBoard(list []*Session) {
	slices.SortFunc(list, func(a, b *Session) int {
		x, y := a.Overall(), b.Overall()
		if d := rank[x.State] - rank[y.State]; d != 0 {
			return d
		}
		if d := x.Since.Compare(y.Since); d != 0 {
			return d
		}
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
}

func firstOf(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
