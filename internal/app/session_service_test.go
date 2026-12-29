package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/sqlite"
)

func TestRestartKeepsTheBoard(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "joseph.db")
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	open := func() (*app.SessionService, func()) {
		db, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return app.NewSessionService(db.Sessions, clock), func() { db.Close() }
	}
	svc, done := open()
	for _, ev := range []domain.Event{
		{SessionID: "a", Name: "UserPromptSubmit", Project: "orders", Prompt: "fix it"},
		{SessionID: "a", Name: "SubagentStart", AgentID: "x", AgentType: "Explore"},
		{SessionID: "a", Name: "PermissionRequest", AgentID: "x", Tool: "Bash", Detail: "ls"},
		{SessionID: "b", Name: "Stop", Project: "mailer"},
	} {
		if err := svc.Record(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	done()

	svc, done = open()
	defer done()
	board, err := svc.Board(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(board) != 2 || board[0].ID != "a" || board[0].Overall().State != domain.StateWaiting || board[0].Agents[0].Pending != "Bash: ls" {
		t.Fatalf("board after restart: %+v", board)
	}
	_, entries, err := svc.Session(ctx, "a")
	if err != nil || len(entries) != 2 || entries[0].Kind != domain.EntryWaiting {
		t.Fatalf("timeline %+v, %v", entries, err)
	}

	if err := svc.Close(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if board, _ = svc.Board(ctx); len(board) != 1 {
		t.Fatal("a closed session should leave the board")
	}
	if err := svc.Close(ctx, "nope"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("got %v", err)
	}

	now = now.Add(25 * time.Hour)
	if board, _ = svc.Board(ctx); len(board) != 0 {
		t.Fatal("a session silent for a day should leave the board")
	}
	if n, err := svc.Purge(ctx, 24*time.Hour); err != nil || n != 2 {
		t.Fatalf("purged %d, %v", n, err)
	}
}

func TestRecordRefusesNamelessEvents(t *testing.T) {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := app.NewSessionService(db.Sessions, nil).Record(context.Background(), domain.Event{Name: "Stop"}); !errors.Is(err, app.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}
