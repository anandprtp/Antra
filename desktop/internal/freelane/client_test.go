package freelane

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
)

var ctx = context.Background()

func newClient(t *testing.T, base string) (*Client, string) {
	t.Helper()
	dir := t.TempDir()
	k, _, err := devicekey.LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(base, k, NewStore(dir)), dir
}

func activated(t *testing.T) (*Client, *freelanetest.Server, string) {
	t.Helper()
	fk := freelanetest.New(t)
	c, dir := newClient(t, fk.URL)
	if err := c.Activate(ctx, freelanetest.GoodAT, "test pc"); err != nil {
		t.Fatalf("activate: %v", err)
	}
	return c, fk, dir
}

func doOK(t *testing.T, c *Client, path string) string {
	t.Helper()
	resp, err := c.Do(ctx, "GET", path, nil, nil)
	if err != nil {
		t.Fatalf("Do %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("Do %s: %d %s", path, resp.StatusCode, b)
	}
	return string(b)
}

// nearExpiry puts the token 1 h from expiry on both sides.
func nearExpiry(t *testing.T, fk *freelanetest.Server, dir string) {
	t.Helper()
	fk.ExpireTokens(time.Hour)
	st := NewStore(dir)
	s, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	s.ExpiresAt = time.Now().Add(time.Hour).Unix()
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
}

func TestActivateSavesSession(t *testing.T) {
	_, _, dir := activated(t)
	p := filepath.Join(dir, "session.json")
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	var s Session
	b, _ := os.ReadFile(p)
	if json.Unmarshal(b, &s) != nil || !strings.HasPrefix(s.Token, "ft_") || s.DeviceID == "" || s.ExpiresAt == 0 {
		t.Fatalf("session %s", b)
	}
	at, err := NewStore(dir).LoadAT()
	if err != nil || at != freelanetest.GoodAT {
		t.Fatalf("at %q %v", at, err)
	}
}

func TestActivateErrors(t *testing.T) {
	fk := freelanetest.New(t)
	c, dir := newClient(t, fk.URL)
	if err := c.Activate(ctx, "at_bad", "pc"); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("bad at: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); !os.IsNotExist(err) {
		t.Fatal("session saved on failure")
	}
	fk.MaxDevices = 0
	var le *LimitError
	if err := c.Activate(ctx, freelanetest.GoodAT, "pc"); !errors.As(err, &le) || le.Kind != "too_many_devices" {
		t.Fatalf("too many: %v", err)
	}
}

func TestDoSignsAndFakeVerifies(t *testing.T) {
	c, fk, _ := activated(t)
	doOK(t, c, "/go/v1/free/ids?isrc=USUM72401994&with=apple")
	if fk.Calls["/go/v1/free/ids"] != 1 {
		t.Fatalf("fake did not verify: %v", fk.Calls)
	}
}

func TestRenewBeforeCallNearExpiry(t *testing.T) {
	c, fk, dir := activated(t)
	old, _ := NewStore(dir).Load()
	nearExpiry(t, fk, dir) // inside the 6 h window
	doOK(t, c, "/go/v1/free/me")
	if fk.Calls["/go/v1/free/renew"] != 1 {
		t.Fatalf("no renew: %v", fk.Calls)
	}
	now, _ := NewStore(dir).Load()
	if now.Token == old.Token {
		t.Fatal("token not replaced")
	}
	doOK(t, c, "/go/v1/free/me")
	if fk.Calls["/go/v1/free/renew"] != 1 {
		t.Fatal("renewed again with a fresh token")
	}
}

func TestRenewSingleFlight(t *testing.T) {
	c, fk, dir := activated(t)
	nearExpiry(t, fk, dir)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			resp, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil)
			if err == nil {
				resp.Body.Close()
			}
			errs <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if fk.Calls["/go/v1/free/renew"] != 1 {
		t.Fatalf("renews %d", fk.Calls["/go/v1/free/renew"])
	}
}

func TestRenew401SignsOut(t *testing.T) {
	for _, near := range []bool{true, false} {
		c, fk, dir := activated(t)
		if near {
			nearExpiry(t, fk, dir)
		}
		fk.RevokeAll()
		if _, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil); !errors.Is(err, ErrSignedOut) {
			t.Fatalf("near=%v: %v", near, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "session.json")); !os.IsNotExist(err) {
			t.Fatalf("near=%v: session not removed", near)
		}
		if _, err := os.Stat(filepath.Join(dir, "device.key")); err != nil {
			t.Fatalf("near=%v: device key removed", near)
		}
	}
}

func TestUnavailable(t *testing.T) {
	c, fk, dir := activated(t)
	fk.Force["/go/v1/free/me"] = &freelanetest.Forced{Status: 503, Kind: "unavailable"}
	if _, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("503: %v", err)
	}
	fk.Close()
	if _, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("dial: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); err != nil {
		t.Fatal("session lost")
	}
}

func TestLimitErrors(t *testing.T) {
	c, fk, _ := activated(t)
	for _, kind := range []string{"daily_limit", "busy", "rate_limited", "too_many_devices"} {
		fk.Force["/go/v1/free/stream/deezer/1"] = &freelanetest.Forced{Status: 429, Kind: kind, RetryAfter: 120}
		_, err := c.Do(ctx, "GET", "/go/v1/free/stream/deezer/1", nil, nil)
		var le *LimitError
		if !errors.As(err, &le) || le.Kind != kind || le.RetryAfter != 120*time.Second {
			t.Fatalf("%s: %v", kind, err)
		}
	}
}

func TestClockSkewCorrected(t *testing.T) {
	c, fk, _ := activated(t)
	c.now = func() time.Time { return time.Now().Add(-5 * time.Minute) }
	doOK(t, c, "/go/v1/free/me")
	if fk.Hits["/go/v1/free/me"] != 2 || fk.Calls["/go/v1/free/renew"] != 0 {
		t.Fatalf("hits %v calls %v", fk.Hits, fk.Calls)
	}
	doOK(t, c, "/go/v1/free/me") // the offset is kept
	if fk.Hits["/go/v1/free/me"] != 3 {
		t.Fatalf("offset not kept: %v", fk.Hits)
	}
}

// A Date header that lies makes the correction useless: the user ends signed out,
// and the error also points at the clock.
func TestClockSkewUnfixable(t *testing.T) {
	c, fk, _ := activated(t)
	fk.DateLie = 10 * time.Minute
	c.now = func() time.Time { return time.Now().Add(-5 * time.Minute) }
	_, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil)
	if !errors.Is(err, ErrSignedOut) || !errors.Is(err, ErrClock) || !strings.Contains(err.Error(), "clock") {
		t.Fatalf("got %v", err)
	}
}

// Inside the server's 120 s window a 401 is a token problem, never the clock.
func TestSmallSkewRevokedSignsOut(t *testing.T) {
	c, fk, dir := activated(t)
	c.now = func() time.Time { return time.Now().Add(-60 * time.Second) }
	fk.RevokeAll()
	_, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil)
	if !errors.Is(err, ErrSignedOut) || errors.Is(err, ErrClock) {
		t.Fatalf("got %v", err)
	}
	if c.offset != 0 {
		t.Fatalf("offset changed for a 60 s skew: %v", c.offset)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); !os.IsNotExist(err) {
		t.Fatal("session kept")
	}
}

func TestBigSkewRevokedSignsOutKeepsOffset(t *testing.T) {
	c, fk, dir := activated(t)
	c.now = func() time.Time { return time.Now().Add(-5 * time.Minute) }
	fk.RevokeAll()
	if _, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("got %v", err)
	}
	if d := c.offset - 5*time.Minute; d > 2*time.Second || d < -2*time.Second {
		t.Fatalf("offset not kept: %v", c.offset)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); !os.IsNotExist(err) {
		t.Fatal("session kept")
	}
}

// Queries are sent already encoded; the fake checks the signature like the real server
// (decoded path + raw query), so an encoded non-ASCII value and an apostrophe round-trip.
func TestEncodedQueryRoundTrips(t *testing.T) {
	c, fk, _ := activated(t)
	q := url.Values{"title": {"Beyoncé's song"}, "artist": {"Ünïcode & co"}}.Encode()
	got := doOK(t, c, "/go/v1/free/lyrics?"+q)
	if fk.Calls["/go/v1/free/lyrics"] != 1 || !strings.Contains(got, "lyrics") {
		t.Fatalf("calls %v body %s", fk.Calls, got)
	}
}

func TestRawQueryRefused(t *testing.T) {
	c, fk, _ := activated(t)
	before := len(fk.Hits)
	for _, p := range []string{"/go/v1/free/lyrics?title=Beyoncé", "/go/v1/free/lyrics?title=it's",
		"/go/v1/free/lyrics?title=a b", `/go/v1/free/lyrics?title="x"`, "/go/v1/free/lyrics?t=%zz",
		"/go/v1/free/stream/a%20b", "/go/v1/free/stream/café"} {
		if _, err := c.Do(ctx, "GET", p, nil, nil); !errors.Is(err, ErrBadPath) {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if len(fk.Hits) != before {
		t.Fatalf("network call made: %v", fk.Hits)
	}
}

func TestRefusesNonFreePaths(t *testing.T) {
	c, fk, _ := activated(t)
	before := len(fk.Hits)
	for _, p := range []string{"/go/v1/me", "/go/v1/stream/deezer/1", "/go/v1/free/../me", "https://evil/go/v1/free/me",
		"/go/v1/freeX", "/go/v1/free//me", "/go/v1/free/%2e%2e/me"} {
		if _, err := c.Do(ctx, "GET", p, nil, nil); !errors.Is(err, ErrBadPath) {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if len(fk.Hits) != before || fk.Hits["/go/v1/me"] != 0 {
		t.Fatalf("network call made: %v", fk.Hits)
	}
}

func TestCorruptSessionIsSignedOut(t *testing.T) {
	c, fk, dir := activated(t)
	os.WriteFile(filepath.Join(dir, "session.json"), []byte("{not json"), 0o600)
	if _, err := c.Do(ctx, "GET", "/go/v1/free/me", nil, nil); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("got %v", err)
	}
	if _, err := c.Me(ctx); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("me %v", err)
	}
	if fk.Hits["/go/v1/free/me"] != 0 {
		t.Fatal("called with a corrupt session")
	}
}

func TestMeAndDeactivate(t *testing.T) {
	c, fk, dir := activated(t)
	fk.TracksToday = 7
	me, err := c.Me(ctx)
	if err != nil || me.Tier != "free" || len(me.Devices) != 1 || me.Usage.TracksToday != 7 || me.Usage.TracksPerDay != 2000 || me.ExpiresAt == 0 {
		t.Fatalf("me %+v %v", me, err)
	}
	if err := c.Deactivate(ctx, "d_nope"); err == nil {
		t.Fatal("deactivate unknown device succeeded")
	}
	if err := c.Deactivate(ctx, me.Devices[0].ID); err != nil {
		t.Fatal(err)
	}
	if fk.Devices() != 0 {
		t.Fatal("device not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); !os.IsNotExist(err) {
		t.Fatal("own device deactivated but session kept")
	}
}

func TestDoRetriesBody(t *testing.T) {
	c, fk, _ := activated(t)
	c.now = func() time.Time { return time.Now().Add(-5 * time.Minute) }
	resp, err := c.Do(ctx, "POST", "/go/v1/free/echo", strings.NewReader(`{"a":1}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || fk.Hits["/go/v1/free/echo"] != 2 {
		t.Fatalf("%d %v", resp.StatusCode, fk.Hits)
	}
}
