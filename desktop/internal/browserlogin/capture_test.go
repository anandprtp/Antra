package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestMain(m *testing.M) {
	tick = 20 * time.Millisecond
	dialWait = 3 * time.Second
	os.Exit(m.Run())
}

// fakeBrowser is a fake Launch plus a DevTools endpoint on the port the capture chose.
type fakeBrowser struct {
	t        *testing.T
	wsHost   string // "" = 127.0.0.1:<port>
	tabs     []tab  // /json
	cookies  func(call int) []map[string]string
	probe    string   // Runtime.evaluate value
	events   []string // pushed after Target.setAutoAttach
	exitAt   int      // getCookies call that makes the browser exit; 0 = never
	args     []string
	srv      *httptest.Server
	killed   atomic.Bool
	exit     chan struct{}
	exitOnce sync.Once
	calls    atomic.Int32
	methods  sync.Map
}

func (f *fakeBrowser) quit() {
	f.exitOnce.Do(func() {
		close(f.exit)
		if f.srv != nil {
			f.srv.CloseClientConnections()
			f.srv.Close()
		}
	})
}

type fakeProc struct{ f *fakeBrowser }

func (p fakeProc) Kill() error { p.f.killed.Store(true); p.f.quit(); return nil }
func (p fakeProc) Wait() error { <-p.f.exit; return nil }

func (f *fakeBrowser) launch(path string, args []string) (Proc, error) {
	f.args = args
	f.exit = make(chan struct{})
	port := strings.TrimPrefix(args[0], "--remote-debugging-port=")
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, err
	}
	host := f.wsHost
	if host == "" {
		host = "127.0.0.1:" + port
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"webSocketDebuggerUrl":"ws://%s/devtools/browser/x"}`, host)
	})
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]string
		for _, tb := range f.tabs {
			out = append(out, map[string]string{"id": tb.ID, "type": tb.Type, "url": tb.URL})
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.Handle("/devtools/browser/x", websocket.Handler(f.serveWS))
	f.srv = httptest.NewUnstartedServer(mux)
	f.srv.Listener.Close()
	f.srv.Listener = l
	f.srv.Start()
	return fakeProc{f}, nil
}

func (f *fakeBrowser) serveWS(ws *websocket.Conn) {
	var wmu sync.Mutex
	send := func(s string) { wmu.Lock(); websocket.Message.Send(ws, s); wmu.Unlock() }
	for {
		var raw string
		if websocket.Message.Receive(ws, &raw) != nil {
			return
		}
		var m struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		json.Unmarshal([]byte(raw), &m)
		f.methods.Store(m.Method, true)
		var res any = map[string]any{}
		switch m.Method {
		case "Target.attachToTarget":
			res = map[string]string{"sessionId": "S1"}
		case "Network.getCookies":
			n := int(f.calls.Add(1))
			if f.exitAt > 0 && n >= f.exitAt {
				go f.quit()
				return
			}
			var cs []map[string]string
			if f.cookies != nil {
				cs = f.cookies(n)
			}
			res = map[string]any{"cookies": cs}
		case "Runtime.evaluate":
			res = map[string]any{"result": map[string]string{"type": "string", "value": f.probe}}
		}
		b, _ := json.Marshal(map[string]any{"id": m.ID, "result": res})
		send(string(b))
		if m.Method == "Target.setAutoAttach" {
			for _, e := range f.events {
				send(e)
			}
		}
	}
}

func opts(t *testing.T, f *fakeBrowser, timeout time.Duration) (Options, string) {
	dir := t.TempDir()
	f.t = t
	return Options{Timeout: timeout, Launch: f.launch, TempDir: dir}, dir
}

var chrome = Browser{Family: "chrome", Label: "Chrome", Path: "/fake/chrome"}

func assertCleaned(t *testing.T, f *fakeBrowser, dir string) {
	t.Helper()
	if !f.killed.Load() {
		t.Error("browser not killed")
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("temp profile left behind: %v", es)
	}
}

func TestLaunchArgs(t *testing.T) {
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "https://accounts.spotify.com/"}},
		cookies: func(int) []map[string]string { return []map[string]string{{"name": "sp_dc", "value": "AQfake"}} }}
	o, dir := opts(t, f, 2*time.Second)
	if _, err := Capture(context.Background(), chrome, Spotify, o); err != nil {
		t.Fatal(err)
	}
	a := f.args
	port := strings.TrimPrefix(a[0], "--remote-debugging-port=")
	if _, err := strconv.Atoi(port); err != nil || !strings.HasPrefix(a[0], "--remote-debugging-port=") {
		t.Fatalf("args[0] %q", a[0])
	}
	want := []string{"--user-data-dir=", "--no-first-run", "--no-default-browser-check", "--new-window", spotifyLoginURL}
	i := 1
	for _, w := range want {
		for i < len(a) && !strings.HasPrefix(a[i], w) {
			i++
		}
		if i == len(a) {
			t.Fatalf("%q missing or out of order in %q", w, a)
		}
		if w == "--user-data-dir=" {
			ud := strings.TrimPrefix(a[i], w)
			if filepath.Dir(ud) != dir || !strings.HasPrefix(filepath.Base(ud), "antra_chrome_login_") {
				t.Fatalf("profile %q not a new dir under %q", ud, dir)
			}
		}
		i++
	}
	if a[len(a)-1] != spotifyLoginURL {
		t.Fatalf("login URL not last: %q", a)
	}
	if !strings.Contains(strings.Join(a, " "), "--remote-allow-origins=http://127.0.0.1:"+port) {
		t.Fatalf("no allow-origins for our own origin: %q", a)
	}
}

func TestSpotifyCookieCaptured(t *testing.T) {
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "https://accounts.spotify.com/"}},
		cookies: func(n int) []map[string]string {
			switch {
			case n < 2:
				return []map[string]string{{"name": "sp_t", "value": "AQnotit"}}
			case n < 4:
				return []map[string]string{{"name": "sp_dc", "value": "XYZ"}}
			}
			return []map[string]string{{"name": "sp_dc", "value": "AQabc"}}
		}}
	o, dir := opts(t, f, 3*time.Second)
	var stages []string
	o.OnStatus = func(s Status) {
		stages = append(stages, s.Stage)
		if strings.Contains(s.Message, "AQ") {
			t.Errorf("status carries a value: %q", s.Message)
		}
	}
	r, err := Capture(context.Background(), chrome, Spotify, o)
	if err != nil || r.SpDC != "AQabc" {
		t.Fatalf("%+v %v", r, err)
	}
	if strings.Join(stages, ",") != "launching,waiting" {
		t.Fatalf("stages %v", stages)
	}
	assertCleaned(t, f, dir)
}

func TestAppleHeadersCaptured(t *testing.T) {
	ev := `{"method":"Network.requestWillBeSent","sessionId":"S1","params":{"request":{"url":"https://amp-api.music.apple.com/v1/me","headers":{"Authorization":"Bearer x","media-user-token":"y"}}}}`
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "https://music.apple.com/gb/browse"}}, events: []string{ev}}
	o, dir := opts(t, f, 3*time.Second)
	r, err := Capture(context.Background(), chrome, Apple, o)
	if err != nil || r.AppleBearer != "Bearer x" || r.AppleUserToken != "y" || r.Storefront != "gb" {
		t.Fatalf("event path: %+v %v", r, err)
	}
	assertCleaned(t, f, dir)

	f2 := &fakeBrowser{tabs: []tab{{"T1", "page", "https://music.apple.com/gb/browse"}},
		probe: `{"authorization":"Bearer x","music_user_token":"y"}`}
	o2, _ := opts(t, f2, 3*time.Second)
	r, err = Capture(context.Background(), chrome, Apple, o2)
	if err != nil || r.AppleBearer != "Bearer x" || r.AppleUserToken != "y" || r.Storefront != "gb" {
		t.Fatalf("probe path: %+v %v", r, err)
	}
	if _, ok := f2.methods.Load("Page.addScriptToEvaluateOnNewDocument"); !ok {
		t.Fatal("probe script not injected")
	}
}

func TestCaptureTimeout(t *testing.T) {
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "x"}}}
	o, dir := opts(t, f, 300*time.Millisecond)
	if _, err := Capture(context.Background(), chrome, Spotify, o); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	assertCleaned(t, f, dir)
}

func TestCaptureCancel(t *testing.T) {
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "x"}}}
	o, dir := opts(t, f, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	if _, err := Capture(ctx, chrome, Spotify, o); !errors.Is(err, ErrCancelled) {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 1200*time.Millisecond {
		t.Fatalf("cancel took %v", d)
	}
	assertCleaned(t, f, dir)
}

func TestBrowserClosedEarly(t *testing.T) {
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "x"}}, exitAt: 3}
	o, dir := opts(t, f, time.Minute)
	if _, err := Capture(context.Background(), chrome, Spotify, o); !errors.Is(err, ErrBrowserClosed) {
		t.Fatal(err)
	}
	assertCleaned(t, f, dir)
}

func TestTempProfileRemoved(t *testing.T) {
	// success, timeout, cancel and early close each assert it; a failed launch removes it too.
	dir := t.TempDir()
	_, err := Capture(context.Background(), chrome, Spotify, Options{TempDir: dir,
		Launch: func(string, []string) (Proc, error) { return nil, errors.New("no exec") }})
	if err == nil {
		t.Fatal("launch error lost")
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Fatalf("profile left after a failed launch: %v", es)
	}
}

func TestDebuggerURLMustBeLocal(t *testing.T) {
	f := &fakeBrowser{wsHost: "evil.example:9222", tabs: []tab{{"T1", "page", "x"}}}
	o, dir := opts(t, f, time.Second)
	if _, err := Capture(context.Background(), chrome, Spotify, o); !errors.Is(err, errNotLocal) {
		t.Fatal(err)
	}
	assertCleaned(t, f, dir)
	f2 := &fakeBrowser{wsHost: "127.0.0.1:1", tabs: []tab{{"T1", "page", "x"}}} // another port
	o2, _ := opts(t, f2, time.Second)
	if _, err := Capture(context.Background(), chrome, Spotify, o2); !errors.Is(err, errNotLocal) {
		t.Fatal(err)
	}
}

type hostRec struct {
	mu    sync.Mutex
	hosts []string
	next  http.RoundTripper
}

func (h *hostRec) RoundTrip(r *http.Request) (*http.Response, error) {
	h.mu.Lock()
	h.hosts = append(h.hosts, r.URL.Host)
	h.mu.Unlock()
	if h.next == nil {
		return nil, errors.New("blocked")
	}
	return h.next.RoundTrip(r)
}

func TestNoVPSPush(t *testing.T) {
	def := &hostRec{}
	oldDef, oldLocal := http.DefaultTransport, local.Transport
	loc := &hostRec{next: oldLocal}
	http.DefaultTransport, local.Transport = def, loc
	defer func() { http.DefaultTransport, local.Transport = oldDef, oldLocal }()
	ev := `{"method":"Network.requestWillBeSent","sessionId":"S1","params":{"request":{"headers":{"authorization":"Bearer x","music-user-token":"y"}}}}`
	f := &fakeBrowser{tabs: []tab{{"T1", "page", "https://music.apple.com/us/browse"}}, events: []string{ev}}
	o, _ := opts(t, f, 3*time.Second)
	if _, err := Capture(context.Background(), chrome, Apple, o); err != nil {
		t.Fatal(err)
	}
	if len(def.hosts) != 0 {
		t.Fatalf("requests outside the DevTools endpoint: %v", def.hosts)
	}
	port := strings.TrimPrefix(f.args[0], "--remote-debugging-port=")
	for _, h := range loc.hosts {
		if h != "127.0.0.1:"+port {
			t.Fatalf("request to %s", h)
		}
	}
}

func TestFindBrowsers(t *testing.T) {
	old := detectDefault
	defer func() { detectDefault = old }()
	detectDefault = func(string) string { return "edge" }
	env := map[string]string{"ProgramFiles": `C:\PF`, "ProgramFiles(x86)": `C:\PF86`, "LOCALAPPDATA": `C:\L`, "PATH": "/usr/bin:/opt/b"}
	getenv := func(k string) string { return env[k] }
	have := map[string]bool{`C:\PF\Google\Chrome\Application\chrome.exe`: true, `C:\PF86\Microsoft\Edge\Application\msedge.exe`: true,
		"/usr/bin/chromium": true, "/opt/b/brave": true}
	got := FindBrowsers("windows", getenv, func(p string) bool { return have[p] })
	if len(got) != 2 || got[0].Family != "edge" || got[1].Family != "chrome" || got[1].Path != `C:\PF\Google\Chrome\Application\chrome.exe` {
		t.Fatalf("windows %+v", got)
	}
	got = FindBrowsers("linux", getenv, func(p string) bool { return have[p] })
	if len(got) != 2 || got[0].Family != "chromium" || got[1].Path != "/opt/b/brave" {
		t.Fatalf("linux %+v", got)
	}
}

func TestNoBrowser(t *testing.T) {
	for _, goos := range []string{"windows", "darwin", "linux"} {
		if got := FindBrowsers(goos, func(string) string { return "x" }, func(string) bool { return false }); len(got) != 0 {
			t.Fatalf("%s: %+v", goos, got)
		}
	}
	if _, err := Capture(context.Background(), Browser{}, Spotify, Options{}); !errors.Is(err, ErrNoBrowser) {
		t.Fatal(err)
	}
}

// TestLiveBrowserLogin opens the real installed browser at the Spotify login; sign in by hand.
func TestLiveBrowserLogin(t *testing.T) {
	if os.Getenv("ANTRA_LIVE") != "1" {
		t.Skip("ANTRA_LIVE=1 and a manual sign-in only")
	}
	tick, dialWait = time.Second, 30*time.Second
	bs := FindBrowsers(runtime.GOOS, os.Getenv, func(p string) bool { _, err := os.Stat(p); return err == nil })
	if len(bs) == 0 {
		t.Skip("no browser installed")
	}
	r, err := Capture(context.Background(), bs[0], Spotify, Options{})
	t.Logf("browser %s: cookie captured: %v, err: %v", bs[0].Label, r.SpDC != "", err) // never the value
}
