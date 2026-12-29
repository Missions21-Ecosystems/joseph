package httphandler

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// The Agents view: sessions by folder, the conversation, and what changed.
// The conversation comes from Claude Code's own files through the runner and
// is not stored; without a runner the timeline stands in.

type group struct {
	Name     string
	Sessions []*domain.Session
}

type sideView struct {
	Groups  []group
	Done    []*domain.Session
	Current string
}

type agentsView struct {
	Side     sideView
	Name     string
	On       bool
	Machines []app.Machine

	*domain.Session // nil on the New session page
	Control         controlView
	Blocks          []block
	Note            string
}

// block is one thing in the conversation; tool calls in a row share one.
type block struct {
	ID    string
	Kind  domain.EntryKind
	Text  string
	Tools []string
}

const listedFor = 14 * 24 * time.Hour

func (s *server) side(ctx context.Context, current string) (sideView, error) {
	list, _, err := s.sessions.History(ctx, time.Time{})
	v := sideView{Current: current}
	for _, x := range list {
		if x.EndedAt != nil && time.Since(x.SeenAt) > listedFor {
			v.Done = append(v.Done, x)
			continue
		}
		name := cmp.Or(x.Project, "Other")
		i := slices.IndexFunc(v.Groups, func(g group) bool { return g.Name == name })
		if i < 0 {
			i = len(v.Groups)
			v.Groups = append(v.Groups, group{Name: name})
		}
		v.Groups[i].Sessions = append(v.Groups[i].Sessions, x)
	}
	return v, err
}

func (s *server) loadAgents(ctx context.Context) (any, error) {
	side, err := s.side(ctx, "")
	return agentsView{Side: side, Name: s.name, On: s.control.On(), Machines: s.control.Machines()}, err
}

func (s *server) agents(w http.ResponseWriter, r *http.Request) {
	s.page(w, r, "agents", s.loadAgents)
}

func (s *server) agentsStream(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, "agents-side", time.Second, s.loadAgents)
}

// loadAgent returns a loader that reads the conversation again only when the
// session has moved on, not at every tick or other session's event.
func (s *server) loadAgent(id string) func(context.Context) (any, error) {
	var last time.Time
	var blocks []block
	var note string
	return func(ctx context.Context) (any, error) {
		v, entries, err := s.sessions.Session(ctx, id)
		if err != nil {
			return nil, err
		}
		side, err := s.side(ctx, id)
		if err != nil {
			return nil, err
		}
		out := agentsView{Side: side, Name: s.name, On: s.control.On(), Session: v, Control: s.controlOf(v)}
		moved := v.SeenAt
		if len(entries) > 0 && entries[0].At.After(moved) {
			moved = entries[0].At
		}
		// Claude Code writes its file a moment after the event, so look once
		// more on the next tick.
		if last.IsZero() || moved.After(last.Add(-6*time.Second)) || out.Control.Running != nil && out.Control.Running.Busy {
			blocks, note = s.conversation(ctx, v, entries, out.Control.Connected)
			last = time.Now()
		}
		out.Blocks, out.Note = blocks, note
		return out, nil
	}
}

func (s *server) conversation(ctx context.Context, v *domain.Session, entries []domain.Entry, connected bool) ([]block, string) {
	if connected {
		view, err := s.control.Look(ctx, v.Host, domain.Command{Look: domain.LookConversation, SessionID: v.ID})
		if err == nil && view.Problem == "" && len(view.Entries) > 0 {
			note := ""
			if view.Earlier {
				note = "Showing the latest part of a long conversation."
			}
			// What Joseph itself recorded isn't in Claude Code's file.
			for _, e := range entries {
				if e.Kind == domain.EntryYou || e.Kind == domain.EntryProblem && e.Agent == "" {
					if e.At.After(view.Entries[0].At) {
						e.ID = "j" + e.ID
						view.Entries = append(view.Entries, e)
					}
				}
			}
			slices.SortStableFunc(view.Entries, func(a, b domain.Entry) int { return a.At.Compare(b.At) })
			return blocksOf(view.Entries), note
		}
	}
	slices.Reverse(entries)
	list := blocksOf(entries)
	if v.Imported {
		list = nil
		if v.Task != "" {
			list = append(list, block{ID: "task", Kind: domain.EntryPrompt, Text: v.Task})
		}
		if v.LastMessage != "" {
			list = append(list, block{ID: "last", Kind: domain.EntrySaid, Text: v.LastMessage})
		}
	}
	return list, "Showing Joseph's short record: the full conversation isn't available from Claude Code."
}

func blocksOf(entries []domain.Entry) []block {
	var list []block
	for i, e := range entries {
		if e.Kind == domain.EntryTool {
			if n := len(list); n > 0 && list[n-1].Kind == domain.EntryTool {
				list[n-1].Tools = append(list[n-1].Tools, e.Text)
				continue
			}
			list = append(list, block{ID: rowID(e.ID, "tools"), Kind: e.Kind, Tools: []string{e.Text}})
			continue
		}
		if e.Kind == domain.EntryWaiting {
			continue // the request itself is shown while it is open
		}
		list = append(list, block{ID: rowID(e.ID, string(e.Kind), string(rune('a'+i%7))), Kind: e.Kind, Text: e.Text})
	}
	return list
}

func (s *server) agent(w http.ResponseWriter, r *http.Request) {
	s.page(w, r, "agent", s.loadAgent(r.PathValue("id")))
}

func (s *server) agentStream(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, "agent-live", time.Second, s.loadAgent(r.PathValue("id")))
}

// The panel on the right.

type panelView struct {
	domain.View
	Tab  string
	Path string
	Base string // where the panel's own links go; empty on the New session page
	Host string
}

// place says which session or folder a request is about.
func (s *server) place(r *http.Request) (v panelView, m domain.Command, err error) {
	if id := r.PathValue("id"); id != "" {
		x, _, err := s.sessions.Session(r.Context(), id)
		if err != nil {
			return v, m, err
		}
		v.Host, v.Base, m.SessionID = x.Host, "/agents/"+url.PathEscape(id), id
		return v, m, nil
	}
	v.Host, m.Folder, _ = strings.Cut(r.URL.Query().Get("where"), " ")
	v.Folder = m.Folder
	return v, m, nil
}

const runnerOff = "Joseph's runner on that computer isn't on, so its files can't be shown."

func (s *server) changes(w http.ResponseWriter, r *http.Request) {
	s.panel(w, r, "changes", domain.LookChanges)
}

func (s *server) files(w http.ResponseWriter, r *http.Request) {
	s.panel(w, r, "files", domain.LookFiles)
}

func (s *server) usage(w http.ResponseWriter, r *http.Request) {
	s.panel(w, r, "usage", domain.LookUsage)
}

func (s *server) panel(w http.ResponseWriter, r *http.Request, tab string, look domain.LookKind) {
	v, m, err := s.place(r)
	if err != nil {
		fail(w, err)
		return
	}
	v.Tab, v.Path = tab, r.URL.Query().Get("path")
	m.Look, m.Path = look, v.Path
	if v.View, err = s.control.Look(r.Context(), v.Host, m); err != nil {
		v.Problem = runnerOff
	}
	v.Folder = cmp.Or(v.Folder, m.Folder)
	if v.Path != "" {
		sendFragment(w, "folder", v)
		return
	}
	sendFragment(w, "panel", v)
}

func sendFragment(w http.ResponseWriter, name string, v any) {
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, name, v); err != nil {
		slog.Error("render", "template", name, "err", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = w.Write(patch(b.String()))
}

// link is one of the panel's own addresses.
func (v panelView) link(what string, q url.Values) string {
	base := v.Base
	if base == "" {
		base = "/agents"
		q.Set("where", v.Host+" "+v.Folder)
	}
	if len(q) == 0 {
		return base + "/" + what
	}
	return base + "/" + what + "?" + q.Encode()
}

// To is the address of one of the panel's tabs.
func (v panelView) To(tab string) string { return v.link(tab, url.Values{}) }

// Top is the busiest day's output, which the other days' bars are measured by.
func (v panelView) Top() (top int64) {
	for _, d := range v.Usage.Days {
		top = max(top, d.Output)
	}
	return top
}

// Docs is where the open files come from.
func (v panelView) Docs() string { return v.link("docs", url.Values{}) }

// Full is a listed file's whole path.
func (v panelView) Full(name string) string { return path.Join(v.Folder, name) }

// Files opened as tabs in the middle. Which ones are open is the page's own
// business (Datastar signals, kept in the browser tab); the server only shows
// the chosen one.

type docsView struct {
	panelView
	Open  []string
	Show  string
	Raw   string // a picture's address
	Code  template.HTML
	Shown bool
}

// opener is what a click on a file needs: which one, and where to ask.
type opener struct{ Path, Docs string }

const maxTabs = 20

func (s *server) docs(w http.ResponseWriter, r *http.Request) {
	place, m, err := s.place(r)
	if err != nil {
		fail(w, err)
		return
	}
	v := docsView{panelView: place}
	var signals struct {
		Open []string `json:"open"`
		Show string   `json:"show"`
	}
	if json.Unmarshal([]byte(r.URL.Query().Get("datastar")), &signals) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	v.Open, v.Show = signals.Open[:min(len(signals.Open), maxTabs)], signals.Show
	if v.Show != "" {
		m.Look, m.Path = domain.LookFile, v.Show
		view, err := s.control.Look(r.Context(), v.Host, m)
		if err != nil {
			view.Problem = runnerOff
		}
		view.Folder = v.Folder
		v.View, v.Shown = view, true
		if view.Image != nil {
			v.Raw = v.link("raw", url.Values{"path": {v.Show}})
		} else {
			v.Code = highlight(v.Show, view.Text)
		}
	}
	sendFragment(w, "docs", v)
}

// raw serves a picture; everything else is shown through docs.
func (s *server) raw(w http.ResponseWriter, r *http.Request) {
	v, m, err := s.place(r)
	if err != nil {
		fail(w, err)
		return
	}
	m.Look, m.Path = domain.LookFile, r.URL.Query().Get("path")
	view, err := s.control.Look(r.Context(), v.Host, m)
	if err != nil || view.Image == nil {
		http.NotFound(w, r)
		return
	}
	switch view.Image.Type {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		w.Header().Set("Content-Type", view.Image.Type)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(view.Image.Data)
	default:
		http.NotFound(w, r)
	}
}

var codeFormat = chromahtml.New(chromahtml.WithClasses(true), chromahtml.WithLineNumbers(true), chromahtml.TabWidth(4))

// highlight colours a file by its name; static/chroma.css holds the colours.
func highlight(name, text string) template.HTML {
	lexer := lexers.Match(path.Base(name))
	if lexer == nil || len(text) > 300_000 {
		lexer = lexers.Fallback
	}
	var b bytes.Buffer
	tokens, err := chroma.Coalesce(lexer).Tokenise(nil, text)
	if err == nil {
		err = codeFormat.Format(&b, styles.Fallback, tokens)
	}
	if err != nil {
		return template.HTML("<pre>" + template.HTMLEscapeString(text) + "</pre>")
	}
	return template.HTML(b.String())
}

// fileRow is one line of the file tree.
type fileRow struct {
	domain.File
	Path, Link string
}

// Rows adds to each file its path in the tree, and to a folder the link that opens it.
func (v panelView) Rows() []fileRow {
	var list []fileRow
	for _, f := range v.Files {
		p := path.Join(v.Path, f.Name)
		list = append(list, fileRow{f, p, v.link("files", url.Values{"path": {p}})})
	}
	return list
}

func rowID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "r" + hex.EncodeToString(sum[:8])
}

func shortFolder(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) > 3 && parts[1] == "home" {
		return strings.Join(parts[3:], "/")
	}
	return p
}

type diffFile struct {
	Name        string
	Plus, Minus int
	Lines       []diffLine
}

type diffLine struct{ Class, Text string }

// diffFiles splits git's output into the files it is about.
func diffFiles(diff string) []diffFile {
	var list []diffFile
	head := false // between a file's name and its first change
	for _, l := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		if strings.HasPrefix(l, "diff --git ") {
			_, name, _ := strings.Cut(l, " b/")
			list, head = append(list, diffFile{Name: name}), true
			continue
		}
		if len(list) == 0 {
			continue
		}
		f, class := &list[len(list)-1], ""
		switch {
		case strings.HasPrefix(l, "@@"):
			class, head = "at", false
		case head && (strings.HasPrefix(l, "index ") || strings.HasPrefix(l, "--- ") || strings.HasPrefix(l, "+++ ")):
			continue
		case head:
			class = "at"
		case strings.HasPrefix(l, "+"):
			class = "plus"
			f.Plus++
		case strings.HasPrefix(l, "-"):
			class = "minus"
			f.Minus++
		}
		f.Lines = append(f.Lines, diffLine{class, l})
	}
	return list
}

// Raw HTML and unsafe links in a message are dropped by goldmark's defaults.
var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

func markdown(s string) template.HTML {
	var b bytes.Buffer
	if err := md.Convert([]byte(s), &b); err != nil {
		return template.HTML(template.HTMLEscapeString(s))
	}
	return template.HTML(b.String())
}
