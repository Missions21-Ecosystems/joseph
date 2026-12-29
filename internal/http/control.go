package httphandler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// What a runner calls, with the hook token. None of it can start or steer a
// session: that takes a signed-in person.

func (s *server) runnerReport(w http.ResponseWriter, r *http.Request) {
	var v domain.Runner
	s.accept(w, r, 4<<20, &v, func() error { return s.control.Report(r.PathValue("host"), v) })
}

func (s *server) runnerMessage(w http.ResponseWriter, r *http.Request) {
	var m domain.Message
	s.accept(w, r, 1<<20, &m, func() error { return s.control.AddMessage(r.Context(), r.PathValue("id"), m) })
}

func (s *server) runnerView(w http.ResponseWriter, r *http.Request) {
	var v domain.View
	s.accept(w, r, 16<<20, &v, func() error { return s.control.Answer(r.PathValue("command"), v) })
}

func (s *server) runnerNext(w http.ResponseWriter, r *http.Request) {
	if !s.machine(w, r) {
		return
	}
	m, err := s.control.Next(r.Context(), r.PathValue("host"), r.URL.Query().Get("done"))
	switch {
	case errors.Is(err, app.ErrUnknownRunner):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, app.ErrControlOff):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case err != nil: // the runner hung up
	case m == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, m)
	}
}

// What a person does.

const (
	maxPhotos = 5
	maxPhoto  = 5 << 20 // Claude's own limit for one image
)

// compose reads the text and photos of a prompt form.
func compose(w http.ResponseWriter, r *http.Request) (string, []domain.Image, string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotos*maxPhoto+1<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return "", nil, "That was too much to send at once: up to 5 photos of 5 MB each."
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["photos"]
	if len(files) > maxPhotos {
		return "", nil, "Send up to 5 photos at a time."
	}
	var images []domain.Image
	for _, h := range files {
		if h.Size > maxPhoto {
			return "", nil, h.Filename + " is over 5 MB."
		}
		f, err := h.Open()
		if err != nil {
			return "", nil, "A photo couldn't be read."
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return "", nil, "A photo couldn't be read."
		}
		kind := http.DetectContentType(b) // not the name or type the browser claims
		switch kind {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			images = append(images, domain.Image{Type: kind, Data: b})
		default:
			return "", nil, h.Filename + " isn't a PNG, JPEG, GIF or WebP photo."
		}
	}
	return r.FormValue("text"), images, ""
}

type problemView struct{ Text, Back string }

// act answers a form: back to the session, or a page saying what went wrong.
func act(w http.ResponseWriter, r *http.Request, err error, to string) {
	text, code := "", http.StatusConflict
	switch {
	case err == nil:
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	case errors.Is(err, app.ErrNotFound):
		fail(w, err)
		return
	case errors.Is(err, app.ErrOffline):
		text = "Nothing was sent: Joseph's runner on that computer isn't on. There, run: josephctl runner install"
	case errors.Is(err, app.ErrGone):
		text = "Claude is no longer waiting for that. It may have been answered already."
	case errors.Is(err, app.ErrControlOff):
		text, code = "Joseph only watches while other computers can reach it.", http.StatusForbidden
	case errors.Is(err, app.ErrInvalid):
		_, why, _ := strings.Cut(err.Error(), ": ")
		text, code = "Nothing was sent: "+why+".", http.StatusBadRequest
	default:
		slog.Error("action", "path", r.URL.Path, "err", err)
		text, code = "Something went wrong.", http.StatusInternalServerError
	}
	render(w, code, "problem", problemView{text, to})
}

// sessionPage is where the form was: the Agents view or the session's page.
func sessionPage(r *http.Request) string {
	if from, err := url.Parse(r.Referer()); err == nil && strings.HasPrefix(from.Path, "/agents/") {
		return "/agents/" + url.PathEscape(r.PathValue("id"))
	}
	return "/sessions/" + url.PathEscape(r.PathValue("id"))
}

func (s *server) start(w http.ResponseWriter, r *http.Request) {
	text, images, wrong := compose(w, r)
	if wrong != "" {
		render(w, http.StatusBadRequest, "problem", problemView{wrong, "/agents"})
		return
	}
	// The choice carries both, as "host folder".
	host, folder, _ := strings.Cut(r.FormValue("where"), " ")
	id, err := s.control.Start(r.Context(), host, domain.Command{
		Folder: folder, Model: r.FormValue("model"), Mode: domain.ParseMode(r.FormValue("mode")), Text: text, Images: images})
	to := "/agents/" + id
	if err != nil {
		to = "/agents"
	}
	act(w, r, err, to)
}

func (s *server) prompt(w http.ResponseWriter, r *http.Request) {
	text, images, wrong := compose(w, r)
	if wrong != "" {
		render(w, http.StatusBadRequest, "problem", problemView{wrong, sessionPage(r)})
		return
	}
	act(w, r, s.control.Prompt(r.Context(), r.PathValue("id"), text, images, domain.ParseMode(r.FormValue("mode"))), sessionPage(r))
}

func (s *server) stop(w http.ResponseWriter, r *http.Request) {
	act(w, r, s.control.Stop(r.Context(), r.PathValue("id")), sessionPage(r))
}

func (s *server) close(w http.ResponseWriter, r *http.Request) {
	act(w, r, s.control.Close(r.Context(), r.PathValue("id")), sessionPage(r))
}

func (s *server) decide(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := r.ParseForm(); err != nil {
		act(w, r, app.ErrInvalid, sessionPage(r))
		return
	}
	var answers []string
	for i := range 10 {
		key := "answer" + strconv.Itoa(i)
		// What was typed beats what was ticked.
		answer := strings.TrimSpace(r.PostForm.Get(key + "other"))
		if answer == "" {
			answer = strings.Join(r.PostForm[key], ", ")
		}
		answers = append(answers, answer)
	}
	err := s.control.Decide(r.Context(), r.PathValue("id"), r.PathValue("request"),
		r.PostForm.Get("decision") == "allow", answers, r.PostForm.Get("words"))
	act(w, r, err, sessionPage(r))
}
