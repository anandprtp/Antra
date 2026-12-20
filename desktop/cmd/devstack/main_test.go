package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/account"
	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// The real sign-in code and the real free-lane client, end to end against the dev stack.
func TestDevStackSignInAndStream(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	site := "http://" + srv.Listener.Addr().String()
	srv.Config.Handler, _ = handler(site)
	srv.Start()
	defer srv.Close()
	host, port := splitHostPort(t, srv.Listener.Addr().String())
	account.UseLocalSite(host, port) // test process only

	ctx := context.Background()
	c, err := account.StartLogin(ctx)
	if err != nil || c.VerifyURL != srv.URL+"/verify" {
		t.Fatalf("start: %v %+v", err, c)
	}
	if _, err := account.Poll(ctx, c.DeviceCode); err != account.ErrPending {
		t.Fatalf("first poll: %v", err)
	}
	at, err := account.Poll(ctx, c.DeviceCode)
	if err != nil || at != "at_good" {
		t.Fatalf("second poll: %q %v", at, err)
	}
	dir := t.TempDir()
	key, _, _ := devicekey.LoadOrCreate(dir)
	lane := freelane.New(srv.URL, key, freelane.NewStore(dir))
	if err := lane.Activate(ctx, at, "test"); err != nil {
		t.Fatal(err)
	}
	ids, err := lane.IDs(ctx, metaTrack(), false)
	if err != nil || ids.Deezer != "3135556" {
		t.Fatalf("ids %+v %v", ids, err)
	}
	st, err := lane.OpenStream(ctx, "deezer", "987654", "lossless", 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(st.Body)
	st.Body.Close()
	if !bytes.Equal(b, tone) || !bytes.HasPrefix(b, []byte("fLaC")) {
		t.Fatalf("stream body %d bytes", len(b))
	}
	// QZ-M1: a Qobuz album the public API refuses loads through the gateway lane
	q := meta.Qobuz{Base: srv.URL + "/nope", Web: srv.URL + "/nope", Lane: lane.QobuzMeta}
	r, err := q.Load(ctx, links.Link{Service: links.Qobuz, Kind: links.Album, ID: "devqobuz1"})
	if err != nil || len(r.Tracks) != 2 || r.Tracks[0].QobuzID != "900001" || r.Title != "Dev Qobuz Album" {
		t.Fatalf("qobuz lane %+v %v", r, err)
	}
}

func splitHostPort(t *testing.T, a string) (string, string) {
	h, p, err := net.SplitHostPort(a)
	if err != nil {
		t.Fatal(err)
	}
	return h, p
}

func metaTrack() meta.Track {
	return meta.Track{Title: "T", Artist: "A", ISRC: "USAAA0000001", DurationMs: 4000}
}
