package main

import (
	"context"
	"errors"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/browserlogin"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/mylib"
	"github.com/anandprtp/Antra/desktop/internal/secrets"
)

// ConnState is what the webview sees of a connection: never the credential itself (C7-R3).
type ConnState struct {
	Connected bool
	Name      string
	Err       string // for the log only: the UI shows fixed copy chosen by Code
	Code      string // "" connected, "refused" (the value was turned down), "failed" (network, service or disk)
}

// connFail builds a refused or failed answer and logs its detail (already redacted by plain).
func connFail(service, code, msg string) ConnState {
	log.Printf("[mylibrary] %s not connected (%s): %s", service, code, msg)
	return ConnState{Err: msg, Code: code}
}

type MyLibStatus struct{ Spotify, Apple ConnState }

type SpotifyLibraryResult struct {
	Lib mylib.SpotifyLibrary
	Err string
}

type AppleLibraryResult struct {
	Lib mylib.AppleLibrary
	Err string
}

// BrowserLoginState is polled by the connect dialog. It never holds a captured value.
type BrowserLoginState struct {
	Service string
	Stage   string // idle|launching|waiting|validating|done|failed|cancelled
	Browser string
	Message string
	Conn    *ConnState
}

const (
	secSpDC     = "spotify_sp_dc"
	secAppleUsr = "apple_user_token"
	secAppleDev = "apple_dev_token"

	needSpotify = "Connect your Spotify account in My Library"
	needApple   = "Connect your Apple Music account in My Library"
	noBrowser   = "No Chrome, Edge, Brave or Chromium was found on this computer. Paste the value instead."
)

// mylibState is the My Library state of one App (kept beside it: App's fields live in app.go).
type mylibState struct {
	mu      sync.Mutex
	store   *secrets.Store
	sp      *meta.Spotify // the user instance for the stored sp_dc
	spName  string
	spNamed bool

	login       BrowserLoginState
	loginCancel context.CancelFunc
	loginDone   chan struct{} // closed when the running capture has finished (browser killed, profile removed)

	// Test seams; zero = the real thing.
	spWeb, spAPI, spCT, spSPC string
	apWeb, apAMP              string
	findBrowsers              func() []browserlogin.Browser
	launch                    func(string, []string) (browserlogin.Proc, error)
	tempDir                   string
	capture                   func(context.Context, browserlogin.Browser, browserlogin.Kind, browserlogin.Options) (browserlogin.Result, error)
}

var mylibStates sync.Map // *App -> *mylibState

func (a *App) ml() *mylibState {
	v, _ := mylibStates.LoadOrStore(a, &mylibState{login: BrowserLoginState{Stage: "idle"}})
	return v.(*mylibState)
}

func (a *App) secretStore() (*secrets.Store, error) {
	st := a.ml()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.store == nil {
		acc, err := a.acct()
		if err != nil {
			return nil, err
		}
		st.store = secrets.Open(acc.dir)
	}
	return st.store, nil
}

func (st *mylibState) newSpotify(spdc string) *meta.Spotify {
	return &meta.Spotify{SpDC: spdc, Web: st.spWeb, API: st.spAPI, ClientTokenBase: st.spCT, SPClient: st.spSPC}
}

// userSpotify is the cached user instance, or nil when not connected.
func (a *App) userSpotify() *meta.Spotify {
	store, err := a.secretStore()
	if err != nil {
		return nil
	}
	v := store.Get(secSpDC)
	st := a.ml()
	st.mu.Lock()
	defer st.mu.Unlock()
	if v == "" {
		st.sp = nil
		return nil
	}
	if st.sp == nil || st.sp.SpDC != v {
		st.sp, st.spNamed = st.newSpotify(v), false
	}
	return st.sp
}

func (a *App) userApple() (mylib.Apple, bool) {
	store, err := a.secretStore()
	if err != nil {
		return mylib.Apple{}, false
	}
	tok := store.Get(secAppleUsr)
	if tok == "" {
		return mylib.Apple{}, false
	}
	return a.appleWith(tok, store.Get(secAppleDev)), true
}

func (a *App) appleWith(userTok, dev string) mylib.Apple {
	st := a.ml()
	return mylib.Apple{A: &meta.Apple{UserToken: userTok, Web: st.apWeb, AMPBase: st.apAMP},
		Storefront: a.Settings().AppleStorefront, DevToken: dev}
}

// plain turns an error into dialog copy with any of vals cut out.
func plain(err error, vals ...string) string {
	s := err.Error()
	for _, v := range vals {
		if v = strings.TrimSpace(v); len(v) >= 4 {
			s = strings.ReplaceAll(s, v, "[redacted]")
		}
	}
	return s
}

func credShapeOK(v string) bool {
	return v != "" && len(v) <= 8192 && !strings.ContainsAny(v, " \t\r\n;\"'")
}

// MyLibraryStatus says which accounts are connected and their display names.
func (a *App) MyLibraryStatus() MyLibStatus {
	var s MyLibStatus
	if sp := a.userSpotify(); sp != nil {
		st := a.ml()
		st.mu.Lock()
		named, name := st.spNamed, st.spName
		st.mu.Unlock()
		if !named { // once per session: the name is not stored
			ctx, cancel := context.WithTimeout(a.context(), 15*time.Second)
			n, _ := mylib.Spotify{S: sp}.Name(ctx) // a failure is remembered too: no 15 s retry per call
			cancel()
			st.mu.Lock()
			st.spName, st.spNamed, name = n, true, n
			st.mu.Unlock()
		}
		s.Spotify = ConnState{Connected: true, Name: name}
	}
	if _, ok := a.userApple(); ok {
		s.Apple = ConnState{Connected: true, Name: "Apple Music"}
	}
	return s
}

// ConnectSpotify checks the cookie with Spotify and stores it only when it signs in.
func (a *App) ConnectSpotify(spdc string) ConnState {
	spdc = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(spdc), "sp_dc="))
	if !credShapeOK(spdc) {
		return connFail("spotify", "refused", "That does not look like an sp_dc cookie value.")
	}
	store, err := a.secretStore()
	if err != nil {
		return connFail("spotify", "failed", err.Error())
	}
	st := a.ml()
	sp := st.newSpotify(spdc)
	ctx, cancel := context.WithTimeout(a.context(), 30*time.Second)
	defer cancel()
	name, err := mylib.Spotify{S: sp}.Name(ctx)
	if errors.Is(err, meta.ErrSpotifyCookie) {
		return connFail("spotify", "refused", "Spotify did not accept that sp_dc cookie. Copy it again from open.spotify.com while signed in.")
	}
	if err != nil {
		return connFail("spotify", "failed", "Could not check the cookie with Spotify: "+plain(err, spdc))
	}
	if err := store.Set(secSpDC, spdc); err != nil {
		return connFail("spotify", "failed", "Could not save the cookie: "+plain(err, spdc))
	}
	st.mu.Lock()
	st.sp, st.spName, st.spNamed = sp, name, true
	st.mu.Unlock()
	return ConnState{Connected: true, Name: name}
}

// ConnectApple checks the media-user-token with Apple and stores it only when it works.
func (a *App) ConnectApple(userToken string) ConnState {
	return a.connectApple(strings.TrimSpace(userToken), "")
}

// connectApple validates with the scraped web token, then dev (a captured Bearer); stores both on success.
func (a *App) connectApple(tok, dev string) ConnState {
	if !credShapeOK(tok) {
		return connFail("apple", "refused", "That does not look like a media-user-token.")
	}
	store, err := a.secretStore()
	if err != nil {
		return connFail("apple", "failed", err.Error())
	}
	if dev == "" {
		dev = store.Get(secAppleDev)
	}
	ap := a.appleWith(tok, dev)
	ctx, cancel := context.WithTimeout(a.context(), 30*time.Second)
	defer cancel()
	if err := ap.Validate(ctx); err != nil {
		code := "failed"
		if errors.Is(err, mylib.ErrRefused) {
			code = "refused"
		}
		return connFail("apple", code, plain(err, tok, dev, strings.TrimPrefix(dev, "Bearer ")))
	}
	if dev != "" && dev != store.Get(secAppleDev) {
		if err := store.Set(secAppleDev, dev); err != nil {
			return connFail("apple", "failed", "Could not save the Apple Music session: "+plain(err, dev, strings.TrimPrefix(dev, "Bearer ")))
		}
	}
	if err := store.Set(secAppleUsr, tok); err != nil {
		return connFail("apple", "failed", "Could not save the token: "+plain(err, tok))
	}
	return ConnState{Connected: true, Name: "Apple Music"}
}

func (a *App) DisconnectSpotify() {
	if store, err := a.secretStore(); err == nil {
		store.Clear(secSpDC)
	}
	st := a.ml()
	st.mu.Lock()
	st.sp, st.spName, st.spNamed = nil, "", false
	st.mu.Unlock()
}

func (a *App) DisconnectApple() {
	if store, err := a.secretStore(); err == nil {
		store.Clear(secAppleUsr)
		store.Clear(secAppleDev)
	}
}

func (a *App) SpotifyLibrary() SpotifyLibraryResult {
	sp := a.userSpotify()
	if sp == nil {
		return SpotifyLibraryResult{Err: needSpotify}
	}
	ctx, cancel := context.WithTimeout(a.context(), 2*time.Minute)
	defer cancel()
	lib, err := mylib.Spotify{S: sp}.Library(ctx)
	if err != nil {
		msg := plain(err, sp.SpDC)
		log.Printf("[mylibrary] spotify library: %s", msg)
		return SpotifyLibraryResult{Err: msg}
	}
	return SpotifyLibraryResult{Lib: lib}
}

func (a *App) AppleLibrary() AppleLibraryResult {
	ap, ok := a.userApple()
	if !ok {
		return AppleLibraryResult{Err: needApple}
	}
	ctx, cancel := context.WithTimeout(a.context(), 2*time.Minute)
	defer cancel()
	lib, err := ap.Library(ctx)
	if err != nil {
		msg := plain(err, ap.A.UserToken, ap.DevToken)
		log.Printf("[mylibrary] apple library: %s", msg)
		return AppleLibraryResult{Err: msg}
	}
	return AppleLibraryResult{Lib: lib}
}

// libraryLoader routes the My Library pseudo-links to the user's own clients.
func (a *App) libraryLoader(l links.Link) (meta.Loader, error) {
	switch l.Kind {
	case links.Liked:
		sp := a.userSpotify()
		if sp == nil {
			return nil, errors.New(needSpotify)
		}
		return mylib.Spotify{S: sp}, nil
	case links.LibrarySongs, links.LibraryPlaylist:
		ap, ok := a.userApple()
		if !ok {
			return nil, errors.New(needApple)
		}
		return ap, nil
	}
	return nil, nil
}

// --- browser login (C7-R4) ---

func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && !fi.IsDir() }

// BrowserLoginStart opens the user's browser at the service's login page; one at a time.
func (a *App) BrowserLoginStart(service string) BrowserLoginState {
	var kind browserlogin.Kind
	switch service {
	case "spotify":
		kind = browserlogin.Spotify
	case "apple":
		kind = browserlogin.Apple
	default:
		return BrowserLoginState{Service: service, Stage: "failed", Message: "Unknown service."}
	}
	st := a.ml()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.loginCancel != nil {
		return st.login
	}
	find := st.findBrowsers
	if find == nil {
		find = func() []browserlogin.Browser { return browserlogin.FindBrowsers(runtime.GOOS, os.Getenv, fileExists) }
	}
	bs := find()
	if len(bs) == 0 {
		st.login = BrowserLoginState{Service: service, Stage: "failed", Message: noBrowser}
		return st.login
	}
	capture := st.capture
	if capture == nil {
		capture = browserlogin.Capture
	}
	ctx, cancel := context.WithCancel(a.context())
	st.loginCancel, st.loginDone = cancel, make(chan struct{})
	st.login = BrowserLoginState{Service: service, Stage: "launching", Browser: bs[0].Label, Message: "Opening " + bs[0].Label + "…"}
	go a.runBrowserLogin(ctx, cancel, st.loginDone, service, kind, bs[0], capture,
		browserlogin.Options{Launch: st.launch, TempDir: st.tempDir})
	return st.login
}

func (a *App) setLogin(f func(*BrowserLoginState)) {
	st := a.ml()
	st.mu.Lock()
	f(&st.login)
	st.mu.Unlock()
}

func (a *App) runBrowserLogin(ctx context.Context, cancel context.CancelFunc, done chan struct{}, service string, kind browserlogin.Kind,
	b browserlogin.Browser, capture func(context.Context, browserlogin.Browser, browserlogin.Kind, browserlogin.Options) (browserlogin.Result, error),
	o browserlogin.Options) {
	// The terminal state and the end of the run are published in one locked step, so a
	// start right after a finished login always starts a new one.
	finish := func(f func(*BrowserLoginState)) {
		cancel()
		st := a.ml()
		st.mu.Lock()
		f(&st.login)
		st.loginCancel = nil
		st.mu.Unlock()
		close(done)
	}
	o.OnStatus = func(s browserlogin.Status) {
		a.setLogin(func(l *BrowserLoginState) { l.Stage, l.Message = s.Stage, s.Message })
	}
	res, err := capture(ctx, b, kind, o)
	if err != nil {
		stage := "failed"
		if errors.Is(err, browserlogin.ErrCancelled) {
			stage = "cancelled"
		}
		msg := plain(err, res.SpDC, res.AppleUserToken, res.AppleBearer)
		if errors.Is(err, browserlogin.ErrNoBrowser) {
			msg = noBrowser
		}
		finish(func(l *BrowserLoginState) { l.Stage, l.Message = stage, msg })
		return
	}
	a.setLogin(func(l *BrowserLoginState) { l.Stage, l.Message = "validating", "Checking your session…" })
	var c ConnState
	if kind == browserlogin.Spotify {
		c = a.ConnectSpotify(res.SpDC)
	} else {
		c = a.connectApple(res.AppleUserToken, res.AppleBearer)
		if c.Connected && res.Storefront != "" {
			if s := a.Settings(); s.AppleStorefront != res.Storefront {
				s.AppleStorefront = res.Storefront
				a.SetSettings(s) // best effort: a missing music folder refuses the save
			}
		}
	}
	finish(func(l *BrowserLoginState) {
		l.Conn = &c
		if c.Connected {
			l.Stage, l.Message = "done", "Connected."
		} else {
			l.Stage, l.Message = "failed", c.Err
		}
	})
}

// stopBrowserLogin cancels a running browser login and waits (up to 5 s) until the browser
// is killed and its temporary profile removed. For app shutdown (wired in OnShutdown by Task 13).
func (a *App) stopBrowserLogin() {
	st := a.ml()
	st.mu.Lock()
	cancel, done := st.loginCancel, st.loginDone
	st.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// BrowserLoginStatus is polled by the dialog while it is open.
func (a *App) BrowserLoginStatus() BrowserLoginState {
	st := a.ml()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.login
}

// BrowserLoginCancel stops a running browser login (the browser is closed and its profile removed).
func (a *App) BrowserLoginCancel() {
	st := a.ml()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.loginCancel != nil {
		st.loginCancel()
	}
}
