// Command josephctl connects a machine's Claude Code sessions to Joseph.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/build"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/claudehook"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/runner"
)

const usage = `josephctl connects this machine's Claude Code sessions to Joseph.

  josephctl connect -url http://pi:10031   add the hooks; asks for the hook token
  josephctl test                           check that Joseph answers
  josephctl import                         add the sessions already on this machine
  josephctl runner install                 let Joseph run sessions on this machine
  josephctl runner uninstall               take that back
  josephctl disconnect                     remove the hooks
  josephctl hook                           what the hooks run; reads stdin
  josephctl version
`

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "hook":
		// Always succeeds and prints nothing: Joseph being down must never
		// disturb a session, and stdout can end up in Claude's context.
		runHook()
	case "connect":
		err = connect(os.Args[2:])
	case "disconnect":
		err = changeSettings(claudehook.Disconnect)
	case "import":
		err = importHistory()
	case "runner":
		err = runnerCommand(os.Args[2:])
	case "test":
		err = test()
	case "version":
		fmt.Println(build.Version, build.GitCommit)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "josephctl:", err)
		os.Exit(1)
	}
}

// config lives in its own private file rather than in Claude Code's settings
// "env", which every command Claude runs would inherit.
type config struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "joseph", "hook.json"), err
}

func loadConfig() (config, error) {
	var c config
	p, err := configPath()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return c, errors.New("not connected yet: run josephctl connect")
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

func post(c config, ev domain.Event, timeout time.Duration) error {
	return send(c, http.MethodPost, "/api/v1/events", ev, timeout)
}

func send(c config, method, path string, v any, timeout time.Duration) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusUnauthorized:
		return errors.New("Joseph refused the hook token")
	default:
		return fmt.Errorf("Joseph answered %s", res.Status)
	}
}

// After a failure, hooks stay quiet this long, so an unreachable Joseph costs
// one short wait now and then instead of one per tool call.
const quiet = 30 * time.Second

func runHook() {
	c, err := loadConfig()
	if err != nil {
		return
	}
	down := ""
	if dir, err := os.UserCacheDir(); err == nil {
		down = filepath.Join(dir, "joseph", "down")
		if info, err := os.Stat(down); err == nil && time.Since(info.ModTime()) < quiet {
			return
		}
	}
	ev, err := claudehook.Decode(io.LimitReader(os.Stdin, 64<<20), hostname())
	if err != nil {
		return
	}
	if post(c, ev, 700*time.Millisecond) != nil && down != "" {
		_ = os.MkdirAll(filepath.Dir(down), 0o700)
		_ = os.WriteFile(down, nil, 0o600)
	}
}

func hostname() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	return h
}

func test() error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	// Nameless, so a right token gets a 400 and nothing is recorded.
	err = post(c, domain.Event{}, 5*time.Second)
	if err != nil && strings.Contains(err.Error(), "400") {
		fmt.Println("Joseph answers at", c.URL, "and accepts the hook token.")
		return nil
	}
	if err == nil {
		err = errors.New("unexpected answer: is that address Joseph's?")
	}
	return err
}

func connect(args []string) error {
	set := flag.NewFlagSet("connect", flag.ExitOnError)
	addr := set.String("url", "", "Joseph's address, such as http://pi:10031")
	_ = set.Parse(args)
	if !strings.HasPrefix(*addr, "http://") && !strings.HasPrefix(*addr, "https://") {
		return errors.New("give Joseph's address, such as -url http://pi:10031")
	}
	// Not a flag: flags show in the process list and shell history.
	token := os.Getenv("JOSEPH_HOOK_TOKEN")
	if token == "" {
		fmt.Fprint(os.Stderr, "Hook token (JOSEPH_HOOK_TOKEN from Joseph's .env): ")
		if _, err := fmt.Scanln(&token); err != nil {
			return errors.New("no token given")
		}
	}
	p, err := configPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(config{URL: strings.TrimRight(*addr, "/"), Token: token}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := writePrivate(p, append(b, '\n')); err != nil {
		return err
	}
	if err := test(); err != nil {
		return fmt.Errorf("%w (no hooks were added)", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return changeSettings(func(old []byte) ([]byte, error) { return claudehook.Connect(old, exe) })
}

// claudeDir is where Claude Code keeps its settings and session files.
func claudeDir() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".claude"), err
}

// importHistory sends a summary of every session Claude Code still has here.
func importHistory() error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	dir, err := claudeDir()
	if err != nil {
		return err
	}
	files, err := claudehook.Transcripts(dir)
	if err != nil {
		return err
	}
	open := openSessions()
	added, empty, failed, stillOpen := 0, 0, 0, 0
	for _, f := range files {
		p, ok, err := claudehook.ReadTranscript(f, hostname())
		if err == nil && !ok {
			empty++
			continue
		}
		if err == nil {
			p.Open = open[p.SessionID]
			err = send(c, http.MethodPut, "/api/v1/sessions/"+url.PathEscape(p.SessionID), p, 10*time.Second)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", filepath.Base(f), err)
			failed++
			continue
		}
		added++
		if p.Open {
			stillOpen++
		}
	}
	fmt.Printf("%d sessions sent to Joseph, %d of them open now. %d empty ones skipped.\n", added, stillOpen, empty)
	if failed > 0 {
		return fmt.Errorf("%d could not be sent", failed)
	}
	return nil
}

// openSessions asks Claude Code which sessions are running. Without an answer
// they all count as closed, until their next event says otherwise.
func openSessions() map[string]bool {
	claude, err := runner.FindClaude()
	var open map[string]bool
	if err == nil {
		open, err = runner.OpenSessions(context.Background(), claude)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Couldn't ask Claude Code which sessions are open; adding them all as closed.")
	}
	return open
}

// changeSettings edits Claude Code's user settings and keeps a copy.
func changeSettings(change func([]byte) ([]byte, error)) error {
	dir, err := claudeDir()
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "settings.json")
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real // the rename below would replace a link instead of its target
	}
	old, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	updated, err := change(old)
	if err != nil {
		return fmt.Errorf("%s was left alone: %w", p, err)
	}
	if bytes.Equal(old, updated) {
		fmt.Println("Nothing to change in", p)
		return nil
	}
	if len(old) > 0 {
		if err := writePrivate(p+".before-joseph", old); err != nil {
			return err
		}
	}
	if err := writePrivate(p, updated); err != nil {
		return err
	}
	fmt.Println("Updated", p, "(the previous version is beside it as settings.json.before-joseph).")
	fmt.Println("New Claude Code sessions pick this up.")
	return nil
}

// writePrivate replaces a file in one step, readable only by its owner.
func writePrivate(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".joseph-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
