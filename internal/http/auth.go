package httphandler

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	cookieName = "joseph_session"
	signedInTo = 30 * 24 * time.Hour
)

// auth is one shared password and a signed cookie. The signing key comes from
// the password, so changing it signs everyone out.
type auth struct {
	password string
	key      []byte
	now      func() time.Time

	guessing  sync.Mutex // one password is checked at a time
	waiting   atomic.Int32
	failDelay time.Duration

	mu        sync.Mutex
	signedOut map[string]bool // cookies ended early; forgotten on a restart
}

const maxWaiting = 5

// check compares a password. Every guess, right or wrong, waits for the ones
// before it, so asking many at once is no faster. tried is false when too many
// are waiting already.
func (a *auth) check(password string) (right, tried bool) {
	if a.waiting.Add(1) > maxWaiting {
		a.waiting.Add(-1)
		return false, false
	}
	defer a.waiting.Add(-1)
	a.guessing.Lock()
	defer a.guessing.Unlock()
	if same(password, a.password) {
		return true, true
	}
	time.Sleep(a.failDelay)
	return false, true
}

func newAuth(password, salt string) *auth {
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte("joseph session cookie\x00" + salt))
	return &auth{password: password, key: mac.Sum(nil), now: time.Now, failDelay: time.Second, signedOut: map[string]bool{}}
}

func same(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func (a *auth) sign(expires string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(expires))
	return expires + "." + hex.EncodeToString(mac.Sum(nil))
}

func (a *auth) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	a.mu.Lock()
	ended := a.signedOut[c.Value]
	a.mu.Unlock()
	if ended {
		return false
	}
	expires, _, _ := strings.Cut(c.Value, ".")
	until, _, _ := strings.Cut(expires, "-")
	at, err := strconv.ParseInt(until, 10, 64)
	return err == nil && same(c.Value, a.sign(expires)) && a.now().Unix() < at
}

func (a *auth) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func (a *auth) require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if a.signedIn(r) {
			next(w, r)
			return
		}
		if r.Method != http.MethodGet || strings.HasSuffix(r.URL.Path, "/stream") {
			http.Error(w, "signed out", http.StatusUnauthorized)
			return
		}
		to := "/login"
		if r.URL.Path != "/" {
			to += "?next=" + url.QueryEscape(r.URL.Path)
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
	}
}

// nextPage only allows Joseph's own pages, so a link can't bounce a person to
// another site after signing in.
func nextPage(p string) string {
	if p == "/history" || p == "/agents" || ((strings.HasPrefix(p, "/sessions/") || strings.HasPrefix(p, "/agents/")) && !strings.ContainsAny(p, "\\?#")) {
		return p
	}
	return "/"
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.auth.signedIn(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	render(w, http.StatusOK, "login", loginView{Next: nextPage(r.URL.Query().Get("next"))})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	next := nextPage(r.PostFormValue("next"))
	right, tried := s.auth.check(r.PostFormValue("password"))
	if !tried {
		http.Error(w, "Too many sign-ins at once. Wait a few seconds and try again.", http.StatusTooManyRequests)
		return
	}
	if !right {
		render(w, http.StatusUnauthorized, "login", loginView{Next: next, Wrong: true})
		return
	}
	expires := s.auth.now().Add(signedInTo).Unix()
	// The random part makes each sign-in's cookie its own.
	s.auth.setCookie(w, r, s.auth.sign(strconv.FormatInt(expires, 10)+"-"+rand.Text()), int(signedInTo.Seconds()))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if s.auth.signedIn(r) {
		if c, err := r.Cookie(cookieName); err == nil {
			s.auth.mu.Lock()
			s.auth.signedOut[c.Value] = true
			s.auth.mu.Unlock()
		}
	}
	s.auth.setCookie(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
