package httphandler

import (
	"bufio"
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/sqlite"
)

const (
	password = "correct horse"
	token    = "0123456789abcdef01234567"
)

func newTest(t *testing.T) (*httptest.Server, *http.Client) {
	return newTestWith(t, true)
}

func newTestWith(t *testing.T, control bool) (*httptest.Server, *http.Client) {
	t.Helper()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sessions := app.NewSessionService(db.Sessions, nil)
	ts := httptest.NewServer(New(sessions, app.NewControlService(sessions, control), password, token, "Pat"))
	t.Cleanup(func() { ts.Close(); db.Close() })
	jar, _ := cookiejar.New(nil)
	return ts, &http.Client{Jar: jar}
}

func send(t *testing.T, ts *httptest.Server, bearer, body string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/events", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func get(t *testing.T, c *http.Client, u string) (int, string, string) {
	t.Helper()
	res, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b strings.Builder
	_, _ = bufio.NewReader(res.Body).WriteTo(&b)
	return res.StatusCode, b.String(), res.Request.URL.RequestURI()
}

func signIn(t *testing.T, ts *httptest.Server, c *http.Client, pass, next string) string {
	t.Helper()
	res, err := c.PostForm(ts.URL+"/login", url.Values{"password": {pass}, "next": {next}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.Request.URL.RequestURI()
}

func TestEventsNeedTheToken(t *testing.T) {
	ts, _ := newTest(t)
	ok := `{"session_id":"a","name":"Stop"}`
	for _, c := range []struct {
		bearer, body string
		want         int
	}{{"no", ok, 401}, {password, ok, 401}, {token, "{", 400}, {token, "{}", 400}, {token, ok, 204}} {
		if got := send(t, ts, c.bearer, c.body); got != c.want {
			t.Errorf("%q %q: got %d, want %d", c.bearer, c.body, got, c.want)
		}
	}
}

func TestImportAndOlderPages(t *testing.T) {
	ts, c := newTest(t)
	put := func(bearer, id, body string) int {
		req, _ := http.NewRequest("PUT", ts.URL+"/api/v1/sessions/"+id, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+bearer)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if put("no", "a", "{}") != 401 || put(token, "a", "{}") != 400 {
		t.Fatal("a wrong token or an undated session should be refused")
	}
	start := time.Now().Add(-200 * time.Hour).UTC()
	for i := range historyRows {
		at := start.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		if code := put(token, fmt.Sprint("s", i), fmt.Sprintf(`{"title":"Job %d.","started_at":%q,"seen_at":%q}`, i, at, at)); code != 204 {
			t.Fatal(code)
		}
	}
	signIn(t, ts, c, password, "/")
	_, first, _ := get(t, c, ts.URL+"/history")
	m := regexp.MustCompile(`href="(/history\?before=[^"]+)"`).FindStringSubmatch(first)
	if m == nil || !strings.Contains(first, "Job 119.") || strings.Contains(first, "Job 19.") {
		t.Fatal("the first page should hold the newest 100 and link to the rest")
	}
	_, second, _ := get(t, c, ts.URL+html.UnescapeString(m[1]))
	if !strings.Contains(second, "Job 19.") || !strings.Contains(second, "Job 0.") || strings.Contains(second, "Job 20.") || strings.Contains(second, "Older") {
		t.Fatal("the second page should hold exactly the rest")
	}
}

const historyRows = 120

func TestPagesNeedSignIn(t *testing.T) {
	ts, c := newTest(t)
	send(t, ts, token, `{"session_id":"a","name":"UserPromptSubmit","project":"orders","prompt":"<script>x</script>"}`)
	for _, p := range []string{"/", "/history", "/sessions/a", "/agents", "/agents/a"} {
		if _, body, at := get(t, c, ts.URL+p); !strings.HasPrefix(at, "/login") || strings.Contains(body, "orders") {
			t.Errorf("%s is open (%s)", p, at)
		}
	}
	for _, p := range []string{"/stream", "/sessions/a/stream", "/agents/stream", "/agents/a/stream"} {
		if code, _, _ := get(t, c, ts.URL+p); code != 401 {
			t.Errorf("%s: got %d", p, code)
		}
	}
	if at := signIn(t, ts, c, token, "/"); at != "/login" {
		t.Error("the hook token must not open the pages")
	}
	if at := signIn(t, ts, c, password, "/sessions/a"); at != "/sessions/a" {
		t.Errorf("landed on %s", at)
	}
	for _, p := range []string{"/", "/history", "/sessions/a", "/agents", "/agents/a"} {
		code, body, _ := get(t, c, ts.URL+p)
		if code != 200 || !strings.Contains(body, "orders") || strings.Contains(body, "<script>x") {
			t.Errorf("%s: %d\n%s", p, code, body)
		}
	}
	if code, _, _ := get(t, c, ts.URL+"/sessions/nope"); code != 404 {
		t.Errorf("missing session: %d", code)
	}
}

func TestNextPageStaysHere(t *testing.T) {
	for in, want := range map[string]string{
		"/history": "/history", "/sessions/a": "/sessions/a",
		"//evil.example": "/", "https://evil.example": "/", "/sessions/\\evil": "/", "": "/",
	} {
		if got := nextPage(in); got != want {
			t.Errorf("nextPage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCookieCantBeForgedOrOutliveItsTime(t *testing.T) {
	a := newAuth(password, token)
	at := func(v string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: v})
		return a.signedIn(r)
	}
	good := a.sign("99999999999")
	if !at(good) || at("99999999998"+good[11:]) || at(a.sign("1")) || at("") || at(newAuth("another one", token).sign("99999999999")) {
		t.Fatal("cookie check is wrong")
	}
}

func TestOtherSitesCantPost(t *testing.T) {
	ts, c := newTest(t)
	send(t, ts, token, `{"session_id":"a","name":"Stop"}`)
	signIn(t, ts, c, password, "/")
	req, _ := http.NewRequest("POST", ts.URL+"/sessions/a/clear", nil)
	req.Header.Set("Origin", "https://evil.example")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("got %d", res.StatusCode)
	}
}

func TestBoardIsLive(t *testing.T) {
	ts, c := newTest(t)
	signIn(t, ts, c, password, "/")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/stream", nil)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	until := func(want string) {
		t.Helper()
		for lines.Scan() {
			if strings.Contains(lines.Text(), want) {
				return
			}
		}
		t.Fatalf("the stream ended without %q", want)
	}
	until("No open sessions")
	send(t, ts, token, `{"session_id":"a","name":"PermissionRequest","project":"orders","tool":"Bash","detail":"go get"}`)
	until("(1) Joseph")
	until("Approve Bash: go get")
}
