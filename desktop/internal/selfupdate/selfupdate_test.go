package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRelease is a GitHub-shaped release server: /latest/download/latest.json, /download/v<v>/<file>.
type fakeRelease struct {
	t        *testing.T
	priv     ed25519.PrivateKey
	pub      ed25519.PublicKey
	version  string
	payload  []byte
	manifest []byte
	sig      []byte
	hook     func(w http.ResponseWriter, r *http.Request) bool // true: handled
}

func newFake(t *testing.T, version string, payload []byte) *fakeRelease {
	pub, priv, _ := ed25519.GenerateKey(nil)
	f := &fakeRelease{t: t, priv: priv, pub: pub, version: version, payload: payload}
	f.sign(f.build(nil))
	return f
}

func (f *fakeRelease) build(edit func(m *Manifest)) []byte {
	sum := sha256.Sum256(f.payload)
	m := Manifest{Version: f.version, Assets: map[string]Asset{
		"windows/amd64": {Name: "Antra.exe", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(f.payload))},
		"linux/amd64":   {Name: "Antra-Linux.AppImage", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(f.payload))},
	}}
	if edit != nil {
		edit(&m)
	}
	b, _ := json.Marshal(m)
	return b
}

func (f *fakeRelease) sign(manifest []byte) { f.manifest, f.sig = manifest, Sign(f.priv, manifest) }

func (f *fakeRelease) serve() (Source, func()) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.hook != nil && f.hook(w, r) {
			return
		}
		tag := "/download/v" + f.version + "/"
		switch {
		case r.URL.Path == "/latest/download/latest.json":
			w.Write(f.manifest)
		case r.URL.Path == tag+"latest.json.sig":
			w.Write(f.sig)
		case strings.HasPrefix(r.URL.Path, tag):
			w.Write(f.payload)
		default:
			http.NotFound(w, r)
		}
	}))
	s, ok := Local(srv.URL)
	if !ok {
		f.t.Fatalf("Local(%s) refused", srv.URL)
	}
	return s, srv.Close
}

func check(t *testing.T, f *fakeRelease, current, platform string) (*Release, error) {
	s, stop := f.serve()
	defer stop()
	return Check(context.Background(), http.DefaultClient, s, f.pub, current, platform)
}

func TestCheckFindsNewer(t *testing.T) {
	f := newFake(t, "3.0.1", []byte("new build"))
	r, err := check(t, f, "3.0.0", "windows/amd64")
	if err != nil || r == nil || r.Version != "3.0.1" || r.Asset.Name != "Antra.exe" {
		t.Fatalf("got %+v, %v", r, err)
	}
	if !strings.HasSuffix(r.URL, "/download/v3.0.1/Antra.exe") || !strings.HasSuffix(r.NotesURL, "/tag/v3.0.1") {
		t.Fatalf("urls %s %s", r.URL, r.NotesURL)
	}
}

func TestCheckRefuses(t *testing.T) {
	other, _, _ := ed25519.GenerateKey(nil)
	cases := map[string]struct {
		edit    func(f *fakeRelease)
		current string
		want    error
	}{
		"tampered manifest": {edit: func(f *fakeRelease) {
			f.manifest = bytes.Replace(f.manifest, []byte(`"size":9`), []byte(`"size":8`), 1)
		}, want: ErrSignature},
		"wrong key":         {edit: func(f *fakeRelease) { f.pub = other }, want: ErrSignature},
		"garbage signature": {edit: func(f *fakeRelease) { f.sig = []byte("not base64!!") }, want: ErrSignature},
		"missing signature": {edit: func(f *fakeRelease) {
			f.hook = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.HasSuffix(r.URL.Path, ".sig") {
					http.NotFound(w, r)
					return true
				}
				return false
			}
		}, want: ErrSignature},
		"malformed json": {edit: func(f *fakeRelease) { f.sign([]byte(`{"version":"3.0.1","assets":`)) }, want: ErrManifest},
		"pre-release": {edit: func(f *fakeRelease) {
			f.version = "3.1.0-rc.1"
			f.sign(f.build(nil))
		}, want: ErrManifest},
		"bad sha in signed manifest": {edit: func(f *fakeRelease) {
			f.sign(f.build(func(m *Manifest) { a := m.Assets["windows/amd64"]; a.SHA256 = "zz"; m.Assets["windows/amd64"] = a }))
		}, want: ErrManifest},
		"path in asset name": {edit: func(f *fakeRelease) {
			f.sign(f.build(func(m *Manifest) {
				a := m.Assets["windows/amd64"]
				a.Name = "../evil.exe"
				m.Assets["windows/amd64"] = a
			}))
		}, want: ErrManifest},
		"no file for platform": {edit: func(f *fakeRelease) {
			f.sign(f.build(func(m *Manifest) { delete(m.Assets, "windows/amd64") }))
		}, want: ErrNoAsset},
		"no release yet": {edit: func(f *fakeRelease) {
			f.hook = func(w http.ResponseWriter, r *http.Request) bool { http.NotFound(w, r); return true }
		}, want: ErrNoRelease},
		"rate limited 403": {edit: func(f *fakeRelease) {
			f.hook = func(w http.ResponseWriter, r *http.Request) bool {
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(http.StatusForbidden)
				return true
			}
		}, want: ErrRateLimit},
		"server error": {edit: func(f *fakeRelease) {
			f.hook = func(w http.ResponseWriter, r *http.Request) bool { w.WriteHeader(500); return true }
		}, want: ErrOffline},
		"oversized manifest": {edit: func(f *fakeRelease) { f.manifest = bytes.Repeat([]byte(" "), MaxManifest+10) }, want: ErrManifest},
		"redirect off host": {edit: func(f *fakeRelease) {
			f.hook = func(w http.ResponseWriter, r *http.Request) bool {
				http.Redirect(w, r, "http://example.com/latest.json", http.StatusFound)
				return true
			}
		}, want: ErrHost},
		"dev build": {current: "3.0.0-dev", want: ErrOff},
		"ci build":  {current: "0.0.0-ci", want: ErrOff},
		"no key":    {edit: func(f *fakeRelease) { f.pub = nil }, want: ErrOff},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, "3.0.1", []byte("new build"))
			if c.edit != nil {
				c.edit(f)
			}
			cur := c.current
			if cur == "" {
				cur = "3.0.0"
			}
			r, err := check(t, f, cur, "windows/amd64")
			if r != nil || !errors.Is(err, c.want) {
				t.Fatalf("got %+v, %v; want %v", r, err, c.want)
			}
		})
	}
	// negative control: the untouched fake does offer the update, so each refusal above is the edit's doing
	if r, err := check(t, newFake(t, "3.0.1", []byte("new build")), "3.0.0", "windows/amd64"); r == nil || err != nil {
		t.Fatalf("control: %v %v", r, err)
	}
}

func TestRateLimitCarriesRetryAfter(t *testing.T) {
	f := newFake(t, "3.0.1", []byte("x"))
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	_, err := check(t, f, "3.0.0", "windows/amd64")
	var rl *RateLimited
	if !errors.As(err, &rl) || rl.After != 90*time.Second {
		t.Fatalf("got %v", err)
	}
}

func TestNeverDowngradeOrSame(t *testing.T) {
	for _, cur := range []string{"3.0.1", "3.0.2", "4.0.0", "3.1.0"} {
		r, err := check(t, newFake(t, "3.0.1", []byte("x")), cur, "windows/amd64")
		if r != nil || err != nil {
			t.Fatalf("current %s: got %+v, %v", cur, r, err)
		}
	}
	if r, _ := check(t, newFake(t, "3.0.0", []byte("x")), "3.0.0-rc.2", "windows/amd64"); r == nil {
		t.Fatal("a release candidate should move to its release")
	}
}

func TestVersions(t *testing.T) {
	for v, ok := range map[string]bool{"3.0.0": true, "v3.10.2": true, "3.0": false, "3.0.0-rc.1": false, "3.0.01": false,
		"3.0.0.1": false, "a.b.c": false, "3.0.-1": false, "": false, "999999.0.0": false} {
		if _, got := ParseVersion(v); got != ok {
			t.Errorf("ParseVersion(%q) = %v", v, got)
		}
	}
	for c, want := range map[[2]string]bool{{"3.0.1", "3.0.0"}: true, {"3.10.0", "3.9.9"}: true, {"3.0.0", "3.0.0"}: false,
		{"2.9.9", "3.0.0"}: false, {"3.0.0", "3.0.0-rc.1"}: true, {"3.0.1", "3.0.0-dev"}: false, {"3.0.1-rc.1", "3.0.0"}: false} {
		if got := Newer(c[0], c[1]); got != want {
			t.Errorf("Newer(%s, %s) = %v", c[0], c[1], got)
		}
	}
}

func TestSourceHosts(t *testing.T) {
	for _, bad := range []string{"https://127.0.0.1:1", "http://10.0.0.1:80", "http://example.com:80", "http://127.0.0.1", "http://u:p@127.0.0.1:9"} {
		if _, ok := Local(bad); ok {
			t.Errorf("Local(%q) accepted", bad)
		}
	}
	g := GitHub(Repo)
	for raw, want := range map[string]bool{
		"https://github.com/anandprtp/Antra/releases/latest/download/latest.json": true,
		"https://release-assets.githubusercontent.com/x":                          true,
		"http://github.com/x":           false,
		"https://github.com:8443/x":     false,
		"https://evil.com/x":            false,
		"https://u@github.com/x":        false,
		"https://github.com.evil.com/x": false,
	} {
		if g.Allowed(raw) != want {
			t.Errorf("GitHub allows %s = %v", raw, !want)
		}
	}
}

func download(t *testing.T, f *fakeRelease) (string, error) {
	s, stop := f.serve()
	defer stop()
	r, err := Check(context.Background(), http.DefaultClient, s, f.pub, "3.0.0", "windows/amd64")
	if err != nil || r == nil {
		t.Fatalf("check: %v %v", r, err)
	}
	part := filepath.Join(t.TempDir(), "Antra.exe.part")
	var last int64
	err = Download(context.Background(), http.DefaultClient, s, r, part, func(d, _ int64) { last = d })
	if err == nil && last != int64(len(f.payload)) {
		t.Fatalf("progress ended at %d", last)
	}
	return part, err
}

func TestDownload(t *testing.T) {
	part, err := download(t, newFake(t, "3.0.1", []byte("the new build")))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(part); string(b) != "the new build" {
		t.Fatalf("got %q", b)
	}
}

func TestDownloadRefuses(t *testing.T) {
	cases := map[string]struct {
		serve func(w http.ResponseWriter)
		want  error
	}{
		"tampered file": {func(w http.ResponseWriter) { w.Write([]byte("the bad build")) }, ErrChecksum},
		"short file":    {func(w http.ResponseWriter) { w.Write([]byte("the new")) }, ErrSize},
		"long file":     {func(w http.ResponseWriter) { w.Write([]byte("the new build and more")) }, ErrSize},
		"rate limited":  {func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) }, ErrRateLimit},
		"interrupted": {func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "13")
			w.Write([]byte("the n"))
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
		}, ErrOffline},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, "3.0.1", []byte("the new build"))
			f.hook = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.HasSuffix(r.URL.Path, "/Antra.exe") {
					c.serve(w)
					return true
				}
				return false
			}
			part, err := download(t, f)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if _, serr := os.Stat(part); !os.IsNotExist(serr) {
				t.Fatal("part file left behind")
			}
		})
	}
}

func TestDownloadCancelled(t *testing.T) {
	f := newFake(t, "3.0.1", bytes.Repeat([]byte("x"), 1<<20))
	s, stop := f.serve()
	defer stop()
	r, _ := Check(context.Background(), http.DefaultClient, s, f.pub, "3.0.0", "windows/amd64")
	ctx, cancel := context.WithCancel(context.Background())
	part := filepath.Join(t.TempDir(), "p")
	err := Download(ctx, http.DefaultClient, s, r, part, func(d, _ int64) {
		if d > 1000 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("cancelled download succeeded")
	}
	if _, serr := os.Stat(part); !os.IsNotExist(serr) {
		t.Fatal("part file left behind")
	}
}

func TestInstallKinds(t *testing.T) {
	for _, x := range []struct {
		goos, exe, appimage string
		flatpak             bool
		want                Kind
		target              string
	}{
		{"windows", `C:\Antra\Antra.exe`, "", false, KindExe, `C:\Antra\Antra.exe`},
		{"darwin", "/Applications/Antra.app/Contents/MacOS/Antra", "", false, KindApp, "/Applications/Antra.app"},
		{"darwin", "/usr/local/bin/Antra", "", false, KindManual, ""},
		{"linux", "/tmp/.mount_x/usr/bin/Antra", "/home/u/Antra-Linux.AppImage", false, KindAppImage, "/home/u/Antra-Linux.AppImage"},
		{"linux", "/usr/bin/Antra", "", false, KindManual, ""},
		{"linux", "/app/bin/Antra", "", true, KindFlatpak, ""},
		{"linux", "/app/bin/Antra", "/home/u/Antra-Linux.AppImage", true, KindFlatpak, ""},
	} {
		target, _, k := Install(x.goos, x.exe, x.appimage, x.flatpak)
		if k != x.want || filepath.ToSlash(target) != filepath.ToSlash(x.target) {
			t.Errorf("%+v: got %s %s", x, k, target)
		}
	}
}

func TestSwapAndRestore(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "Antra.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	next := target + ".part"
	os.WriteFile(next, []byte("new"), 0o755)
	if err := Swap(target, next); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Fatalf("target %q", b)
	}
	if err := Restore(target); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatalf("after restore %q", b)
	}
	// a swap whose new file is missing leaves the current copy in place
	if err := Swap(target, filepath.Join(dir, "missing")); !errors.Is(err, ErrCannotSwap) {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatalf("failed swap lost the current copy: %q", b)
	}
	Cleanup(target)
	if _, err := os.Stat(target + ".old"); !os.IsNotExist(err) {
		t.Fatal(".old not cleaned")
	}
}

func tgz(t *testing.T, entries map[string]string, link bool) string {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range entries {
		if strings.HasSuffix(name, "/") {
			tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755})
			continue
		}
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	if link {
		tw.WriteHeader(&tar.Header{Name: "Antra.app/Contents/evil", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	}
	tw.Close()
	zw.Close()
	p := filepath.Join(t.TempDir(), "a.app.tar.gz")
	os.WriteFile(p, buf.Bytes(), 0o644)
	return p
}

func TestStageApp(t *testing.T) {
	target := filepath.Join(t.TempDir(), "Antra.app")
	os.MkdirAll(filepath.Join(target, "Contents", "MacOS"), 0o755)
	os.WriteFile(filepath.Join(target, "Contents", "MacOS", "Antra"), []byte("old"), 0o755)
	good := tgz(t, map[string]string{"Antra.app/": "", "Antra.app/Contents/MacOS/Antra": "new", "Antra.app/Contents/Info.plist": "p"}, false)
	next, err := Stage(KindApp, good, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := Swap(target, next); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(target, "Contents", "MacOS", "Antra")); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Fatal("staging dir left")
	}
	for name, p := range map[string]string{
		"symlink":    tgz(t, map[string]string{"Antra.app/Contents/MacOS/Antra": "x"}, true),
		"dotdot":     tgz(t, map[string]string{"Antra.app/../../escape": "x"}, false),
		"absolute":   tgz(t, map[string]string{"/Antra.app/x": "x"}, false),
		"two tops":   tgz(t, map[string]string{"Antra.app/x": "x", "Other.app/y": "y"}, false),
		"not an app": tgz(t, map[string]string{"Antra/x": "x"}, false),
	} {
		if _, err := Stage(KindApp, p, filepath.Join(t.TempDir(), "Antra.app")); err == nil {
			t.Errorf("%s: unpacked", name)
		}
	}
}

func TestStartedMarker(t *testing.T) {
	dir := t.TempDir()
	m := NewMarker(dir)
	t.Setenv(MarkerEnv, filepath.Base(m))
	if !Started(dir) {
		t.Fatal("marker not written")
	}
	if _, err := os.Stat(m); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../x.ok", "antra-update-zz.ok", `..\antra-update-0123456789abcdef.ok`, ""} {
		t.Setenv(MarkerEnv, bad)
		if Started(dir) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestSignRoundTrip(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	k, err := ParseKey(base64.StdEncoding.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRelease{payload: []byte("x"), version: "3.0.1"}
	m := f.build(nil)
	if _, err := Verify(k, m, Sign(priv, m)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "  ", "AAAA", "not base64"} {
		if _, err := ParseKey(bad); !errors.Is(err, ErrOff) {
			t.Errorf("ParseKey(%q) = %v", bad, err)
		}
	}
}

// TestMain doubles as the "new version" for TestRelaunch: started with SELFUPDATE_HELPER it acts and exits.
func TestMain(m *testing.M) {
	switch os.Getenv("SELFUPDATE_HELPER") {
	case "good":
		Started(os.Getenv("SELFUPDATE_DIR"))
		time.Sleep(200 * time.Millisecond)
		os.Exit(0)
	case "crash":
		os.Exit(3)
	case "hang":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRelaunch(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	t.Setenv("SELFUPDATE_DIR", dir)
	for mode, want := range map[string]bool{"good": true, "crash": false, "hang": false} {
		t.Setenv("SELFUPDATE_HELPER", mode)
		start := time.Now()
		if got := Relaunch(exe, NewMarker(dir), 2*time.Second); got != want {
			t.Errorf("%s: Relaunch = %v", mode, got)
		}
		if time.Since(start) > 10*time.Second {
			t.Errorf("%s: waited too long", mode)
		}
	}
}
