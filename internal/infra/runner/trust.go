package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// trusted says whether the person accepted Claude Code's trust question for a
// folder. The rules are Claude Code's own: in a repository its root counts, and
// a folder outside one is covered by a trusted parent.
func (r *Runner) trusted(folder string) bool {
	var state struct {
		Projects map[string]struct {
			Trusted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	b, err := os.ReadFile(r.StateFile)
	if err != nil || json.Unmarshal(b, &state) != nil {
		return false
	}
	folder = filepath.Clean(folder)
	if root := repository(folder); root != "" {
		return state.Projects[root].Trusted
	}
	for d := folder; ; d = filepath.Dir(d) {
		if state.Projects[d].Trusted {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

// repository is the root of the repository a folder is in, or empty. For a
// worktree it is the main checkout.
func repository(folder string) string {
	for d := folder; ; d = filepath.Dir(d) {
		git := filepath.Join(d, ".git")
		if info, err := os.Stat(git); err == nil {
			if info.IsDir() {
				return d
			}
			b, _ := os.ReadFile(git)
			dir := strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
			main, name, ok := strings.Cut(dir, "/.git/worktrees/")
			// The main checkout must know this worktree, or any repository
			// could claim to belong to a trusted one.
			back, err := os.ReadFile(filepath.Join(dir, "gitdir"))
			if ok && filepath.IsAbs(main) && !strings.Contains(name, "/") && err == nil && strings.TrimSpace(string(back)) == git {
				return main
			}
			return d
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}
