package domain

// Event is one Claude Code hook event, already trimmed to what Joseph shows.
// josephctl builds it on the machine where Claude Code runs, so prompts, file
// contents and command output never cross the network. The JSON tags are the
// wire format of POST /api/v1/events (docs/openapi.yaml).
type Event struct {
	SessionID string `json:"session_id"`
	Name      string `json:"name"` // Claude Code's hook_event_name
	Host      string `json:"host,omitempty"`
	Project   string `json:"project,omitempty"` // repository or folder name
	Branch    string `json:"branch,omitempty"`
	AgentID   string `json:"agent_id,omitempty"` // set when a subagent sent it
	AgentType string `json:"agent_type,omitempty"`
	Title     string `json:"title,omitempty"`
	Model     string `json:"model,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Detail    string `json:"detail,omitempty"`  // what the tool call is about
	Kind      string `json:"kind,omitempty"`    // notification type, start source, or error type
	Message   string `json:"message,omitempty"` // Claude's closing words

	// Background work still running when a turn ends. Nil when Claude Code
	// didn't say, which is not the same as none.
	Background *Background `json:"background,omitempty"`
}

// Background counts the work a finished turn left running.
type Background struct {
	Agents int `json:"agents"`
	Other  int `json:"other"` // shells, monitors, workflows
}

// Normalize clips and masks every text field. josephctl has done this already;
// the server repeats it because anything holding the token can post.
func (e *Event) Normalize() {
	for _, f := range []struct {
		s *string
		n int
	}{
		{&e.SessionID, 100}, {&e.Name, 60}, {&e.Host, 40}, {&e.Project, 80}, {&e.Branch, 100},
		{&e.AgentID, 100}, {&e.AgentType, 60}, {&e.Title, 120}, {&e.Model, 60},
		{&e.Prompt, 400}, {&e.Tool, 80}, {&e.Detail, 200}, {&e.Kind, 60}, {&e.Message, 400},
	} {
		*f.s = Clip(Mask(*f.s), f.n)
	}
}

// call names the tool call for display, and to match a permission request with
// the result that settles it.
func (e *Event) call() string {
	switch {
	case e.Tool == "":
		return e.Detail
	case e.Detail == "":
		return e.Tool
	default:
		return e.Tool + ": " + e.Detail
	}
}
