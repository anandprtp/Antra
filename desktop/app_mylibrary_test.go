package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	fpath "path/filepath"
	"runtime"
	"strings"
	"sync"
	satomic "sync/atomic"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/browserlogin"
	"github.com/anandprtp/Antra/desktop/internal/links"
)

const (
	fakeSpDC   = "AQfake-sp-dc-value-1234567890"
	fakeAppTok = "fake-media-user-token-0987654321"
	fakeBearer = "Bearer fakecapturedbearer55555"
	fakeJWT    = "eyJhbGciOiJIUzI1NiJ9.eyJleHAiOjQxMDI0NDQ4MDB9.c2ln"
)

func mlJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// mlFake serves a Spotify user (token, clienttoken, pathfinder v1) and an Apple library on one origin.
func mlFake(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "sp_dc="+fakeSpDC {
			w.WriteHeader(401)
			return
		}
		mlJSON(w, map[string]any{"accessToken": "usertok", "clientId": "cid", "accessTokenExpirationTimestampMs": time.Now().Add(time.Hour).UnixMilli()})
	})
	mux.HandleFunc("/v1/clienttoken", func(w http.ResponseWriter, r *http.Request) {
		mlJSON(w, map[string]any{"response_type": "RESPONSE_GRANTED_TOKEN_RESPONSE", "granted_token": map[string]string{"token": "ct"}})
	})
	mux.HandleFunc("/pathfinder/v1/query", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Op string `json:"operationName"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		var d any = map[string]any{}
		switch b.Op {
		case "profileAttributes":
			d = map[string]any{"me": map[string]any{"profile": map[string]any{"name": "Tess"}}}
		case "fetchLibraryTracks":
			d = map[string]any{"me": map[string]any{"library": map[string]any{"tracks": map[string]any{"totalCount": 1, "items": []any{
				map[string]any{"track": map[string]any{"_uri": "spotify:track:0000000000000000000001", "data": map[string]any{"name": "One",
					"artists": map[string]any{"items": []any{map[string]any{"profile": map[string]any{"name": "A"}}}}}}}}}}}}
		case "libraryV3":
			d = map[string]any{"me": map[string]any{"libraryV3": map[string]any{"items": []any{}}}}
		}
		mlJSON(w, map[string]any{"data": d})
	})
	mux.HandleFunc("/us/browse", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<script src="/assets/index-1.js"></script>`)
	})
	mux.HandleFunc("/assets/index-1.js", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `x="%s"`, fakeJWT) })
	mux.HandleFunc("/v1/me/library/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Music-User-Token") != fakeAppTok {
			w.WriteHeader(401)
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/v1/me/library") {
		case "/songs":
			mlJSON(w, map[string]any{"data": []any{map[string]any{"attributes": map[string]any{"name": "S", "artistName": "A"}}}, "meta": map[string]any{"total": 1}})
		case "/playlists":
			mlJSON(w, map[string]any{"data": []any{map[string]any{"id": "p.x", "attributes": map[string]any{"name": "Mine"}}}})
		default:
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func mlApp(t *testing.T, srv *httptest.Server) (*App, string) {
	dir := t.TempDir()
	st, err := newAccountState("http://127.0.0.1:1", dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{acc: st}
	t.Cleanup(func() { mylibStates.Delete(a) })
	m := a.ml()
	m.spWeb, m.spAPI, m.spCT, m.spSPC, m.apWeb, m.apAMP = srv.URL, srv.URL, srv.URL, srv.URL, srv.URL, srv.URL
	return a, dir
}

func secretFiles(t *testing.T, dir string) map[string]string {
	out := map[string]string{}
	es, _ := fpath.Glob(fpath.Join(dir, "*.secret"))
	for _, p := range es {
		b, _ := os.ReadFile(p)
		out[fpath.Base(p)] = string(b)
	}
	return out
}

func noLeak(t *testing.T, what string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	for _, s := range []string{fakeSpDC, fakeAppTok, strings.TrimPrefix(fakeBearer, "Bearer ")} {
		if strings.Contains(string(b), s) {
			t.Fatalf("%s leaks a credential: %s", what, b)
		}
	}
}

func waitLogin(t *testing.T, a *App) BrowserLoginState {
	t.Helper()
	for i := 0; i < 200; i++ {
		s := a.BrowserLoginStatus()
		noLeak(t, "BrowserLoginStatus", s)
		if s.Stage == "done" || s.Stage == "failed" || s.Stage == "cancelled" {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("login never finished")
	return BrowserLoginState{}
}

func TestNoCredentialInBindings(t *testing.T) {
	srv := mlFake(t)

	// a failed connect writes no file
	a, dir := mlApp(t, srv)
	c := a.ConnectSpotify("AQwrong-cookie-value-xx")
	noLeak(t, "ConnectSpotify", c)
	if c.Connected || c.Err == "" || strings.Contains(c.Err, "AQwrong") {
		t.Fatalf("%+v", c)
	}
	if c := a.ConnectApple("wrong-user-token-value"); c.Connected || strings.Contains(c.Err, "wrong-user-token") {
		t.Fatalf("%+v", c)
	}
	if f := secretFiles(t, dir); len(f) != 0 {
		t.Fatalf("failed connect wrote %v", f)
	}

	// paste
	c = a.ConnectSpotify(" " + fakeSpDC + " ")
	noLeak(t, "ConnectSpotify", c)
	if !c.Connected || c.Name != "Tess" {
		t.Fatalf("%+v", c)
	}
	ca := a.ConnectApple(fakeAppTok)
	noLeak(t, "ConnectApple", ca)
	if !ca.Connected {
		t.Fatalf("%+v", ca)
	}
	for name, v := range map[string]any{"MyLibraryStatus": a.MyLibraryStatus(), "SpotifyLibrary": a.SpotifyLibrary(),
		"AppleLibrary": a.AppleLibrary(), "BrowserLoginStatus": a.BrowserLoginStatus()} {
		noLeak(t, name, v)
	}
	if s := a.MyLibraryStatus(); !s.Spotify.Connected || !s.Apple.Connected || s.Spotify.Name != "Tess" {
		t.Fatalf("%+v", s)
	}
	if r := a.AppleLibrary(); r.Err != "" || r.Lib.SongsCount != 1 || r.Lib.Playlists[0].URL != "apple-music://library/playlist/p.x" {
		t.Fatalf("%+v", r)
	}
	f := secretFiles(t, dir)
	if f["spotify_sp_dc.secret"] != fakeSpDC || f["apple_user_token.secret"] != fakeAppTok {
		t.Fatalf("secret files %v", f)
	}
	if b, _ := os.ReadFile(fpath.Join(dir, "settings.json")); strings.Contains(string(b), fakeSpDC) || strings.Contains(string(b), fakeAppTok) {
		t.Fatal("credential in settings.json")
	}
	a.DisconnectSpotify()
	a.DisconnectApple()
	if f := secretFiles(t, dir); len(f) != 0 || a.MyLibraryStatus().Spotify.Connected {
		t.Fatalf("disconnect left %v", f)
	}

	// browser capture
	b, dir2 := mlApp(t, srv)
	m := b.ml()
	m.findBrowsers = func() []browserlogin.Browser {
		return []browserlogin.Browser{{Family: "chrome", Label: "Chrome", Path: "x"}}
	}
	m.capture = func(ctx context.Context, br browserlogin.Browser, k browserlogin.Kind, o browserlogin.Options) (browserlogin.Result, error) {
		o.OnStatus(browserlogin.Status{Stage: "waiting", Message: "Sign in"})
		if k == browserlogin.Spotify {
			return browserlogin.Result{SpDC: fakeSpDC}, nil
		}
		return browserlogin.Result{AppleUserToken: fakeAppTok, AppleBearer: fakeBearer, Storefront: "gb"}, nil
	}
	noLeak(t, "BrowserLoginStart", b.BrowserLoginStart("spotify"))
	if s := waitLogin(t, b); s.Stage != "done" || s.Conn == nil || !s.Conn.Connected || s.Browser != "Chrome" {
		t.Fatalf("%+v", s)
	}
	noLeak(t, "BrowserLoginStart", b.BrowserLoginStart("apple"))
	if s := waitLogin(t, b); s.Stage != "done" || !s.Conn.Connected {
		t.Fatalf("%+v", s)
	}
	f = secretFiles(t, dir2)
	if f["spotify_sp_dc.secret"] != fakeSpDC || f["apple_user_token.secret"] != fakeAppTok || f["apple_dev_token.secret"] != fakeBearer {
		t.Fatalf("secret files %v", f)
	}
	for name, v := range map[string]any{"MyLibraryStatus": b.MyLibraryStatus(), "SpotifyLibrary": b.SpotifyLibrary(), "AppleLibrary": b.AppleLibrary()} {
		noLeak(t, name, v)
	}
}

func TestBrowserLoginNoBrowser(t *testing.T) {
	a, _ := mlApp(t, mlFake(t))
	a.ml().findBrowsers = func() []browserlogin.Browser { return nil }
	s := a.BrowserLoginStart("spotify")
	if s.Stage != "failed" || !strings.Contains(s.Message, "Paste") {
		t.Fatalf("%+v", s)
	}
}

func TestBrowserLoginCancelAndOneAtATime(t *testing.T) {
	a, dir := mlApp(t, mlFake(t))
	m := a.ml()
	m.findBrowsers = func() []browserlogin.Browser { return []browserlogin.Browser{{Label: "Edge", Path: "x"}} }
	started := make(chan struct{})
	m.capture = func(ctx context.Context, _ browserlogin.Browser, _ browserlogin.Kind, _ browserlogin.Options) (browserlogin.Result, error) {
		close(started)
		<-ctx.Done()
		return browserlogin.Result{}, browserlogin.ErrCancelled
	}
	a.BrowserLoginStart("spotify")
	<-started
	if s := a.BrowserLoginStart("apple"); s.Service != "spotify" {
		t.Fatalf("a second start replaced the running one: %+v", s)
	}
	a.BrowserLoginCancel()
	if s := waitLogin(t, a); s.Stage != "cancelled" {
		t.Fatalf("%+v", s)
	}
	if f := secretFiles(t, dir); len(f) != 0 {
		t.Fatalf("%v", f)
	}
	// a failed capture is a plain message and stores nothing
	m.capture = func(context.Context, browserlogin.Browser, browserlogin.Kind, browserlogin.Options) (browserlogin.Result, error) {
		return browserlogin.Result{}, browserlogin.ErrTimeout
	}
	a.BrowserLoginStart("spotify")
	if s := waitLogin(t, a); s.Stage != "failed" || s.Message != browserlogin.ErrTimeout.Error() {
		t.Fatalf("%+v", s)
	}
}

func TestLibraryLinksRouting(t *testing.T) {
	a, _ := mlApp(t, mlFake(t))
	for raw, want := range map[string]string{
		"https://open.spotify.com/collection/tracks":             "Connect your Spotify account in My Library",
		"apple-music://library/songs":                            "Connect your Apple Music account in My Library",
		"https://open.spotify.com/artist/0TnOYISbd1XYRBk9myaseg": "Open artists in Search",
	} {
		l, err := links.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.loaderForLink(l); err == nil || err.Error() != want {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	a.ConnectSpotify(fakeSpDC)
	l, _ := links.Parse("https://open.spotify.com/collection/tracks")
	ld, err := a.loaderForLink(l)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ld.Load(context.Background(), l)
	if err != nil || len(r.Tracks) != 1 || r.Title != "Liked Songs" || r.Link != l.Raw {
		t.Fatalf("%+v %v", r, err)
	}
	a.ConnectApple(fakeAppTok)
	l, _ = links.Parse("apple-music://library/songs")
	if ld, err = a.loaderForLink(l); err != nil {
		t.Fatal(err)
	}
	if r, err = ld.Load(context.Background(), l); err != nil || len(r.Tracks) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if l, _ := links.Parse("https://open.spotify.com/album/4aawyAB9vmqN3uQ7FjRGTy"); func() bool { ld, err := a.loaderForLink(l); return err != nil || ld == nil }() {
		t.Fatal("album routing broken")
	}
}

type stopProc struct {
	killed satomic.Bool
	exit   chan struct{}
	once   sync.Once
}

func (p *stopProc) Kill() error {
	p.killed.Store(true)
	p.once.Do(func() { close(p.exit) })
	return nil
}
func (p *stopProc) Wait() error { <-p.exit; return nil }

func TestStopBrowserLogin(t *testing.T) { stopLoginCase(t, (*App).stopBrowserLogin) }

// TestShutdownStopsBrowserLogin: quitting during a browser login kills the browser and removes its profile (T6-A).
func TestShutdownStopsBrowserLogin(t *testing.T) { stopLoginCase(t, (*App).shutdown) }

func stopLoginCase(t *testing.T, stop func(*App)) {
	a, _ := mlApp(t, mlFake(t))
	m := a.ml()
	tmp := t.TempDir()
	p := &stopProc{exit: make(chan struct{})}
	launched := make(chan struct{})
	m.findBrowsers = func() []browserlogin.Browser {
		return []browserlogin.Browser{{Family: "chrome", Label: "Chrome", Path: "x"}}
	}
	m.launch = func(string, []string) (browserlogin.Proc, error) { close(launched); return p, nil }
	m.tempDir = tmp
	a.BrowserLoginStart("spotify")
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatal("the fake browser was never launched")
	}
	stop(a)
	if !p.killed.Load() {
		t.Fatal("browser not killed on quit")
	}
	if es, _ := os.ReadDir(tmp); len(es) != 0 {
		t.Fatalf("profile left on quit: %v", es)
	}
}

func TestStartRightAfterFinish(t *testing.T) {
	a, _ := mlApp(t, mlFake(t))
	m := a.ml()
	m.findBrowsers = func() []browserlogin.Browser { return []browserlogin.Browser{{Label: "Edge", Path: "x"}} }
	m.capture = func(context.Context, browserlogin.Browser, browserlogin.Kind, browserlogin.Options) (browserlogin.Result, error) {
		return browserlogin.Result{}, browserlogin.ErrTimeout
	}
	for i := 0; i < 300; i++ {
		svc := []string{"spotify", "apple"}[i%2]
		if s := a.BrowserLoginStart(svc); s.Service != svc {
			t.Fatalf("round %d: start returned the old state %+v", i, s)
		}
		for end := time.Now().Add(5 * time.Second); a.BrowserLoginStatus().Stage != "failed"; runtime.Gosched() {
			if time.Now().After(end) {
				t.Fatalf("round %d never finished", i)
			}
		}
	}
}

// TestConnStateCode: the UI picks its sentence from a code, never from Go's English (Task 12 follow-up).
func TestConnStateCode(t *testing.T) {
	srv := mlFake(t)
	a, _ := mlApp(t, srv)
	for name, c := range map[string]ConnState{
		"bad shape":       a.ConnectSpotify("has space"),
		"spotify refused": a.ConnectSpotify("AQwrong-cookie-value-xx"),
		"apple refused":   a.ConnectApple("wrong-user-token-value"),
	} {
		if c.Connected || c.Code != "refused" {
			t.Errorf("%s: %+v", name, c)
		}
	}
	if c := a.ConnectSpotify(fakeSpDC); !c.Connected || c.Code != "" {
		t.Fatalf("connected: %+v", c)
	}
	down, _ := mlApp(t, srv)
	srv2 := httptest.NewServer(http.NotFoundHandler())
	srv2.Close() // nothing listens: a network failure
	m := down.ml()
	m.spWeb, m.spAPI, m.spCT, m.spSPC, m.apWeb, m.apAMP = srv2.URL, srv2.URL, srv2.URL, srv2.URL, srv2.URL, srv2.URL
	if c := down.ConnectSpotify(fakeSpDC); c.Connected || c.Code != "failed" {
		t.Errorf("spotify down: %+v", c)
	}
	if c := down.ConnectApple(fakeAppTok); c.Connected || c.Code != "failed" {
		t.Errorf("apple down: %+v", c)
	}
}
