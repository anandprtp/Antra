package secrets

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/applog"
)

type recordRT struct{ hosts []string }

func (r *recordRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r.hosts = append(r.hosts, req.URL.Host)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
}

func TestSecretsHostAllowList(t *testing.T) {
	// Allowed host reaches the next transport.
	rec := &recordRT{}
	c := &http.Client{Transport: HostGuard(rec, "api.music.apple.com", "open.spotify.com")}
	resp, err := c.Get("https://api.music.apple.com/v1/me/library/songs")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(rec.hosts) != 1 || rec.hosts[0] != "api.music.apple.com" {
		t.Fatalf("hosts %v", rec.hosts)
	}

	// Refused hosts never dial: every dial would land on this server and count.
	var conns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	tr2 := &http.Transport{DialContext: (&countDialer{n: &conns, addr: addr}).dial}
	g := &http.Client{Transport: HostGuard(tr2, "api.music.apple.com")}
	for _, u := range []string{
		"https://go.anandserver.cfd/go/v1/free/me",
		"https://feeds.example.com/rss",
		"http://api.music.apple.com/v1/me/library/songs", // plain http is refused too
		"https://api.music.apple.com.evil.tld/x",
		"https://api.music.apple.com:8443/x", // a bare host means port 443 only
	} {
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("Music-User-Token", "secret-value")
		_, err := g.Do(req)
		if !errors.Is(err, ErrHostNotAllowed) {
			t.Errorf("%s: err %v", u, err)
		}
	}
	if conns.Load() != 0 {
		t.Fatalf("dialled %d times", conns.Load())
	}
}

func TestStoreFilesAndNames(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if s.Has("spotify_sp_dc") || s.Get("spotify_sp_dc") != "" {
		t.Fatal("empty store has a value")
	}
	if err := s.Set("spotify_sp_dc", "AQfakeSpDcValue123456"); err != nil {
		t.Fatal(err)
	}
	if s.Get("spotify_sp_dc") != "AQfakeSpDcValue123456" || !s.Has("spotify_sp_dc") {
		t.Fatal("value not read back")
	}
	p := filepath.Join(dir, "spotify_sp_dc.secret")
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("leftover files: %v", ents)
	}
	// a new Store reads the same file
	if Open(dir).Get("spotify_sp_dc") != "AQfakeSpDcValue123456" {
		t.Fatal("reopen lost value")
	}
	for _, bad := range []string{"antra_api_key", "../spotify_sp_dc", "", "SPOTIFY_SP_DC"} {
		if err := s.Set(bad, "x"); err == nil {
			t.Errorf("%q accepted", bad)
		}
		if s.Get(bad) != "" || s.Has(bad) {
			t.Errorf("%q readable", bad)
		}
	}
	if err := s.Clear("spotify_sp_dc"); err != nil {
		t.Fatal(err)
	}
	if s.Has("spotify_sp_dc") {
		t.Fatal("cleared value still there")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("file not removed")
	}
	if err := s.Clear("apple_user_token"); err != nil {
		t.Fatal("clearing a missing secret must not fail:", err)
	}
	if err := s.Set("apple_user_token", "  "); err == nil {
		t.Fatal("blank value accepted")
	}
}

func TestStoreRegistersForRedaction(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "apple_dev_token.secret"), []byte("eyJfakeDevTokenFromDisk99"), 0o600)
	s := Open(dir) // values already on disk are registered at Open
	s.Set("apple_user_token", "FakeMediaUserToken42xyz")
	line := applog.Redact("got FakeMediaUserToken42xyz and eyJfakeDevTokenFromDisk99 ok")
	if strings.Contains(line, "FakeMediaUserToken42xyz") || strings.Contains(line, "eyJfakeDevTokenFromDisk99") || !strings.Contains(line, "ok") {
		t.Fatalf("line %q", line)
	}
}

type countDialer struct {
	n    *atomic.Int32
	addr string
}

func (d *countDialer) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	d.n.Add(1)
	return net.Dial("tcp", d.addr)
}

func TestHostGuardOrigin(t *testing.T) {
	rec := &recordRT{}
	c := &http.Client{Transport: HostGuard(rec, "http://127.0.0.1:5000", "api.music.apple.com")}
	for u, ok := range map[string]bool{
		"http://127.0.0.1:5000/x":           true,
		"http://127.0.0.1:5001/x":           false,
		"https://127.0.0.1:5000/x":          false,
		"https://api.music.apple.com:443/x": true,
	} {
		resp, err := c.Get(u)
		if ok != (err == nil) {
			t.Errorf("%s: %v", u, err)
		}
		if resp != nil {
			resp.Body.Close()
		}
	}
}
