// Package claudehook turns the JSON Claude Code gives a hook into the small
// event Joseph shows. It runs in josephctl, on the machine with the session.
package claudehook

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// Events are the hook events Joseph listens to.
var Events = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PermissionDenied",
	"PostToolUse", "PostToolUseFailure", "PostToolBatch", "Notification",
	"SubagentStart", "SubagentStop", "Stop", "StopFailure", "Interrupt", "SessionEnd",
}

// payload lists only the fields used; everything else is dropped on decode.
// https://code.claude.com/docs/en/hooks.md
type payload struct {
	SessionID        string                     `json:"session_id"`
	Name             string                     `json:"hook_event_name"`
	CWD              string                     `json:"cwd"`
	AgentID          string                     `json:"agent_id"`
	AgentType        string                     `json:"agent_type"`
	SessionTitle     string                     `json:"session_title"`
	Model            string                     `json:"model"`
	Prompt           string                     `json:"prompt"`
	ToolName         string                     `json:"tool_name"`
	ToolInput        map[string]json.RawMessage `json:"tool_input"`
	Source           string                     `json:"source"`
	NotificationType string                     `json:"notification_type"`
	Error            string                     `json:"error"`
	LastMessage      string                     `json:"last_assistant_message"`
	BackgroundTasks  *[]struct {
		Type string `json:"type"`
	} `json:"background_tasks"`
}

// Decode reads one hook payload.
func Decode(r io.Reader, host string) (domain.Event, error) {
	var p payload
	if err := json.NewDecoder(r).Decode(&p); err != nil {
		return domain.Event{}, err
	}
	ev := domain.Event{
		SessionID: p.SessionID, Name: p.Name, Host: host,
		AgentID: p.AgentID, AgentType: p.AgentType,
		Title: p.SessionTitle, Model: p.Model,
		Prompt: domain.CleanPrompt(p.Prompt), Message: p.LastMessage,
		Kind: p.Source + p.NotificationType + p.Error, // an event has at most one
	}
	ev.Project, ev.Branch = locate(p.CWD)
	if p.ToolName != "" {
		ev.Tool, ev.Detail = toolName(p.ToolName), toolDetail(p.ToolInput, p.CWD)
	}
	if p.BackgroundTasks != nil {
		ev.Background = &domain.Background{}
		for _, t := range *p.BackgroundTasks {
			if t.Type == "subagent" || t.Type == "teammate" {
				ev.Background.Agents++
			} else {
				ev.Background.Other++
			}
		}
	}
	ev.Normalize()
	return ev, nil
}

// toolName makes mcp__server__do_thing readable.
func toolName(s string) string {
	if rest, ok := strings.CutPrefix(s, "mcp__"); ok {
		return strings.Replace(rest, "__", " ", 1)
	}
	return s
}

// toolDetail picks the one input that says what a call is about.
func toolDetail(in map[string]json.RawMessage, cwd string) string {
	text := func(key string) string {
		var s string
		_ = json.Unmarshal(in[key], &s)
		return s
	}
	var ask []struct {
		Question string `json:"question"`
	}
	if json.Unmarshal(in["questions"], &ask) == nil && len(ask) > 0 {
		return ask[0].Question
	}
	for _, key := range []string{"description", "command", "file_path", "notebook_path", "pattern", "query", "url", "skill"} {
		s := text(key)
		if s == "" {
			continue
		}
		if strings.HasSuffix(key, "_path") {
			if rel, err := filepath.Rel(cwd, s); err == nil && !strings.HasPrefix(rel, "..") {
				return rel
			}
		}
		return s
	}
	return ""
}

// locate names the repository a folder belongs to and its branch. A worktree
// reports the repository it came from. Outside git it is the folder's name.
func locate(dir string) (project, branch string) {
	if dir == "" {
		return "", ""
	}
	for d := dir; ; d = filepath.Dir(d) {
		dotGit := filepath.Join(d, ".git")
		if info, err := os.Stat(dotGit); err == nil {
			project, gitDir := filepath.Base(d), dotGit
			if !info.IsDir() { // a worktree: "gitdir: <repo>/.git/worktrees/<name>"
				b, _ := os.ReadFile(dotGit)
				gitDir = strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
				if repo, _, ok := strings.Cut(filepath.ToSlash(gitDir), "/.git/worktrees/"); ok {
					project = filepath.Base(repo)
				}
			}
			head, _ := os.ReadFile(filepath.Join(gitDir, "HEAD"))
			ref, onBranch := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
			if !onBranch {
				ref = ""
			}
			return project, ref
		}
		if d == filepath.Dir(d) {
			return filepath.Base(dir), ""
		}
	}
}
