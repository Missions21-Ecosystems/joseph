package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/runner"
)

func runnerCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("use josephctl runner install, uninstall or run")
	}
	switch args[0] {
	case "run":
		return runRunner(args[1:])
	case "install":
		return installRunner()
	case "uninstall":
		return uninstallRunner()
	}
	return fmt.Errorf("unknown: runner %s", args[0])
}

// onlyHere refuses a Joseph on another machine: whoever controls that Joseph,
// or the network in between, could run commands here.
func onlyHere(c config) error {
	u, err := url.Parse(c.URL)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("the runner only works with a Joseph on this machine, not %s", u.Hostname())
	}
	return nil
}

type client struct {
	config
	host string
}

func (c client) Report(ctx context.Context, r domain.Runner) error {
	return send(c.config, http.MethodPut, "/api/v1/runners/"+url.PathEscape(c.host), r, 5*time.Second)
}

func (c client) AddMessage(_ context.Context, id string, m domain.Message) error {
	return send(c.config, http.MethodPost, "/api/v1/sessions/"+url.PathEscape(id)+"/messages", m, 5*time.Second)
}

func (c client) Answer(_ context.Context, id string, v domain.View) error {
	return send(c.config, http.MethodPost, "/api/v1/runners/"+url.PathEscape(c.host)+"/views/"+url.PathEscape(id), v, 10*time.Second)
}

func (c client) Next(ctx context.Context, done string) (*domain.Command, error) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.URL+"/api/v1/runners/"+url.PathEscape(c.host)+"/next?done="+url.QueryEscape(done), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		var m domain.Command
		return &m, json.NewDecoder(res.Body).Decode(&m)
	case http.StatusNoContent:
		return nil, nil
	case http.StatusNotFound:
		return nil, runner.ErrUnknownRunner
	}
	return nil, fmt.Errorf("Joseph answered %s", res.Status)
}

func runRunner(args []string) error {
	set := flag.NewFlagSet("run", flag.ExitOnError)
	claude := set.String("claude", "", "the claude program (default: the one on PATH)")
	_ = set.Parse(args)
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if err := onlyHere(c); err != nil {
		return err
	}
	if *claude == "" {
		if *claude, err = runner.FindClaude(); err != nil {
			return err
		}
	}
	dir, err := claudeDir()
	if err != nil {
		return err
	}
	state := filepath.Join(dir, ".claude.json")
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		state = dir + ".json" // ~/.claude.json, beside ~/.claude
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Println("Running Claude Code sessions for Joseph at", c.URL)
	return (&runner.Runner{API: client{c, hostname()}, Claude: *claude, ClaudeDir: dir, StateFile: state}).Run(ctx)
}

const unitName = "joseph-runner.service"

func unitPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "systemd", "user", unitName), err
}

func systemctl(args ...string) error {
	cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// installRunner sets the runner up as a service of this user, not of root.
func installRunner() error {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return errors.New("this system has no systemd; keep \"josephctl runner run\" open in a terminal instead")
	}
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if err := onlyHere(c); err != nil {
		return err
	}
	claude, err := runner.FindClaude()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quote := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s) + `"`
	}
	unit := "[Unit]\nDescription=Runs Claude Code sessions for Joseph\n\n[Service]\n" +
		"ExecStart=" + strings.ReplaceAll(quote(exe), "$", "$$") + " runner run -claude " + strings.ReplaceAll(quote(claude), "$", "$$") + "\n" +
		// Claude's commands need the same programs as in a terminal.
		"Environment=" + quote("PATH="+os.Getenv("PATH")) + "\n" +
		"Restart=always\nRestartSec=5\nKillMode=mixed\nTimeoutStopSec=15\n\n[Install]\nWantedBy=default.target\n"
	p, err := unitPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(unit), 0o644); err != nil {
		return err
	}
	for _, a := range [][]string{{"daemon-reload"}, {"enable", "--quiet", unitName}, {"restart", unitName}} {
		if err := systemctl(a...); err != nil {
			return fmt.Errorf("systemctl %s: %w", a[0], err)
		}
	}
	fmt.Println("The runner is on and starts when you sign in. To remove it: josephctl runner uninstall")
	return nil
}

func uninstallRunner() error {
	p, err := unitPath()
	if err != nil {
		return err
	}
	if err := systemctl("disable", "--now", unitName); err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	fmt.Println("The runner is off and removed.")
	return systemctl("daemon-reload")
}
