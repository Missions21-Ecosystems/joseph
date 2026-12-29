package claudehook

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// Transcripts lists the session files under Claude Code's config folder.
// Files named agent-… belong to subagents, not sessions.
func Transcripts(claudeDir string) ([]string, error) {
	all, err := filepath.Glob(filepath.Join(claudeDir, "projects", "*", "*.jsonl"))
	var files []string
	for _, f := range all {
		if !strings.HasPrefix(filepath.Base(f), "agent-") {
			files = append(files, f)
		}
	}
	return files, err
}

// line lists the only transcript fields read. The format is Claude Code's own
// and undocumented, so anything missing is simply left blank.
type line struct {
	Type        string    `json:"type"`
	Timestamp   time.Time `json:"timestamp"`
	CWD         string    `json:"cwd"`
	Branch      string    `json:"gitBranch"`
	Sidechain   bool      `json:"isSidechain"`
	Meta        bool      `json:"isMeta"`
	AITitle     string    `json:"aiTitle"`
	CustomTitle string    `json:"customTitle"`
	LastPrompt  string    `json:"lastPrompt"`
	Origin      struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// ReadTranscript summarises one session file. ok is false for a file in which
// Claude never answered, such as one left by /clear.
func ReadTranscript(path, host string) (p domain.Past, ok bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return p, false, err
	}
	defer f.Close()
	p, ok, err = summarise(f)
	p.SessionID, p.Host = strings.TrimSuffix(filepath.Base(path), ".jsonl"), host
	p.Normalize()
	return p, ok, err
}

func summarise(r io.Reader) (p domain.Past, ok bool, err error) {
	var aiTitle, customTitle, lastPrompt, typed string
	in := bufio.NewReaderSize(r, 1<<20)
	for {
		// Not a Scanner: a line holding an image can be many megabytes.
		raw, readErr := in.ReadBytes('\n')
		var l line
		// A line that doesn't parse is still being written, or new to us.
		if wanted(raw) && json.Unmarshal(raw, &l) == nil && !l.Sidechain {
			switch l.Type {
			case "ai-title":
				aiTitle = l.AITitle
			case "custom-title":
				customTitle = l.CustomTitle
			case "last-prompt":
				keep(&lastPrompt, domain.CleanPrompt(l.LastPrompt))
			case "user", "assistant":
				if l.CWD != "" {
					if p.Project == "" {
						p.Project, _ = locate(l.CWD)
					}
					p.CurrentDir, _ = locate(l.CWD)
					p.Branch = l.Branch
				}
				if !l.Timestamp.IsZero() {
					if p.StartedAt.IsZero() {
						p.StartedAt = l.Timestamp
					}
					p.SeenAt = l.Timestamp
				}
				said := text(l.Message.Content)
				if l.Type == "assistant" {
					ok = true
					if !strings.HasPrefix(l.Message.Model, "<") { // <synthetic>: not a model
						keep(&p.Model, l.Message.Model)
						keep(&p.LastMessage, said)
					}
				} else if !l.Meta && (l.Origin.Kind == "" || l.Origin.Kind == "human") {
					keep(&typed, domain.CleanPrompt(said))
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return p, false, readErr
		}
	}
	if p.Branch == "HEAD" { // what Claude Code writes outside a branch
		p.Branch = ""
	}
	p.Title = cmp.Or(customTitle, aiTitle)
	p.Prompt = cmp.Or(lastPrompt, typed)
	return p, ok && !p.SeenAt.IsZero(), nil
}

// wanted skips most of a file without parsing it.
func wanted(raw []byte) bool {
	for _, t := range []string{`"user"`, `"assistant"`, `"ai-title"`, `"custom-title"`, `"last-prompt"`} {
		if bytes.Contains(raw, []byte(t)) {
			return true
		}
	}
	return false
}

func keep(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

// text returns what was written in a message, leaving out tool calls, tool
// results and thinking.
func text(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(content, &parts)
	var out []string
	for _, p := range parts {
		if p.Type == "text" {
			out = append(out, p.Text)
		}
	}
	return strings.Join(out, " ")
}
