// Command demo serves Joseph with invented sessions, to try the pages or take
// screenshots. It listens on this computer only, runs no Claude Code, reads
// none of your files and forgets everything when it stops.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
	httphandler "github.com/Missions21-Ecosystems/joseph/internal/http"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/sqlite"
)

const (
	addr     = "127.0.0.1:10039"
	password = "demo-only"
	host     = "laptop"
	root     = "/home/sam/projects/"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "joseph-demo")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := sqlite.Open(filepath.Join(dir, "demo.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	var back time.Duration // how long ago the next event happened
	sessions := app.NewSessionService(db.Sessions, func() time.Time { return time.Now().Add(-back) })
	if err := fill(sessions, func(d time.Duration) { back = d }); err != nil {
		return err
	}
	back = 0
	control := app.NewControlService(sessions, true)
	if err := control.Report(host, machine); err != nil {
		return err
	}
	go pretend(control)

	fmt.Printf("Joseph's demo is at http://%s/agents\nPassword: %s\n", addr, password)
	return http.ListenAndServe(addr, httphandler.New(sessions, control, password, "demo-token-nobody-needs-it", "Sam"))
}

// pretend stands in for josephctl's runner.
func pretend(control *app.ControlService) {
	ctx, done := context.Background(), ""
	for {
		m, err := control.Next(ctx, host, done)
		if err != nil {
			log.Print(err)
			return
		}
		if m == nil {
			continue
		}
		done = m.ID
		if m.Kind == domain.CommandLook {
			_ = control.Answer(m.ID, look(*m))
			continue
		}
		_ = control.AddMessage(ctx, m.SessionID, domain.Message{Text: "This is the demo, so nothing really runs."})
	}
}
