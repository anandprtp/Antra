package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/selfupdate"
)

// updRig: a signed fake release of 3.0.1 on loopback, and an App "running" 3.0.0 from a temp Antra.exe.
type updRig struct {
	a      *App
	target string
	served []byte // what the server sends for Antra.exe
	hits   atomic.Int32
	status atomic.Int32 // non-zero: every request answers this
}

func newUpdRig(t *testing.T, current string) *updRig {
	t.Helper()
	old := version
	version = current
	t.Cleanup(func() { version = old })
	pub, priv, _ := ed25519.GenerateKey(nil)
	build := []byte("Antra 3.0.1 build")
	sum := sha256.Sum256(build)
	m, _ := json.Marshal(selfupdate.Manifest{Version: "3.0.1", Assets: map[string]selfupdate.Asset{
		"windows/amd64": {Name: "Antra.exe", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(build))}}})
	sig := selfupdate.Sign(priv, m)
	r := &updRig{served: build}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.hits.Add(1)
		if s := r.status.Load(); s != 0 {
			w.WriteHeader(int(s))
			return
		}
		switch req.URL.Path {
		case "/latest/download/latest.json":
			w.Write(m)
		case "/download/v3.0.1/latest.json.sig":
			w.Write(sig)
		case "/download/v3.0.1/Antra.exe":
			w.Write(r.served)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	src, _ := selfupdate.Local(srv.URL)
	r.target = filepath.Join(t.TempDir(), "Antra.exe")
	os.WriteFile(r.target, []byte("Antra 3.0.0 build"), 0o755)
	r.a = NewApp()
	u := r.a.updates()
	u.src, u.pub, u.platform, u.kind, u.target, u.relaunch = src, pub, "windows/amd64", selfupdate.KindExe, r.target, r.target+".missing"
	u.wait, u.markDir, u.quit, u.busy = time.Second, t.TempDir(), func() {}, func() bool { return false }
	u.info = UpdateInfo{State: "idle", Kind: "exe", Current: version}
	return r
}

func (r *updRig) waitState(t *testing.T, states ...string) UpdateInfo {
	t.Helper()
	for i := 0; i < 250; i++ {
		info := r.a.UpdateStatus()
		for _, s := range states {
			if info.State == s {
				return info
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("state stuck at %+v", r.a.UpdateStatus())
	return UpdateInfo{}
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestUpdateFullCycleAndFailedStartRollsBack(t *testing.T) {
	r := newUpdRig(t, "3.0.0")
	info := r.a.CheckForUpdate()
	if info.State != "available" || info.Latest != "3.0.1" || !strings.HasSuffix(info.NotesURL, "/tag/v3.0.1") {
		t.Fatalf("check: %+v", info)
	}
	r.a.InstallUpdate()
	info = r.waitState(t, "ready", "error")
	if info.State != "ready" || info.Done != info.Total || read(r.target) != "Antra 3.0.1 build" || read(r.target+".old") != "Antra 3.0.0 build" {
		t.Fatalf("install: %+v target=%q", info, read(r.target))
	}
	// the relaunch target does not exist: the new copy "does not start", the old one is put back
	info = r.a.RestartToUpdate()
	if info.State != "error" || info.Problem != "start_failed" || read(r.target) != "Antra 3.0.0 build" {
		t.Fatalf("restart: %+v target=%q", info, read(r.target))
	}
}

func TestUpdateTamperedFileKeepsCurrent(t *testing.T) {
	r := newUpdRig(t, "3.0.0")
	r.served = []byte("Antra 3.0.1 EVIL!")
	r.a.CheckForUpdate()
	r.a.InstallUpdate()
	info := r.waitState(t, "ready", "error")
	if info.State != "error" || info.Problem != "untrusted" || read(r.target) != "Antra 3.0.0 build" {
		t.Fatalf("%+v target=%q", info, read(r.target))
	}
	for _, s := range []string{".part", ".old"} {
		if _, err := os.Stat(r.target + s); !os.IsNotExist(err) {
			t.Errorf("%s left behind", s)
		}
	}
	// negative control: the same rig with the real file installs ("Try again")
	r.served = []byte("Antra 3.0.1 build")
	r.a.InstallUpdate()
	if info := r.waitState(t, "ready", "error"); info.State != "ready" {
		t.Fatalf("control: %+v", info)
	}
}

func TestUpdateUpToDateAndOff(t *testing.T) {
	if info := newUpdRig(t, "3.0.1").a.CheckForUpdate(); info.State != "current" {
		t.Fatalf("same version: %+v", info)
	}
	if info := newUpdRig(t, "3.0.2").a.CheckForUpdate(); info.State != "current" {
		t.Fatalf("newer running: %+v", info)
	}
	r := newUpdRig(t, "3.0.0")
	r.a.updates().info.State = "off" // what a dev build, a build without a key, or a Flatpak gets
	if info := r.a.CheckForUpdate(); info.State != "off" || r.hits.Load() != 0 {
		t.Fatalf("off build checked: %+v hits=%d", info, r.hits.Load())
	}
}

func TestUpdateRateLimitBacksOff(t *testing.T) {
	r := newUpdRig(t, "3.0.0")
	r.status.Store(http.StatusForbidden)
	if info := r.a.CheckForUpdate(); info.Problem != "rate_limited" {
		t.Fatalf("%+v", info)
	}
	n := r.hits.Load()
	r.status.Store(0)
	if info := r.a.CheckForUpdate(); info.Problem != "rate_limited" || r.hits.Load() != n {
		t.Fatalf("checked again inside the backoff: %+v hits %d -> %d", info, n, r.hits.Load())
	}
}

func TestUpdateRestartRefusedWhileDownloading(t *testing.T) {
	r := newUpdRig(t, "3.0.0")
	r.a.CheckForUpdate()
	r.a.InstallUpdate()
	r.waitState(t, "ready")
	r.a.updates().busy = func() bool { return true }
	if info := r.a.RestartToUpdate(); info.State != "ready" || info.Problem != "busy" {
		t.Fatalf("%+v", info)
	}
}

func TestUpdateNotWritable(t *testing.T) {
	r := newUpdRig(t, "3.0.0")
	r.a.updates().target = filepath.Join(t.TempDir(), "gone", "Antra.exe")
	r.a.CheckForUpdate()
	if info := r.a.InstallUpdate(); info.State != "error" || info.Problem != "not_writable" {
		t.Fatalf("%+v", info)
	}
}

func TestUpdateManualKindOffersPage(t *testing.T) {
	r := newUpdRig(t, "3.0.0")
	r.a.updates().kind = selfupdate.KindManual
	if info := r.a.CheckForUpdate(); info.State != "available" || info.Problem != "manual" {
		t.Fatalf("%+v", info)
	}
	if info := r.a.InstallUpdate(); info.Problem != "not_writable" || read(r.target) != "Antra 3.0.0 build" {
		t.Fatalf("manual install touched the file: %+v", info)
	}
}

// The fake-server override exists only with -tags updatetest; a release build must not carry it.
func TestNoUpdateTestHookInReleaseBuild(t *testing.T) {
	if updateTestHook != nil {
		t.Fatal("updateTestHook is set in a build without the updatetest tag")
	}
}
