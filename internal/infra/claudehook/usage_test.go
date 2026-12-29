package claudehook

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsage(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	reply := func(id, session, model, at, out string) string {
		return `{"type":"assistant","sessionId":"` + session + `","timestamp":"` + at + `","message":{"id":"` + id + `","model":"` + model +
			`","usage":{"input_tokens":1,"output_tokens":` + out + `,"cache_creation_input_tokens":9,"cache_read_input_tokens":100}}}` + "\n"
	}
	write := func(name, text string) {
		p := filepath.Join(dir, "projects", "x", name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	first := reply("m1", "a", "opus", "2026-12-28T10:00:00Z", "5")
	write("a.jsonl", first+reply("m1", "a", "opus", "2026-12-28T10:00:01Z", "50")+"broken\n"+
		reply("m2", "a", "opus", "2026-11-01T10:00:00Z", "7")+reply("m3", "a", "<synthetic>", "2026-12-28T10:00:00Z", "0"))
	write("b.jsonl", first+reply("m4", "b", "haiku", "2026-12-27T10:00:00Z", "3")) // a copy of a's start
	write("a/subagents/agent-1.jsonl", reply("m5", "a", "haiku", "2026-12-28T10:00:00Z", "1"))

	u := Tally(Replies(dir, now.AddDate(0, 0, -7), "a"), "a", now)
	if s := u.Session; s == nil || s.Requests != 3 || s.Output != 58 || s.Input != 30 || s.Cached != 300 {
		t.Fatalf("session: %+v", s)
	}
	if len(u.Days) != 7 || u.Days[0].Output != 51 || u.Days[1].Output != 3 || u.Days[2].Requests != 0 {
		t.Fatalf("days: %+v", u.Days)
	}
	if len(u.Models) != 2 || u.Models[0].Name != "opus" || u.Models[0].Output != 50 || u.Models[1].Requests != 2 {
		t.Fatalf("models: %+v", u.Models)
	}
}

func TestLimits(t *testing.T) {
	limits, notes := Limits("You use a plan\n\nCurrent session: 3% used · 25m of 5h · resets 2:40am\nCurrent week (all models): 100% used\n\nTips\n  75%  Start fresh")
	if len(limits) != 2 || limits[0].Percent != 3 || limits[0].Note != "25m of 5h · resets 2:40am" || limits[1].Name != "Current week (all models)" {
		t.Fatalf("%+v", limits)
	}
	if notes != "You use a plan\n\n\nTips\n  75%  Start fresh" {
		t.Fatalf("%q", notes)
	}
}
