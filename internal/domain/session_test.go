package domain

import (
	"strings"
	"testing"
	"time"
)

type run struct {
	t   *testing.T
	s   *Session
	now time.Time
}

func newRun(t *testing.T) *run {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	return &run{t: t, s: NewSession("a", now), now: now}
}

func (r *run) send(ev Event) *Entry {
	r.now = r.now.Add(time.Second)
	return r.s.Apply(ev, r.now)
}

func (r *run) want(st State, agents int) {
	r.t.Helper()
	if got := r.s.Overall().State; got != st || len(r.s.Agents) != agents {
		r.t.Fatalf("got %s with %d agents, want %s with %d", got, len(r.s.Agents), st, agents)
	}
}

func TestTurn(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "SessionStart", Kind: "startup"})
	r.want(StateIdle, 0)
	r.send(Event{Name: "UserPromptSubmit", Prompt: "fix it"})
	r.want(StateWorking, 0)
	r.send(Event{Name: "PreToolUse", Tool: "Bash", Detail: "go test"})
	r.send(Event{Name: "PermissionRequest", Tool: "Bash", Detail: "go test"})
	r.want(StateWaiting, 0)
	r.send(Event{Name: "PreToolUse", Tool: "Read", Detail: "b.go"})
	r.send(Event{Name: "PostToolUse", Tool: "Read", Detail: "b.go"})
	r.want(StateWaiting, 0) // a parallel call doesn't hide the request
	r.send(Event{Name: "PostToolUse", Tool: "Bash", Detail: "go test"})
	r.want(StateWorking, 0)
	r.send(Event{Name: "Stop", Message: "Fixed."})
	r.want(StateDone, 0)
	r.send(Event{Name: "SessionEnd"})
	r.want(StateEnded, 0)
	r.send(Event{Name: "SessionStart", Kind: "resume"})
	r.want(StateIdle, 0)
	if r.s.EndedAt != nil || r.s.Task != "fix it" {
		t.Fatal("a resumed session should reopen with its task")
	}
}

func TestRefusedPermissionClears(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "PermissionRequest", Tool: "Bash", Detail: "rm x"})
	r.want(StateWaiting, 0)
	r.send(Event{Name: "PostToolBatch"})
	r.want(StateWorking, 0)
}

func TestSubagents(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "SubagentStart", AgentID: "x", AgentType: "Explore"})
	r.send(Event{Name: "SubagentStart", AgentID: "y", AgentType: "Plan"})
	r.send(Event{Name: "PermissionRequest", AgentID: "x", Tool: "Bash", Detail: "rm a"})
	r.want(StateWaiting, 2)
	r.send(Event{Name: "Notification", Kind: "permission_prompt"})
	if r.s.State == StateWaiting {
		t.Fatal("the notification belongs to the subagent, not the main conversation")
	}
	r.send(Event{Name: "PostToolUse", AgentID: "x", Tool: "Bash", Detail: "rm a"})
	// The turn ends while both still run in the background: not finished yet.
	r.send(Event{Name: "Stop", Background: &Background{Agents: 2}})
	r.want(StateWorking, 2)
	r.send(Event{Name: "SubagentStop", AgentID: "x"})
	r.send(Event{Name: "SubagentStop", AgentID: "y"})
	r.want(StateDone, 0)
}

func TestStopClearsLostAgents(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "SubagentStart", AgentID: "x"})
	r.send(Event{Name: "Stop"}) // didn't say
	r.want(StateWorking, 1)
	r.send(Event{Name: "Stop", Background: &Background{Other: 2}})
	r.want(StateDone, 0)
	if r.s.Background != 2 {
		t.Fatal("background shells not counted")
	}
}

func TestOwnTurnsKeepTheTask(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "UserPromptSubmit", Prompt: "write the report"})
	if e := r.send(Event{Name: "UserPromptSubmit"}); e != nil {
		t.Fatal("a turn nobody typed is not a prompt")
	}
	if r.s.Task != "write the report" {
		t.Fatalf("task is now %q", r.s.Task)
	}
	r.want(StateWorking, 0)
}

func TestSessionKeepsItsProjectWhenItMoves(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "PreToolUse", Project: "workspace", Tool: "Bash"})
	r.send(Event{Name: "PreToolUse", Project: "orders", Branch: "master", Tool: "Bash"})
	r.send(Event{Name: "PreToolUse", Project: "mailer", AgentID: "x", Tool: "Bash"})
	if r.s.Project != "workspace" || r.s.CurrentDir != "orders" || r.s.Branch != "master" {
		t.Fatalf("%+v", r.s)
	}
}

func TestCleanPrompt(t *testing.T) {
	for in, want := range map[string]string{
		"plain": "plain",
		"<ide_opened_file>The user opened x</ide_opened_file>now fix it":      "now fix it",
		"<task-notification>\n<task-id>1</task-id>\ndone</task-notification>": "",
		"<pasted_content id=\"7\">\nlog\n</pasted_content id=\"7\">":          "(pasted text)",
		"why does <div>x</div> break":                                         "why does <div>x</div> break",
		"what is <my-tag> for":                                                "what is <my-tag> for",
	} {
		if got := CleanPrompt(in); got != want {
			t.Errorf("CleanPrompt(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMask(t *testing.T) {
	for _, in := range []string{
		"curl -H 'Authorization: Bearer hunter2hunter2'",
		"APP_API_TOKEN=hunter2 make run",
		`{"password": "hunter2 with spaces"}`,
		"mysql --password hunter2 db",
		"git clone https://me:hunter2@example.org/x",
		"export K=sk-ant-hunter2hunter2hunter2",
	} {
		if got := Mask(in); strings.Contains(got, "hunter2") {
			t.Errorf("Mask(%q) = %q", in, got)
		}
	}
	for _, in := range []string{"go test ./internal/token/...", "fix the password page", "docker compose up -d --build"} {
		if got := Mask(in); got != in {
			t.Errorf("Mask(%q) = %q, should be untouched", in, got)
		}
	}
}

func TestAnyEventReopensAClearedSession(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "UserPromptSubmit", Prompt: "x"})
	r.s.Close(r.now)
	r.send(Event{Name: "PreToolUse", AgentID: "x", Tool: "Bash"})
	r.want(StateWorking, 1)
	if r.s.State == StateEnded {
		t.Fatal("back on the board but still closed")
	}
}

func TestPlainText(t *testing.T) {
	in := "**Not yet:** see [docs](a/b.md). | Action | Now | | :- | :- | | Stop | no |"
	if got, want := PlainText(in), "Not yet: see docs. · Action · Now · Stop · no"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
