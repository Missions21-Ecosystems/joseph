package httphandler

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/build"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

//go:embed templates/*.html
var templateFS embed.FS

// assetVersion changes whenever a static file does.
var assetVersion = func() string {
	sum := sha256.New()
	_ = fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := staticFS.ReadFile(p)
			fmt.Fprintf(sum, "%s %d ", p, len(b))
			sum.Write(b)
		}
		return err
	})
	return hex.EncodeToString(sum.Sum(nil)[:6])
}()

var templates = template.Must(template.New("").Funcs(template.FuncMap{
	"age":    age,
	"asset":  func(name string) string { return "/static/" + name + "?v=" + assetVersion },
	"label":  func(s domain.State) string { return labels[s] },
	"source": func() string { return build.Source },
	"model":  modelName,
	"ago":    ago,
	"title":  title,
	"icon":   icon,
	"ficon":  fileIcon,
	"esc":    url.PathEscape,
	"short":  shortNumber,
	"day":    dayName,
	"width":  func(n, top int64) int64 { return n * 100 / max(top, 1) },
	"opens":  func(v panelView, name string) any { return opener{v.Full(name), v.Docs()} },
	"tab":    func(v docsView, full string) any { return opener{full, v.Docs()} },
	"count":  count,
	"plain":  domain.PlainText,
	"md":     markdown,
	"diffs":  diffFiles,
	"rowid":  rowID,
	"home":   shortFolder,
	"base":   path.Base,
	"row": func(s *domain.Session, current string) any {
		return struct {
			*domain.Session
			Current bool
		}{s, s.ID == current}
	},
	// A working session that has gone silent: a long command, or a machine that died.
	"quiet": func(s *domain.Session) bool {
		return s.Overall().State == domain.StateWorking && time.Since(s.SeenAt) > 10*time.Minute
	},
	"date": func(t time.Time) string { return t.UTC().Format("January 2, 2006") },
	"utc":  func(t time.Time) string { return t.UTC().Format(time.RFC3339) },
}).ParseFS(templateFS, "templates/*.html"))

var labels = map[domain.State]string{
	domain.StateWaiting: "Needs you", domain.StateDone: "Finished", domain.StateWorking: "Working",
	domain.StateIdle: "Idle", domain.StateEnded: "Closed",
}

var modelID = regexp.MustCompile(`^claude-([a-z])([a-z]+)-(\d+)(?:-(\d{1,2}))?\b`)

// modelName turns claude-opus-5-6 into Opus 5.6.
func modelName(s string) string {
	m := modelID.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	name := strings.ToUpper(m[1]) + m[2] + " " + m[3]
	if m[4] != "" {
		name += "." + m[4]
	}
	return name
}

// title is what a session is called: Claude's name for it, or your own words
// just as you wrote them.
func title(s *domain.Session) string {
	if s.Title != "" {
		return domain.PlainText(s.Title)
	}
	return cmp.Or(s.Task, "Session")
}

// shortNumber writes 1234567 as 1.2M.
func shortNumber(n int64) string {
	switch {
	case n >= 999_500_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 999_500:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.0fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func dayName(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return t.Format("Mon, Jan 2")
}

func ago(t time.Time) string {
	d := time.Since(t)
	unit := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one + " ago"
		}
		return fmt.Sprintf("%d %s ago", n, many)
	}
	switch day := 24 * time.Hour; {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return unit(int(d.Minutes()), "min", "mins")
	case d < day:
		return unit(int(d.Hours()), "hr", "hrs")
	case d < 30*day:
		return unit(int(d/day), "day", "days")
	case d < 365*day:
		return unit(int(d/(30*day)), "mo", "mos")
	default:
		return unit(int(d/(365*day)), "yr", "yrs")
	}
}

func age(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

type loginView struct {
	Next  string
	Wrong bool
}

type boardView struct {
	Sessions []*domain.Session
	Recent   []*domain.Session // closed ones, so the board isn't mistaken for everything
}

// Title counts who is waiting, so a background tab tells you.
func (v boardView) Title() string {
	n := 0
	for _, s := range v.Sessions {
		if s.Overall().State == domain.StateWaiting {
			n++
		}
	}
	if n == 0 {
		return "Joseph"
	}
	return fmt.Sprintf("(%d) Joseph", n)
}

type historyView struct {
	Sessions []*domain.Session
	Older    string // where the next page starts; empty on the last
}

type sessionView struct {
	*domain.Session
	Entries []domain.Entry
	Control controlView
}

// controlView is what can be done to a session right now.
type controlView struct {
	On        bool
	Connected bool                  // its machine's runner is on
	Running   *domain.RunnerSession // set while Joseph runs it
	Page      string                // where the Agents view shows it
}

func (s *server) controlOf(v *domain.Session) controlView {
	running, connected := s.control.Running(v.Host, v.ID)
	return controlView{On: s.control.On(), Connected: connected, Running: running, Page: "/agents/" + url.PathEscape(v.ID)}
}

func render(w http.ResponseWriter, code int, name string, data any) {
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, name, data); err != nil {
		slog.Error("render", "template", name, "err", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	_, _ = b.WriteTo(w)
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, app.ErrNotFound) {
		render(w, http.StatusNotFound, "missing", nil)
		return
	}
	slog.Error("page", "err", err)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}

func (s *server) loadBoard(ctx context.Context) (any, error) {
	list, err := s.sessions.Board(ctx)
	if err != nil {
		return nil, err
	}
	recent, err := s.sessions.RecentlyClosed(ctx, 12)
	return boardView{list, recent}, err
}

func (s *server) loadSession(id string) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		v, entries, err := s.sessions.Session(ctx, id)
		if err != nil {
			return nil, err
		}
		return sessionView{v, withoutEchoes(entries), s.controlOf(v)}, nil
	}
}

// withoutEchoes drops the short copy of Claude's last words that the Stop hook
// reports, where the full words are there too.
func withoutEchoes(list []domain.Entry) []domain.Entry {
	start := func(s string) string {
		r := []rune(domain.Clip(s, 1<<20))
		return string(r[:min(len(r), 60)])
	}
	for i := range list {
		if list[i].Kind != domain.EntryDone || list[i].Agent != "" {
			continue
		}
		for j := max(0, i-3); j < min(len(list), i+4); j++ {
			if list[j].Kind == domain.EntrySaid && start(list[j].Text) == start(list[i].Text) {
				list[i].Text = "Finished"
				break
			}
		}
	}
	return list
}

func (s *server) board(w http.ResponseWriter, r *http.Request) {
	s.page(w, r, "board", s.loadBoard)
}

func (s *server) session(w http.ResponseWriter, r *http.Request) {
	s.page(w, r, "session", s.loadSession(r.PathValue("id")))
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	s.page(w, r, "history", func(ctx context.Context) (any, error) {
		// An unreadable time is zero, which means the first page.
		before, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("before"))
		list, more, err := s.sessions.History(ctx, before)
		v := historyView{Sessions: list}
		if more {
			v.Older = list[len(list)-1].SeenAt.Format(time.RFC3339Nano)
		}
		return v, err
	})
}

func (s *server) page(w http.ResponseWriter, r *http.Request, name string, load func(context.Context) (any, error)) {
	v, err := load(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	render(w, http.StatusOK, name, v)
}

func (s *server) clearSession(w http.ResponseWriter, r *http.Request) {
	if err := s.sessions.Close(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) boardStream(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, "board-live", 250*time.Millisecond, s.loadBoard)
}

func (s *server) sessionStream(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, "session-live", 250*time.Millisecond, s.loadSession(r.PathValue("id")))
}

// stream sends the page's live part again after every change, and every few
// seconds so the ages stay true. The fragment is the one the page itself uses.
func (s *server) stream(w http.ResponseWriter, r *http.Request, fragment string, pause time.Duration, load func(context.Context) (any, error)) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no")
	out := http.NewResponseController(w)
	changed, cancel := s.sessions.Subscribe()
	defer cancel()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		v, err := load(r.Context())
		if err != nil {
			return // Datastar reconnects
		}
		var b bytes.Buffer
		if err := templates.ExecuteTemplate(&b, fragment, v); err != nil {
			slog.Error("render", "template", fragment, "err", err)
			return
		}
		if _, err := w.Write(patch(b.String())); err != nil || out.Flush() != nil {
			return
		}
		select { // a burst of events becomes a few updates a second
		case <-r.Context().Done():
			return
		case <-time.After(pause):
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-tick.C:
		}
	}
}

// patch frames HTML as a Datastar event. Each top-level element replaces the
// one on the page with the same id.
func patch(html string) []byte {
	var b bytes.Buffer
	b.WriteString("event: datastar-patch-elements\n")
	// Lines stay as they are: spaces and blank lines matter inside <pre>.
	for _, line := range strings.Split(strings.ReplaceAll(html, "\r", ""), "\n") {
		b.WriteString("data: elements " + line + "\n")
	}
	b.WriteString("\n")
	return b.Bytes()
}
