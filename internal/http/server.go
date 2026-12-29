// Package httphandler serves the event API and the server-rendered pages.
package httphandler

import (
	"embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/build"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

//go:embed static
var staticFS embed.FS

type server struct {
	sessions *app.SessionService
	control  *app.ControlService
	auth     *auth
	token    string
	name     string
}

// New returns Joseph's handler.
func New(sessions *app.SessionService, control *app.ControlService, password, hookToken, name string, hosts ...string) http.Handler {
	s := &server{sessions: sessions, control: control, auth: newAuth(password, hookToken), token: hookToken, name: name}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("POST /api/v1/events", s.recordEvent)
	mux.HandleFunc("PUT /api/v1/sessions/{id}", s.importSession)
	mux.HandleFunc("PUT /api/v1/runners/{host}", s.runnerReport)
	mux.HandleFunc("GET /api/v1/runners/{host}/next", s.runnerNext)
	mux.HandleFunc("POST /api/v1/runners/{host}/views/{command}", s.runnerView)
	mux.HandleFunc("POST /api/v1/sessions/{id}/messages", s.runnerMessage)
	mux.Handle("GET /static/", cached(http.FileServerFS(staticFS)))

	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)

	mux.HandleFunc("GET /{$}", s.auth.require(s.board))
	mux.HandleFunc("GET /stream", s.auth.require(s.boardStream))
	mux.HandleFunc("GET /history", s.auth.require(s.history))
	mux.HandleFunc("GET /sessions/{id}", s.auth.require(s.session))
	mux.HandleFunc("GET /sessions/{id}/stream", s.auth.require(s.sessionStream))
	mux.HandleFunc("POST /sessions/{id}/clear", s.auth.require(s.clearSession))
	mux.HandleFunc("GET /agents", s.auth.require(s.agents))
	mux.HandleFunc("GET /agents/stream", s.auth.require(s.agentsStream))
	mux.HandleFunc("GET /agents/files", s.auth.require(s.files))
	mux.HandleFunc("GET /agents/usage", s.auth.require(s.usage))
	mux.HandleFunc("GET /agents/{id}/usage", s.auth.require(s.usage))
	mux.HandleFunc("GET /agents/docs", s.auth.require(s.docs))
	mux.HandleFunc("GET /agents/raw", s.auth.require(s.raw))
	mux.HandleFunc("GET /agents/{id}/docs", s.auth.require(s.docs))
	mux.HandleFunc("GET /agents/{id}/raw", s.auth.require(s.raw))
	mux.HandleFunc("GET /agents/{id}", s.auth.require(s.agent))
	mux.HandleFunc("GET /agents/{id}/stream", s.auth.require(s.agentStream))
	mux.HandleFunc("GET /agents/{id}/changes", s.auth.require(s.changes))
	mux.HandleFunc("GET /agents/{id}/files", s.auth.require(s.files))
	mux.HandleFunc("POST /new", s.auth.require(s.start))
	mux.HandleFunc("POST /sessions/{id}/prompt", s.auth.require(s.prompt))
	mux.HandleFunc("POST /sessions/{id}/stop", s.auth.require(s.stop))
	mux.HandleFunc("POST /sessions/{id}/close", s.auth.require(s.close))
	mux.HandleFunc("POST /sessions/{id}/requests/{request}", s.auth.require(s.decide))

	// Refuses form posts coming from another site; josephctl sends no Origin.
	return headers(knownHost(hosts, http.NewCrossOriginProtection().Handler(mux)))
}

// knownHost refuses requests for a name that isn't Joseph's: a website can
// point its own name at 127.0.0.1 to reach what only this machine can.
func knownHost(hosts []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
		local := net.ParseIP(host) != nil || !strings.Contains(host, ".")
		for _, end := range []string{".localhost", ".local", ".lan", ".home.arpa", ".internal"} {
			local = local || strings.HasSuffix(host, end)
		}
		if !local && !slices.ContainsFunc(hosts, func(h string) bool { return strings.EqualFold(h, host) }) {
			http.Error(w, "Joseph doesn't answer to this name. Set JOSEPH_HOST if it should.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		// Datastar evaluates its attributes with Function(), hence unsafe-eval.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-eval'; style-src 'self'; img-src 'self' blob:; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// cached is safe for a long time because every link to a static file carries
// the version (?v=…).
func cached(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") == assetVersion {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	status, code := "ok", http.StatusOK
	if _, err := s.sessions.Board(r.Context()); err != nil {
		status, code = "database unavailable", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status, "version": build.Version, "commit": build.GitCommit})
}

func (s *server) recordEvent(w http.ResponseWriter, r *http.Request) {
	var ev domain.Event
	s.accept(w, r, 64<<10, &ev, func() error { return s.sessions.Record(r.Context(), ev) })
}

func (s *server) importSession(w http.ResponseWriter, r *http.Request) {
	var p domain.Past
	s.accept(w, r, 64<<10, &p, func() error {
		p.SessionID = r.PathValue("id")
		return s.sessions.Import(r.Context(), p)
	})
}

// accept checks the hook token, reads the JSON body into v and calls save.
func (s *server) accept(w http.ResponseWriter, r *http.Request, limit int64, v any, save func() error) {
	if !s.machine(w, r) {
		return
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request body"})
		return
	}
	switch err := save(); {
	case errors.Is(err, app.ErrInvalid):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, app.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, app.ErrControlOff):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case err != nil:
		slog.Error("save", "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// machine checks the hook token and answers when it is wrong.
func (s *server) machine(w http.ResponseWriter, r *http.Request) bool {
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if ok && same(bearer, s.token) {
		return true
	}
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
