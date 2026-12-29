package httphandler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

func call(t *testing.T, ts *httptest.Server, method, path, bearer string, body any) (int, []byte) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(res.Body)
	return res.StatusCode, out.Bytes()
}

func post(t *testing.T, c *http.Client, u string, fields map[string]string, photo []byte) (int, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if photo != nil {
		f, _ := w.CreateFormFile("photos", "a.png")
		_, _ = f.Write(photo)
	}
	w.Close()
	res, err := c.Post(u, w.FormDataContentType(), &b)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode, res.Request.URL.Path
}

const png = "\x89PNG\r\n\x1a\nrest"

func TestStartApproveAndStop(t *testing.T) {
	ts, c := newTest(t)
	signIn(t, ts, c, password, "/")
	next := func(done string) (m domain.Command) {
		t.Helper()
		code, b := call(t, ts, "GET", "/api/v1/runners/desk/next?done="+done, token, nil)
		if code != 200 || json.Unmarshal(b, &m) != nil {
			t.Fatalf("next: %d %s", code, b)
		}
		return m
	}
	if code, _ := call(t, ts, "GET", "/api/v1/runners/desk/next", token, nil); code != 404 {
		t.Fatalf("a runner Joseph forgot should be told: %d", code)
	}
	if code, _ := post(t, c, ts.URL+"/new", map[string]string{"where": "desk /src/orders", "text": "hi"}, nil); code != 400 {
		t.Fatalf("no runner: %d", code)
	}
	report := domain.Runner{Folders: []string{"/src/orders"}}
	if code, _ := call(t, ts, "PUT", "/api/v1/runners/desk", token, report); code != 204 {
		t.Fatal(code)
	}
	if code, _ := post(t, c, ts.URL+"/new", map[string]string{"where": "desk /etc", "text": "hi"}, nil); code != 400 {
		t.Fatal("a folder that isn't on the list was accepted")
	}
	if code, _ := post(t, c, ts.URL+"/new", map[string]string{"where": "desk /src/orders", "text": "hi"}, []byte("<svg/>")); code != 400 {
		t.Fatal("something that isn't a photo was accepted")
	}
	code, at := post(t, c, ts.URL+"/new", map[string]string{"where": "desk /src/orders", "text": "hi", "mode": "bogus"}, []byte(png))
	if code != 200 || !strings.HasPrefix(at, "/agents/") {
		t.Fatal(code, at)
	}
	// The new page asked for the conversation, which nobody answers here.
	m := next("")
	for m.Kind == domain.CommandLook {
		m = next(m.ID)
	}
	if at != "/agents/"+m.SessionID || m.Kind != domain.CommandStart || m.Folder != "/src/orders" ||
		m.Mode != domain.ModeAsk || len(m.Images) != 1 || m.Images[0].Type != "image/png" {
		t.Fatalf("%s %+v", at, m)
	}
	if again := next(""); again.ID != m.ID {
		t.Fatal("a command not confirmed must be sent again")
	}

	id := m.SessionID
	send(t, ts, token, `{"session_id":"`+id+`","host":"desk","name":"PermissionRequest","tool":"Bash","detail":"rm x"}`)
	report.Sessions = []domain.RunnerSession{{ID: id, Busy: true, Requests: []domain.Request{{ID: "q1", Tool: "Bash", Body: "rm x <b>"}}}}
	call(t, ts, "PUT", "/api/v1/runners/desk", token, report)
	if _, page, _ := get(t, c, ts.URL+"/sessions/"+id); !strings.Contains(page, "Allow Bash?") || !strings.Contains(page, "rm x &lt;b&gt;") {
		t.Fatal("the request isn't shown")
	}
	decide := func(who *http.Client) int {
		res, err := who.PostForm(ts.URL+"/sessions/"+id+"/requests/q1", url.Values{"decision": {"allow"}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := decide(http.DefaultClient); got != 401 {
		t.Fatalf("someone signed out could approve: %d", got)
	}
	if got := decide(c); got != 200 {
		t.Fatal(got)
	}
	d := next(m.ID)
	for d.Kind == domain.CommandLook {
		d = next(d.ID)
	}
	if d.Kind != domain.CommandDecide || !d.Allow || d.RequestID != "q1" {
		t.Fatalf("%+v", d)
	}
	if got := decide(c); got != 409 {
		t.Fatalf("approved twice: %d", got)
	}
	if _, page, _ := get(t, c, ts.URL+"/sessions/"+id); !strings.Contains(page, "You approved Bash: rm x") || strings.Contains(page, "Needs you") {
		t.Fatal("the approval should be on record and the card working again")
	}
}

func TestHookTokenCantSteer(t *testing.T) {
	ts, _ := newTest(t)
	call(t, ts, "PUT", "/api/v1/runners/desk", token, domain.Runner{Folders: []string{"/src"}})
	send(t, ts, token, `{"session_id":"a","host":"desk","name":"Stop"}`)
	for _, p := range []string{"/new", "/sessions/a/prompt", "/sessions/a/stop", "/sessions/a/close", "/sessions/a/requests/x"} {
		if code, _ := call(t, ts, "POST", p, token, nil); code != 401 {
			t.Errorf("%s: %d", p, code)
		}
	}
}

func TestOnlyWatchesWhenOthersCanReachIt(t *testing.T) {
	ts, c := newTestWith(t, false)
	signIn(t, ts, c, password, "/")
	send(t, ts, token, `{"session_id":"a","host":"desk","name":"Stop"}`)
	if code, _ := call(t, ts, "PUT", "/api/v1/runners/desk", token, domain.Runner{Folders: []string{"/src"}}); code != 403 {
		t.Errorf("runner accepted: %d", code)
	}
	for _, p := range []string{"/sessions/a/prompt", "/sessions/a/stop"} {
		if code, _ := post(t, c, ts.URL+p, map[string]string{"text": "hi"}, nil); code != 403 {
			t.Errorf("%s: %d", p, code)
		}
	}
	if _, page, _ := get(t, c, ts.URL+"/agents"); strings.Contains(page, "<textarea") {
		t.Error("the form is offered")
	}
}

func TestMarkdownIsSafe(t *testing.T) {
	got := string(markdown("**a** <script>x</script> [l](javascript:alert(1)) <img src=x onerror=y>"))
	if !strings.Contains(got, "<strong>a</strong>") || strings.Contains(got, "<script") || strings.Contains(got, "javascript:") || strings.Contains(got, "onerror") {
		t.Fatal(got)
	}
}

func TestPatchKeepsIndentation(t *testing.T) {
	if got := string(patch("<pre>a\n\n  b</pre>")); !strings.Contains(got, "data: elements \ndata: elements   b</pre>\n") {
		t.Fatalf("%q", got)
	}
}

func TestDiffKeepsRemovedSQLComments(t *testing.T) {
	got := diffFiles("diff --git a/x.sql b/x.sql\nindex 1..2\n--- a/x.sql\n+++ b/x.sql\n@@ -1 +1 @@\n--- old\n+new\n")
	if len(got) != 1 || got[0].Name != "x.sql" || got[0].Plus != 1 || got[0].Minus != 1 || got[0].Lines[1] != (diffLine{"minus", "--- old"}) {
		t.Fatalf("%+v", got)
	}
}

func TestOpenFilesAreEscaped(t *testing.T) {
	ts, c := newTest(t)
	signIn(t, ts, c, password, "/")
	send(t, ts, token, `{"session_id":"a","host":"desk","name":"Stop"}`)
	evil := `/src/');alert(1)//"><script>x.go`
	q, _ := json.Marshal(map[string]any{"open": []string{evil}, "show": ""})
	_, body, _ := get(t, c, ts.URL+"/agents/a/docs?datastar="+url.QueryEscape(string(q)))
	if !strings.Contains(body, "x.go") || strings.Contains(body, "<script") || strings.Contains(body, "');alert") {
		t.Fatal(body)
	}
	if got := string(highlight("a.go", "// <script>\nfunc x() {}")); strings.Contains(got, "<script") || !strings.Contains(got, "chroma") {
		t.Fatal(got)
	}
}

func TestModelName(t *testing.T) {
	for in, want := range map[string]string{"claude-opus-5-6": "Opus 5.6", "claude-haiku-5-5-20261001": "Haiku 5.5", "other": "other"} {
		if got := modelName(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestAnswerIsRecordedOnce(t *testing.T) {
	ts, c := newTest(t)
	signIn(t, ts, c, password, "/")
	send(t, ts, token, `{"session_id":"a","host":"desk","name":"Stop"}`)
	call(t, ts, "PUT", "/api/v1/runners/desk", token, domain.Runner{Sessions: []domain.RunnerSession{{ID: "a", Requests: []domain.Request{
		{ID: "q", Tool: "AskUserQuestion", Questions: []domain.Question{{Question: "Which?", Options: []domain.Option{{Label: "Blue"}}}}}}}}})
	res, err := c.PostForm(ts.URL+"/sessions/a/requests/q", url.Values{"decision": {"allow"}, "answer0": {"Blue"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if _, body, _ := get(t, c, ts.URL+"/sessions/a"); !strings.Contains(body, "You answered: Blue<") {
		t.Fatal(body)
	}
}

func TestShortNumber(t *testing.T) {
	for in, want := range map[int64]string{0: "0", 999: "999", 1500: "2K", 999_600: "1.0M", 1_234_567: "1.2M", 2_500_000_000: "2.5B"} {
		if got := shortNumber(in); got != want {
			t.Errorf("%d: %s", in, got)
		}
	}
}

func TestOnlyKnownNames(t *testing.T) {
	h := knownHost([]string{"joseph.example.org"}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	for host, want := range map[string]int{"localhost:10031": 200, "127.0.0.1:1": 200, "[::1]:1": 200, "raspberrypi.local": 200, "pi:10031": 200,
		"joseph.localhost": 200, "Joseph.Example.org": 200, "evil.example": 421, "evil.example:10031": 421, "localhost.evil.example": 421, "localhost.evil.example.": 421} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: %d", host, w.Code)
		}
	}
}

func TestGuessesWaitTheirTurn(t *testing.T) {
	a := newAuth("right one", "x")
	a.failDelay = 60 * time.Millisecond
	started := time.Now()
	wrong := make(chan bool, 3)
	for range 3 {
		go func() { right, _ := a.check("wrong"); wrong <- right }()
	}
	time.Sleep(20 * time.Millisecond)
	if right, tried := a.check("right one"); !right || !tried || time.Since(started) < 170*time.Millisecond {
		t.Fatalf("right %v tried %v after %v: a right guess gives itself away", right, tried, time.Since(started))
	}
	for range 3 {
		if <-wrong {
			t.Fatal("a wrong password was accepted")
		}
	}
	a.waiting.Store(maxWaiting)
	if _, tried := a.check("right one"); tried {
		t.Fatal("no limit on waiting guesses")
	}
}

func TestSignOutEndsTheCookie(t *testing.T) {
	ts, c := newTest(t)
	signIn(t, ts, c, password, "/")
	u, _ := url.Parse(ts.URL)
	kept := c.Jar.Cookies(u)
	res, err := c.PostForm(ts.URL+"/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	c.Jar.SetCookies(u, kept)
	if _, _, at := get(t, c, ts.URL+"/"); !strings.HasPrefix(at, "/login") {
		t.Fatal("a copied cookie still works after signing out")
	}
}
