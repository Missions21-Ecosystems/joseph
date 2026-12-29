package domain

import "time"

// Past is a session read from the files Claude Code keeps on a machine: one
// from before Joseph was connected. The JSON tags are the wire format of
// PUT /api/v1/sessions/{id} (docs/openapi.yaml).
type Past struct {
	SessionID   string    `json:"-"`
	Host        string    `json:"host,omitempty"`
	Project     string    `json:"project,omitempty"`
	CurrentDir  string    `json:"current_dir,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	Title       string    `json:"title,omitempty"`
	Prompt      string    `json:"prompt,omitempty"`
	Model       string    `json:"model,omitempty"`
	LastMessage string    `json:"message,omitempty"`
	StartedAt   time.Time `json:"started_at"`
	SeenAt      time.Time `json:"seen_at"`
	Open        bool      `json:"open"` // Claude Code still has it running
}

// Normalize clips and masks every text field, like Event.Normalize.
func (p *Past) Normalize() {
	for _, f := range []struct {
		s *string
		n int
	}{
		{&p.SessionID, 100}, {&p.Host, 40}, {&p.Project, 80}, {&p.CurrentDir, 80}, {&p.Branch, 100},
		{&p.Title, 120}, {&p.Prompt, 400}, {&p.Model, 60}, {&p.LastMessage, 400},
	} {
		*f.s = Clip(Mask(*f.s), f.n)
	}
}

// Import fills the session from a Past. Once hooks have reported a session
// they know its state better, so then only what they missed is taken: its
// beginning, and a title. created says the session is new to Joseph.
func (s *Session) Import(p Past, created bool) *Entry {
	if p.StartedAt.Before(s.StartedAt) || created {
		s.StartedAt = p.StartedAt
		s.Project = firstOf(p.Project, s.Project)
	}
	if !created && !s.Imported {
		s.Title = firstOf(s.Title, p.Title)
		s.Task = firstOf(s.Task, p.Prompt)
		return nil
	}
	s.Imported = true
	s.Host, s.CurrentDir, s.Branch, s.Model = p.Host, p.CurrentDir, p.Branch, p.Model
	s.Title, s.Task, s.LastMessage = p.Title, p.Prompt, p.LastMessage
	s.SeenAt, s.EndedAt = p.SeenAt, nil
	if p.Open {
		s.Actor = Actor{State: StateDone, Detail: "Your turn", Since: p.SeenAt}
	} else {
		s.EndedAt = &p.SeenAt
		s.Actor = Actor{State: StateEnded, Since: p.SeenAt}
	}
	if !created {
		return nil
	}
	return &Entry{At: p.SeenAt, Kind: EntryNote, Text: "Added from this machine's history. Its earlier steps aren't here."}
}
