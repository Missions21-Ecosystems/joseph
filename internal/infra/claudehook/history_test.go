package claudehook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTranscript(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) string {
		p := filepath.Join(dir, "projects", "x", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	full := put("a.jsonl", `{"type":"user","cwd":"/nowhere/orders","gitBranch":"master","timestamp":"2026-12-01T09:00:00.5Z","message":{"content":"<ide_opened_file>x</ide_opened_file>add CSV with TOKEN=hunter2"}}
{"type":"assistant","timestamp":"2026-12-01T09:01:00Z","message":{"model":"claude-opus-5-5","content":[{"type":"thinking","thinking":"PRIVATE"},{"type":"text","text":"Done."},{"type":"tool_use","input":{"x":"PRIVATE"}}]}}
{"type":"user","timestamp":"2026-12-01T09:02:00Z","message":{"content":[{"type":"tool_result","content":"PRIVATE"}]}}
{"type":"user","timestamp":"2026-12-01T09:02:30Z","origin":{"kind":"task-notification"},"message":{"content":"PRIVATE"}}
{"type":"assistant","isSidechain":true,"timestamp":"2026-12-01T09:09:00Z","message":{"model":"claude-haiku-5-5","content":[{"type":"text","text":"PRIVATE"}]}}
{"type":"assistant","timestamp":"2026-12-01T09:03:00Z","message":{"model":"<synthetic>","content":[{"type":"text","text":"API error"}]}}
{"type":"ai-title","aiTitle":"Export to CSV"}
{"type":"assistant","mess`)
	put("agent-1.jsonl", "{}")
	cleared := put("b.jsonl", `{"type":"user","timestamp":"2026-12-01T09:00:00Z","message":{"content":"<command-name>/clear</command-name>"}}`)

	files, err := Transcripts(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("%v, %v", files, err)
	}
	p, ok, err := ReadTranscript(full, "desk")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if p.SessionID != "a" || p.Project != "orders" || p.Branch != "master" || p.Title != "Export to CSV" || p.Model != "claude-opus-5-5" ||
		p.Prompt != "add CSV with TOKEN=•••" || p.LastMessage != "Done." || p.StartedAt.Minute() != 0 || p.SeenAt.Minute() != 3 {
		t.Fatalf("%+v", p)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "PRIVATE") {
		t.Fatalf("too much would be sent: %s", b)
	}
	if _, ok, _ := ReadTranscript(cleared, ""); ok {
		t.Fatal("a session with no answer should be skipped")
	}
}
