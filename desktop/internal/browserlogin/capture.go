package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind is the service to sign in to.
type Kind int

const (
	Spotify Kind = iota
	Apple
)

const (
	spotifyLoginURL = "https://accounts.spotify.com/en/login?continue=https%3A%2F%2Fopen.spotify.com%2F"
	appleLoginURL   = "https://music.apple.com/us/browse"
)

var (
	ErrNoBrowser     = errors.New("no Chrome, Edge, Brave or Chromium was found on this computer")
	ErrTimeout       = errors.New("timed out waiting for the sign-in")
	ErrCancelled     = errors.New("sign-in cancelled")
	ErrBrowserClosed = errors.New("the browser window was closed before the sign-in finished")
)

// Proc is the launched browser process.
type Proc interface {
	Kill() error
	Wait() error
}

// Status is a progress note for the dialog ("launching", "waiting"). It never holds a captured value.
type Status struct{ Stage, Message string }

type Options struct {
	Timeout  time.Duration                                  // 0 = 5 min Spotify, 3 min Apple
	Launch   func(path string, args []string) (Proc, error) // nil = os/exec
	TempDir  string                                         // "" = os.TempDir()
	OnStatus func(Status)
}

// Result holds the captured credentials; the caller stores them and must not log them.
type Result struct{ SpDC, AppleUserToken, AppleBearer, Storefront string }

// tick is the poll period; dialWait bounds the wait for the DevTools endpoint. Tests shorten both.
var (
	tick     = time.Second
	dialWait = 30 * time.Second
)

var storefrontRe = regexp.MustCompile(`music\.apple\.com/([a-z]{2})/`)

// Capture starts b with a fresh temporary profile at the login page and waits until
// the user has signed in. The browser is always killed and the profile removed.
func Capture(ctx context.Context, b Browser, kind Kind, o Options) (Result, error) {
	if b.Path == "" {
		return Result{}, ErrNoBrowser
	}
	timeout, login := o.Timeout, spotifyLoginURL
	if kind == Apple {
		login = appleLoginURL
	}
	if timeout <= 0 {
		timeout = 5 * time.Minute
		if kind == Apple {
			timeout = 3 * time.Minute
		}
	}
	launch := o.Launch
	if launch == nil {
		launch = execLaunch
	}
	status := func(stage, msg string) {
		if o.OnStatus != nil {
			o.OnStatus(Status{stage, msg})
		}
	}
	tmp := o.TempDir
	if tmp == "" {
		tmp = os.TempDir()
	}
	port, err := freePort()
	if err != nil {
		return Result{}, err
	}
	fam := b.Family
	if fam == "" {
		fam = "browser"
	}
	dir, err := os.MkdirTemp(tmp, "antra_"+fam+"_login_")
	if err != nil {
		return Result{}, err
	}
	p := strconv.Itoa(port)
	args := []string{"--remote-debugging-port=" + p,
		"--remote-allow-origins=" + endpoint(port), // Chrome refuses a DevTools websocket from any other origin
		"--user-data-dir=" + dir, "--no-first-run", "--no-default-browser-check", "--new-window", login}
	status("launching", "Opening "+b.Label+"…")
	proc, err := launch(b.Path, args)
	if err != nil {
		removeDir(dir)
		return Result{}, fmt.Errorf("could not open %s: %w", b.Label, err)
	}
	exited := make(chan struct{})
	go func() { proc.Wait(); close(exited) }()
	defer func() {
		proc.Kill()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
		}
		removeDir(dir)
	}()

	dctx, cancel := context.WithTimeout(ctx, dialWait)
	go func() {
		select {
		case <-exited:
			cancel()
		case <-dctx.Done():
		}
	}()
	c, err := dial(dctx, port)
	cancel()
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return Result{}, ErrCancelled
		case closed(exited):
			return Result{}, ErrBrowserClosed
		case errors.Is(err, errNotLocal):
			return Result{}, err
		}
		return Result{}, fmt.Errorf("could not reach %s: %w", b.Label, err)
	}
	defer c.close()

	r := run{ctx: ctx, c: c, port: port, exited: exited, deadline: time.After(timeout)}
	if kind == Apple {
		status("waiting", "Sign in to Apple Music in "+b.Label+". Antra picks up your session by itself.")
		return r.apple()
	}
	status("waiting", "Sign in to Spotify in "+b.Label+". Antra picks up your session by itself.")
	return r.spotify()
}

func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

type run struct {
	ctx      context.Context
	c        *conn
	port     int
	exited   chan struct{}
	deadline <-chan time.Time
}

// stopped reports why the wait should end, if it should.
func (r *run) stopped() error {
	switch {
	case r.ctx.Err() != nil:
		return ErrCancelled
	case closed(r.exited), closed(r.c.done):
		return ErrBrowserClosed
	}
	select {
	case <-r.deadline:
		return ErrTimeout
	default:
		return nil
	}
}

// next waits for one tick or event; ev is set for an event.
func (r *run) next(t *time.Ticker) (ev *event, err error) {
	if err := r.stopped(); err != nil {
		return nil, err
	}
	select {
	case <-r.ctx.Done():
		return nil, ErrCancelled
	case <-r.exited:
		return nil, ErrBrowserClosed
	case <-r.c.done:
		return nil, ErrBrowserClosed
	case <-r.deadline:
		return nil, ErrTimeout
	case e := <-r.c.events:
		return &e, nil
	case <-t.C:
		return nil, nil
	}
}

type tab struct{ ID, Type, URL string }

func (r *run) tabs() []tab {
	var ts []tab
	getLocal(r.ctx, r.port, "/json", &ts)
	return ts
}

func (r *run) attach(id string) string {
	res, err := r.c.call(r.ctx, "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, "")
	var v struct {
		SessionID string `json:"sessionId"`
	}
	if err != nil || json.Unmarshal(res, &v) != nil {
		return ""
	}
	return v.SessionID
}

func (r *run) spotify() (Result, error) {
	t := time.NewTicker(tick)
	defer t.Stop()
	sid := ""
	for {
		if sid == "" {
			for _, tb := range r.tabs() {
				if tb.Type == "page" {
					if sid = r.attach(tb.ID); sid != "" {
						r.c.call(r.ctx, "Network.enable", nil, sid)
					}
					break
				}
			}
		}
		if sid != "" {
			res, err := r.c.call(r.ctx, "Network.getCookies", map[string]any{"urls": []string{"https://open.spotify.com"}}, sid)
			var v struct {
				Cookies []struct{ Name, Value string } `json:"cookies"`
			}
			if err != nil || json.Unmarshal(res, &v) != nil {
				sid = "" // the tab went away: attach again
			}
			for _, ck := range v.Cookies {
				if ck.Name == "sp_dc" && strings.HasPrefix(ck.Value, "AQ") {
					return Result{SpDC: ck.Value}, nil
				}
			}
		}
		for {
			ev, err := r.next(t)
			if err != nil {
				return Result{}, err
			}
			if ev == nil {
				break
			}
		}
	}
}

func (r *run) apple() (Result, error) {
	t := time.NewTicker(tick)
	defer t.Stop()
	var res Result
	sessions := map[string]bool{}
	setup := func(sid string) {
		if sid == "" || sessions[sid] {
			return
		}
		sessions[sid] = true
		r.c.call(r.ctx, "Network.enable", nil, sid)
		r.c.call(r.ctx, "Page.enable", nil, sid)
		r.c.call(r.ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": appleProbeJS}, sid)
	}
	take := func(h map[string]string) {
		auth := h["authorization"]
		mut := h["music-user-token"]
		if mut == "" {
			mut = h["media-user-token"]
		}
		if strings.HasPrefix(auth, "Bearer ") && mut != "" {
			res.AppleBearer, res.AppleUserToken = auth, mut
		}
	}
	r.c.call(r.ctx, "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true}, "")
	for _, tb := range r.tabs() {
		if tb.Type == "page" {
			setup(r.attach(tb.ID))
		}
	}
	for n := 0; ; {
		if res.AppleBearer != "" && res.AppleUserToken != "" {
			res.Storefront = "us"
			for _, tb := range r.tabs() {
				if m := storefrontRe.FindStringSubmatch(tb.URL); m != nil {
					res.Storefront = m[1]
					break
				}
			}
			return res, nil
		}
		ev, err := r.next(t)
		if err != nil {
			return Result{}, err
		}
		if ev != nil {
			switch ev.Method {
			case "Target.attachedToTarget":
				var p struct {
					SessionID  string `json:"sessionId"`
					TargetInfo struct {
						Type string `json:"type"`
					} `json:"targetInfo"`
				}
				if json.Unmarshal(ev.Params, &p) == nil && p.TargetInfo.Type == "page" {
					setup(p.SessionID)
				}
			case "Network.requestWillBeSent":
				var p struct {
					Request struct {
						Headers map[string]any `json:"headers"`
					} `json:"request"`
				}
				if json.Unmarshal(ev.Params, &p) == nil {
					h := map[string]string{}
					for k, v := range p.Request.Headers {
						if s, ok := v.(string); ok {
							h[strings.ToLower(k)] = s
						}
					}
					take(h)
				}
			}
			continue
		}
		if n%5 == 0 { // the fetch/XHR probe catches headers set in page script
			for sid := range sessions {
				out, err := r.c.call(r.ctx, "Runtime.evaluate", map[string]any{"returnByValue": true,
					"expression": `(function(){ try { return JSON.stringify(window.__antraAppleCapture || {}); } catch(e) { return '{}'; } })()`}, sid)
				var v struct {
					Result struct {
						Value string `json:"value"`
					} `json:"result"`
				}
				var store map[string]string
				if err == nil && json.Unmarshal(out, &v) == nil && json.Unmarshal([]byte(v.Result.Value), &store) == nil {
					take(map[string]string{"authorization": store["authorization"], "music-user-token": store["music_user_token"]})
				}
			}
		}
		if n == 30 || n == 60 || n == 90 { // a reload makes the player call the API again
			for _, tb := range r.tabs() {
				if tb.Type == "page" && strings.Contains(tb.URL, "music.apple.com") {
					if sid := r.attach(tb.ID); sid != "" {
						r.c.call(r.ctx, "Page.navigate", map[string]any{"url": appleLoginURL}, sid)
					}
					break
				}
			}
		}
		n++
	}
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// removeDir deletes the temporary profile, retrying for up to 5 s (Windows keeps it locked briefly).
func removeDir(dir string) {
	for end := time.Now().Add(5 * time.Second); ; {
		if os.RemoveAll(dir) == nil {
			return
		}
		if time.Now().After(end) {
			log.Printf("browserlogin: could not remove the temporary browser profile %s", filepath.Base(dir))
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

type execProc struct{ cmd *exec.Cmd }

func (p execProc) Kill() error { return p.cmd.Process.Kill() }
func (p execProc) Wait() error { return p.cmd.Wait() }

func execLaunch(path string, args []string) (Proc, error) {
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return execProc{cmd}, nil
}

// appleProbeJS records the Authorization and music-user-token headers the web
// player sets on fetch/XHR (the public Antra _APPLE_PROBE_JS).
const appleProbeJS = `(function() {
  const key = "__antraAppleCapture";
  const store = window[key] = window[key] || {};
  const normalizeHeaders = (input) => {
    const out = {};
    if (!input) return out;
    try { if (input instanceof Headers) { input.forEach((v, n) => { out[String(n).toLowerCase()] = String(v); }); return out; } } catch (_) {}
    try { if (Array.isArray(input)) { for (const p of input) { if (Array.isArray(p) && p.length >= 2) out[String(p[0]).toLowerCase()] = String(p[1]); } return out; } } catch (_) {}
    try { for (const [n, v] of Object.entries(input)) out[String(n).toLowerCase()] = String(v); } catch (_) {}
    return out;
  };
  const record = (h) => {
    const auth = h["authorization"] || "";
    const mut = h["music-user-token"] || h["media-user-token"] || "";
    if (auth.startsWith("Bearer ") && mut) { store.authorization = auth; store.music_user_token = mut; }
  };
  if (!window.__antraAppleProbeInstalled) {
    window.__antraAppleProbeInstalled = true;
    const of = window.fetch.bind(window);
    window.fetch = async (...a) => { try { record(normalizeHeaders((a[1] || {}).headers)); } catch (_) {} return of(...a); };
    const oo = XMLHttpRequest.prototype.open, os = XMLHttpRequest.prototype.setRequestHeader, osend = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.open = function(...a) { this.__antraHeaders = {}; return oo.apply(this, a); };
    XMLHttpRequest.prototype.setRequestHeader = function(n, v) { try { this.__antraHeaders[String(n).toLowerCase()] = String(v); } catch (_) {} return os.apply(this, arguments); };
    XMLHttpRequest.prototype.send = function(b) { try { record(this.__antraHeaders || {}); } catch (_) {} return osend.apply(this, arguments); };
  }
})();`
