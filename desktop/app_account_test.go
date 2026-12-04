package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/account"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
)

func testApp(t *testing.T) (*App, *freelanetest.Server) {
	t.Helper()
	fk := freelanetest.New(t)
	s, err := newAccountState(fk.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.acc = s
	a.pollLogin = func(context.Context, string) (string, error) { return freelanetest.GoodAT, nil }
	return a, fk
}

func TestSignInEndToEnd(t *testing.T) {
	a, fk := testApp(t)
	if a.AccountStatus().SignedIn {
		t.Fatal("signed in before sign-in")
	}
	fk.TracksToday = 7
	if r := a.SignInPoll("dc"); r.Status != "signed_in" {
		t.Fatalf("%+v", r)
	}
	st := a.AccountStatus()
	if !st.SignedIn || st.TracksToday != 7 || st.TracksPerDay != 2000 {
		t.Fatalf("%+v", st)
	}
	if fk.Devices() != 1 {
		t.Fatal("device not activated")
	}
}

func TestPollStatuses(t *testing.T) {
	a, _ := testApp(t)
	for err, want := range map[error]string{
		account.ErrPending: "pending", account.ErrSlowDown: "slow_down",
		account.ErrDenied: "denied", account.ErrExpired: "expired", errors.New("boom"): "error",
	} {
		a.pollLogin = func(context.Context, string) (string, error) { return "", err }
		if r := a.SignInPoll("x"); r.Status != want {
			t.Errorf("%v: %+v", err, r)
		}
	}
}

func TestTooManyDevices(t *testing.T) {
	a, fk := testApp(t)
	fk.MaxDevices = 0
	r := a.SignInPoll("dc")
	if r.Status != "error" || !strings.Contains(r.Error, "about 1 hour") || strings.Contains(r.Error, "0s") {
		t.Fatalf("want the wait time in the message: %+v", r)
	}
	if a.AccountStatus().SignedIn {
		t.Fatal("signed in despite refusal")
	}
}

func TestRevokedOnce(t *testing.T) {
	a, fk := testApp(t)
	a.SignInPoll("dc")
	fk.RevokeAll()
	for i := 0; i < 3; i++ {
		if a.AccountStatus().SignedIn {
			t.Fatal("still signed in after revoke")
		}
	}
	if fk.Hits["/go/v1/free/me"] != 1 || fk.Hits["/go/v1/free/renew"] != 1 {
		t.Fatalf("retry loop: %v", fk.Hits)
	}
}

func TestSignOut(t *testing.T) {
	a, fk := testApp(t)
	a.SignInPoll("dc")
	if err := a.SignOut(); err != nil {
		t.Fatal(err)
	}
	if fk.Devices() != 0 || a.AccountStatus().SignedIn {
		t.Fatal("not signed out")
	}
	if _, err := a.acc.store.LoadAT(); err == nil {
		t.Fatal("at.json kept")
	}
	if err := a.SignOut(); err != nil { // already signed out: no error
		t.Fatal(err)
	}
}

func TestSignOutServerDown(t *testing.T) {
	a, fk := testApp(t)
	a.SignInPoll("dc")
	fk.Force["/go/v1/free/deactivate"] = &freelanetest.Forced{Status: 503, Kind: "unavailable"}
	if err := a.SignOut(); err == nil {
		t.Fatal("want the server error")
	}
	if a.AccountStatus().SignedIn {
		t.Fatal("local session kept")
	}
}

func TestResetsAtIsNextUTCMidnight(t *testing.T) {
	a, _ := testApp(t)
	a.now = func() time.Time { return time.Date(2026, 12, 31, 23, 59, 0, 0, time.FixedZone("x", 5*3600)) }
	// 23:59 at +05:00 is 18:59 UTC on Dec 31.
	if got := a.AccountStatus().ResetsAt; got != "2027-01-01T00:00:00Z" {
		t.Fatal(got)
	}
}

func TestSignInStartError(t *testing.T) {
	a, _ := testApp(t)
	a.startLogin = func(context.Context) (account.Code, error) { return account.Code{}, errors.New("down") }
	if c := a.SignInStart(); c.Error == "" || c.UserCode != "" {
		t.Fatalf("%+v", c)
	}
	a.startLogin = func(context.Context) (account.Code, error) {
		return account.Code{DeviceCode: "d", UserCode: "AB-CD", VerifyURL: "https://antra.hoshi.cfd/x", Interval: 5, ExpiresIn: 600}, nil
	}
	if c := a.SignInStart(); c.UserCode != "AB-CD" || c.Interval != 5 || c.Error != "" {
		t.Fatalf("%+v", c)
	}
}

func TestHumanWait(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "try again later", 3 * time.Minute: "a few minutes", 30 * time.Minute: "about 30 minutes",
		time.Hour: "about 1 hour", 5 * time.Hour: "about 5 hours",
	} {
		if got := humanWait(d); !strings.Contains(got, want) || strings.Contains(got, "0s") {
			t.Errorf("%v: %q", d, got)
		}
	}
}

func TestTransientMeErrorKeepsSession(t *testing.T) {
	a, fk := testApp(t)
	a.SignInPoll("dc")
	fk.Force["/go/v1/free/me"] = &freelanetest.Forced{Status: 503, Kind: "unavailable"}
	st := a.AccountStatus()
	if !st.SignedIn || st.UsageKnown {
		t.Fatalf("%+v", st)
	}
	for _, f := range []string{"session.json", "at.json"} {
		if _, err := os.Stat(filepath.Join(a.acc.dir, f)); err != nil {
			t.Fatalf("%s lost: %v", f, err)
		}
	}
	delete(fk.Force, "/go/v1/free/me")
	if st := a.AccountStatus(); !st.SignedIn || !st.UsageKnown {
		t.Fatalf("%+v", st)
	}
}

func TestRevokedClearsAT(t *testing.T) {
	a, fk := testApp(t)
	a.SignInPoll("dc")
	fk.RevokeAll()
	a.AccountStatus()
	if _, err := a.acc.store.LoadAT(); err == nil {
		t.Fatal("at.json kept after revoke")
	}
}

func TestDeviceName(t *testing.T) {
	if deviceName("", errors.New("x")) != "Antra" || deviceName("", nil) != "Antra" || deviceName("pc", nil) != "Antra on pc" {
		t.Fatal("device name")
	}
}
