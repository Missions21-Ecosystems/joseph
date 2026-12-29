// Package config reads Joseph's settings from the environment.
package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr      string
	DBPath    string
	Password  string // for people, on the sign-in page
	HookToken string // for machines, on /api/v1/events
	KeepDays  int
	Name      string   // greets the person in the Agents view
	Hosts     []string // public names Joseph answers to, besides local ones
	Control   bool     // may run sessions: only when no other machine can reach Joseph
}

func Load() (Config, error) {
	bind := or("JOSEPH_BIND", "127.0.0.1")
	addr := or("JOSEPH_ADDR", net.JoinHostPort(bind, "10031"))
	c := Config{
		// In Docker this is every address inside the container, and Compose
		// publishes it on JOSEPH_BIND.
		Addr: addr,
		// An address open to others counts as private only when JOSEPH_BIND
		// says outright that it is published on this machine alone.
		Control:   loopback(bind) && (loopback(addr) || os.Getenv("JOSEPH_BIND") != ""),
		Hosts:     strings.Fields(strings.ReplaceAll(os.Getenv("JOSEPH_HOST"), ",", " ")),
		DBPath:    or("JOSEPH_DB_PATH", "joseph.db"),
		Password:  os.Getenv("JOSEPH_PASSWORD"),
		HookToken: os.Getenv("JOSEPH_HOOK_TOKEN"),
		Name:      os.Getenv("JOSEPH_NAME"),
	}
	if len(c.Password) < 8 {
		return c, fmt.Errorf("JOSEPH_PASSWORD needs at least 8 characters")
	}
	if len(c.HookToken) < 24 {
		return c, fmt.Errorf("JOSEPH_HOOK_TOKEN needs at least 24 characters (make env creates one)")
	}
	if c.Password == c.HookToken {
		return c, fmt.Errorf("JOSEPH_PASSWORD and JOSEPH_HOOK_TOKEN must differ: every connected machine holds the token")
	}
	var err error
	if c.KeepDays, err = strconv.Atoi(or("JOSEPH_KEEP_DAYS", "365")); err != nil || c.KeepDays < 1 {
		return c, fmt.Errorf("JOSEPH_KEEP_DAYS must be a whole number of days, 1 or more")
	}
	return c, nil
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func or(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
