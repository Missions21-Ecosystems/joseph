package claudehook

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeKeepsLittle(t *testing.T) {
	ev, err := Decode(strings.NewReader(`{"session_id":"a","hook_event_name":"PostToolUse","cwd":"/nowhere/app",
		"tool_name":"Edit","tool_input":{"file_path":"/nowhere/app/internal/x.go","new_string":"PRIVATE"},
		"tool_response":{"content":"PRIVATE"}}`), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if ev.Project != "app" || ev.Tool != "Edit" || ev.Detail != "internal/x.go" || ev.Host != "laptop" {
		t.Fatalf("%+v", ev)
	}
	if b, _ := json.Marshal(ev); strings.Contains(string(b), "PRIVATE") {
		t.Fatalf("file contents would leave the machine: %s", b)
	}
}

func TestDecodeDetails(t *testing.T) {
	for in, want := range map[string]string{
		`"tool_name":"Bash","tool_input":{"command":"TOKEN=hunter2 make"}`:                     "Bash: TOKEN=••• make",
		`"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which one?"}]}`: "AskUserQuestion: Which one?",
		`"tool_name":"mcp__easel__chart","tool_input":{"rows":[1]}`:                            "easel chart: ",
	} {
		ev, err := Decode(strings.NewReader(`{"session_id":"a","hook_event_name":"PreToolUse",`+in+`}`), "")
		if err != nil {
			t.Fatal(err)
		}
		if got := ev.Tool + ": " + ev.Detail; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	ev, _ := Decode(strings.NewReader(`{"session_id":"a","hook_event_name":"Stop","background_tasks":[{"type":"shell"},{"type":"subagent"}]}`), "")
	if ev.Background == nil || ev.Background.Agents != 1 || ev.Background.Other != 1 {
		t.Fatalf("%+v", ev.Background)
	}
	if ev, _ = Decode(strings.NewReader(`{"session_id":"a","hook_event_name":"Stop"}`), ""); ev.Background != nil {
		t.Fatal("not told is not the same as none")
	}
}

func TestLocate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	root := t.TempDir()
	repo, tree := filepath.Join(root, "orders"), filepath.Join(root, "orders-wt", "alerts")
	for _, args := range [][]string{
		{"init", "-q", "-b", "master", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.org", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "worktree", "add", "-q", "-b", "feat/alerts", tree},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	sub := filepath.Join(repo, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{sub: "orders master", tree: "orders feat/alerts", root: filepath.Base(root) + " "} {
		if p, b := locate(dir); p+" "+b != want {
			t.Errorf("locate(%s) = %q %q, want %q", dir, p, b, want)
		}
	}
}

func TestConnectKeepsEverythingElse(t *testing.T) {
	before := `{
  "zebra": "<b> & co",
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "say done && true"
          }
        ]
      }
    ]
  },
  "alpha": 1
}
`
	once, err := Connect([]byte(before), "/home/me/.local/bin/josephctl")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(once), "josephctl"); n != len(Events) {
		t.Fatalf("%d hooks added, want %d", n, len(Events))
	}
	twice, err := Connect(once, "/elsewhere/josephctl")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(twice), "josephctl"); n != len(Events) {
		t.Fatalf("connecting again left %d hooks", n)
	}
	after, err := Disconnect(twice)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != before {
		t.Fatalf("connect then disconnect changed the settings:\n%s", after)
	}
	if _, err := Connect([]byte("{broken"), "josephctl"); err == nil {
		t.Fatal("broken settings should be refused, not overwritten")
	}
}
