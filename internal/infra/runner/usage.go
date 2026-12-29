package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/claudehook"
)

// usage puts together what Claude Code says about the plan and what its files
// on this machine add up to.
func (r *Runner) usage(ctx context.Context, session string) domain.View {
	plan := make(chan planUse, 1)
	go func() { plan <- r.plan(ctx) }()
	now := time.Now()
	u := claudehook.Tally(claudehook.Replies(r.ClaudeDir, now.AddDate(0, 0, -7), session), session, now)
	p := <-plan
	u.Limits, u.Notes, u.Problem = p.limits, p.notes, p.problem
	return domain.View{Usage: u}
}

type planUse struct {
	limits         []domain.Limit
	notes, problem string
	at             time.Time
}

// plan asks Claude Code itself with its /usage command, which spends no
// tokens. Joseph never touches the sign-in it uses.
func (r *Runner) plan(ctx context.Context) planUse {
	r.planMu.Lock()
	defer r.planMu.Unlock()
	if time.Since(r.lastPlan.at) < 30*time.Second {
		return r.lastPlan
	}
	p := planUse{at: time.Now()}
	text, err := r.askUsage(ctx)
	if err != nil {
		p.problem = "Claude Code didn't answer /usage."
	} else if p.limits, p.notes = claudehook.Limits(text); len(p.limits) == 0 && p.notes == "" {
		p.problem = "Claude Code had nothing to say about your plan."
	}
	r.lastPlan = p
	return p
}

func (r *Runner) askUsage(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	// Without hooks and a saved file, so asking doesn't show up as a session.
	cmd := exec.CommandContext(ctx, r.Claude, "-p", "/usage", "--output-format", "json",
		"--no-session-persistence", "--settings", `{"disableAllHooks":true}`)
	cmd.Dir, cmd.Env = filepath.Dir(r.ClaudeDir), cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return resultText(out)
}

// resultText finds the result, whether the output is one object or a list.
func resultText(out []byte) (string, error) {
	type message struct {
		Type   string `json:"type"`
		Result string `json:"result"`
		Failed bool   `json:"is_error"`
	}
	var one message
	list := []message{}
	if json.Unmarshal(out, &one) == nil {
		list = append(list, one)
	} else if err := json.Unmarshal(out, &list); err != nil {
		return "", err
	}
	for _, m := range list {
		if m.Type == "result" && !m.Failed {
			return m.Result, nil
		}
	}
	return "", errors.New("no result")
}
