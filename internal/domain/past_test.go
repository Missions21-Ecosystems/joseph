package domain

import (
	"testing"
	"time"
)

func TestImport(t *testing.T) {
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	p := Past{SessionID: "a", Project: "orders", Title: "Exports", Prompt: "add CSV", StartedAt: day, SeenAt: day.Add(time.Hour)}

	s := NewSession("a", day.Add(48*time.Hour))
	if s.Import(p, true) == nil {
		t.Fatal("a new session should say where it came from")
	}
	if s.State != StateEnded || !s.SeenAt.Equal(p.SeenAt) || !s.EndedAt.Equal(p.SeenAt) || !s.StartedAt.Equal(day) {
		t.Fatalf("%+v", s)
	}
	// Again, after more happened in it and with it still open.
	p.SeenAt, p.Prompt, p.Open = p.SeenAt.Add(time.Hour), "now PDF", true
	if s.Import(p, false) != nil {
		t.Fatal("importing again must not repeat the note")
	}
	if s.Task != "now PDF" || s.State != StateDone || s.EndedAt != nil {
		t.Fatalf("%+v", s)
	}
}

func TestImportLeavesWhatHooksReported(t *testing.T) {
	r := newRun(t)
	r.send(Event{Name: "UserPromptSubmit", Project: "scratchpad", Prompt: "fix it"})
	seen := r.s.SeenAt
	early := r.now.Add(-time.Hour)
	r.s.Import(Past{SessionID: "a", Project: "orders", Title: "Exports", Prompt: "older", StartedAt: early, SeenAt: early}, false)
	r.want(StateWorking, 0)
	if r.s.Task != "fix it" || !r.s.SeenAt.Equal(seen) {
		t.Fatalf("live state changed: %+v", r.s)
	}
	if r.s.Project != "orders" || r.s.Title != "Exports" || !r.s.StartedAt.Equal(early) {
		t.Fatalf("missed the beginning: %+v", r.s)
	}
}
