package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/account"
	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
)

// gatewayURL is the free lane; ANTRA_FREE_GATEWAY may replace it with a local dev stack (applyDevOverrides).
var gatewayURL = "https://go.anandserver.cfd"

// profile is the folder under the user config dir for the device key, tokens, settings and queue. Any dev override
// switches to Antra/dev, so a live token never reaches a local test server and dev runs never touch the real profile.
var profile = "Antra"

// localURL accepts only http://127.0.0.1:<port> or http://localhost:<port> (no path, user or query).
func localURL(raw string) (host, port string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || u.Port() == "" {
		return "", "", false
	}
	if h := u.Hostname(); h != "127.0.0.1" && h != "localhost" {
		return "", "", false
	}
	if n, err := strconv.Atoi(u.Port()); err != nil || n < 1 || n > 65535 {
		return "", "", false
	}
	return u.Hostname(), u.Port(), true
}

// applyDevOverrides reads ANTRA_FREE_GATEWAY and ANTRA_FREE_SITE once at startup. Unset = the live hosts.
func applyDevOverrides(getenv func(string) string) {
	if v := getenv("ANTRA_FREE_GATEWAY"); v != "" {
		if h, p, ok := localURL(v); ok {
			gatewayURL = "http://" + h + ":" + p
			profile = filepath.Join("Antra", "dev")
			log.Printf("dev: gateway is %s", gatewayURL)
		} else {
			log.Print("dev: ANTRA_FREE_GATEWAY ignored (only http://127.0.0.1:<port> or http://localhost:<port>)")
		}
	}
	if v := getenv("ANTRA_FREE_SITE"); v != "" {
		if h, p, ok := localURL(v); ok {
			account.UseLocalSite(h, p)
			profile = filepath.Join("Antra", "dev")
			log.Printf("dev: sign-in site is http://%s:%s", h, p)
		} else {
			log.Print("dev: ANTRA_FREE_SITE ignored (only http://127.0.0.1:<port> or http://localhost:<port>)")
		}
	}
	// the import's old-config folder, for testing on a copy: only in a dev session, only an existing folder
	if v := getenv("ANTRA_LEGACY_DIR"); v != "" {
		if fi, err := os.Stat(v); err == nil && fi.IsDir() && filepath.IsAbs(v) && profile == filepath.Join("Antra", "dev") {
			legacyDir = func() string { return v }
			log.Print("dev: the import reads the old config from ANTRA_LEGACY_DIR")
		} else {
			log.Print("dev: ANTRA_LEGACY_DIR ignored (only an existing folder, only with a loopback dev override)")
		}
	}
}

// SignInCode is what the sign-in screen shows. Error is set when sign-in could not start.
type SignInCode struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	VerifyURL  string `json:"verifyUrl"`
	Interval   int    `json:"interval"`
	ExpiresIn  int    `json:"expiresIn"`
	Error      string `json:"error"`
}

// SignInResult.Status: pending | slow_down | signed_in | denied | expired | error.
type SignInResult struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

type AccountStatus struct {
	SignedIn     bool   `json:"signedIn"`
	TracksToday  int    `json:"tracksToday"`
	TracksPerDay int    `json:"tracksPerDay"`
	UsageKnown   bool   `json:"usageKnown"` // false when the counts could not be fetched
	ResetsAt     string `json:"resetsAt"`   // next UTC midnight, RFC 3339
	Username     string `json:"username"`   // the website account name (from at.json), "" when unknown
}

// accountState is created lazily so a broken config dir shows up as a sign-in error, not a crash.
type accountState struct {
	dir   string
	store *freelane.Store
	lane  *freelane.Client
}

func newAccountState(base, dir string) (*accountState, error) {
	key, _, err := devicekey.LoadOrCreate(dir)
	if err != nil {
		return nil, err
	}
	st := freelane.NewStore(dir)
	return &accountState{dir: dir, store: st, lane: freelane.New(base, key, st)}, nil
}

func (a *App) acct() (*accountState, error) {
	a.acctMu.Lock()
	defer a.acctMu.Unlock()
	if a.acc == nil {
		cfg, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		if a.acc, err = newAccountState(gatewayURL, filepath.Join(cfg, profile)); err != nil {
			return nil, err
		}
	}
	return a.acc, nil
}

func (a *App) context() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) SignInStart() SignInCode {
	start := a.startLogin
	if start == nil {
		start = account.StartLogin
	}
	c, err := start(a.context())
	if err != nil {
		return SignInCode{Error: "Could not reach the Antra website: " + err.Error()}
	}
	return SignInCode{c.DeviceCode, c.UserCode, c.VerifyURL, c.Interval, c.ExpiresIn, ""}
}

func (a *App) SignInPoll(code string) SignInResult {
	poll := a.pollLogin
	if poll == nil {
		poll = account.Poll
	}
	ctx := a.context()
	at, err := poll(ctx, code)
	switch {
	case errors.Is(err, account.ErrPending):
		return SignInResult{Status: "pending"}
	case errors.Is(err, account.ErrSlowDown):
		return SignInResult{Status: "slow_down"}
	case errors.Is(err, account.ErrDenied):
		return SignInResult{Status: "denied", Error: "Sign-in was denied."}
	case errors.Is(err, account.ErrExpired):
		return SignInResult{Status: "expired", Error: "The sign-in code expired. Start again."}
	case err != nil:
		return SignInResult{Status: "error", Error: err.Error()}
	}
	s, err := a.acct()
	if err != nil {
		return SignInResult{Status: "error", Error: err.Error()}
	}
	host, herr := os.Hostname()
	if err := s.lane.Activate(ctx, at, deviceName(host, herr)); err != nil {
		return SignInResult{Status: "error", Error: activateMessage(err)}
	}
	return SignInResult{Status: "signed_in"}
}

func deviceName(host string, err error) string {
	if err != nil || host == "" {
		return "Antra"
	}
	return "Antra on " + host
}

func humanWait(d time.Duration) string {
	switch {
	case d <= 0:
		return "try again later"
	case d < 10*time.Minute:
		return "try again in a few minutes"
	case d < 45*time.Minute:
		return fmt.Sprintf("try again in about %d minutes", int(d.Minutes()))
	case d < 90*time.Minute:
		return "try again in about 1 hour"
	}
	return fmt.Sprintf("try again in about %d hours", int((d + 30*time.Minute).Hours()))
}

func activateMessage(err error) string {
	var le *freelane.LimitError
	if errors.As(err, &le) && le.Kind == "too_many_devices" {
		return "This account is signed in on too many devices. Sign out on another device, or " + humanWait(le.RetryAfter) + "."
	}
	if errors.As(err, &le) && le.Kind == "account_too_new" {
		return "New accounts can use the app one day after sign-up. Please " + humanWait(le.RetryAfter) + "."
	}
	if errors.As(err, &le) && le.Kind == "rate_limited" {
		return "Too many sign-ins from this network today. Please " + humanWait(le.RetryAfter) + "."
	}
	if errors.Is(err, freelane.ErrClock) {
		return err.Error()
	}
	if errors.Is(err, freelane.ErrUnavailable) {
		return "The Antra download service is unavailable right now. Try again in a few minutes."
	}
	return "Sign-in failed: " + err.Error()
}

// SignOut deactivates this device, then forgets the session and website token locally.
// Local state is cleared even if the server could not be reached; that error is returned.
func (a *App) SignOut() error {
	a.CancelDownload()
	s, err := a.acct()
	if err != nil {
		return err
	}
	var derr error
	if sess, lerr := s.store.Load(); lerr == nil {
		derr = s.lane.Deactivate(a.context(), sess.DeviceID)
		if errors.Is(derr, freelane.ErrSignedOut) {
			derr = nil
		}
	}
	s.store.Clear()
	if err := os.Remove(filepath.Join(s.dir, "at.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return derr
}

func (a *App) AccountStatus() AccountStatus {
	st := AccountStatus{ResetsAt: nextUTCMidnight(a.clock()).Format(time.RFC3339)}
	s, err := a.acct()
	if err != nil {
		return st
	}
	if _, err := s.store.Load(); err != nil {
		return st
	}
	t0 := time.Now()
	me, err := s.lane.Me(a.context())
	// The gateway answered unless this was a transport/server failure (a revoked session is an answer).
	ms, up := gwOutcome(err, int(time.Since(t0).Milliseconds()))
	gw.record(a.clock(), ms, up)
	if errors.Is(err, freelane.ErrSignedOut) {
		os.Remove(filepath.Join(s.dir, "at.json")) // revoked: session already cleared by the client; no retry
		return st
	}
	st.SignedIn = true
	st.Username = s.store.Username()
	if err == nil {
		st.UsageKnown = true
		st.TracksToday, st.TracksPerDay = me.Usage.TracksToday, me.Usage.TracksPerDay
	}
	return st
}

func (a *App) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func nextUTCMidnight(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, time.UTC)
}
