// Command josephd serves Joseph: the event API and the board.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/build"
	httphandler "github.com/Missions21-Ecosystems/joseph/internal/http"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/config"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/sqlite"
)

func main() {
	if err := run(); err != nil {
		slog.Error("josephd stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := sqlite.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()
	sessions := app.NewSessionService(db.Sessions, nil)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go purge(ctx, sessions, time.Duration(cfg.KeepDays)*24*time.Hour)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httphandler.New(sessions, app.NewControlService(sessions, cfg.Control), cfg.Password, cfg.HookToken, cfg.Name, cfg.Hosts...),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No ReadTimeout or WriteTimeout: both would cut the live streams.
	}
	go func() {
		<-ctx.Done()
		quit, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if srv.Shutdown(quit) != nil {
			srv.Close() // open streams never finish by themselves
		}
	}()
	slog.Info("josephd listening", "addr", cfg.Addr, "runs_sessions", cfg.Control, "version", build.Version, "commit", build.GitCommit)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func purge(ctx context.Context, sessions *app.SessionService, keep time.Duration) {
	for tick := time.NewTicker(time.Hour); ; {
		if n, err := sessions.Purge(ctx, keep); err != nil {
			slog.Error("purge", "err", err)
		} else if n > 0 {
			slog.Info("forgot old sessions", "count", n)
		}
		select {
		case <-ctx.Done():
			tick.Stop()
			return
		case <-tick.C:
		}
	}
}
