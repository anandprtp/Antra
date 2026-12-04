package main

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

type ev struct {
	name string
	data any
}

type rig struct {
	a  *App
	fk *freelanetest.Server
	mu sync.Mutex
	ev []ev
}

func (r *rig) wait(t *testing.T, name string) any {
	t.Helper()
	for i := 0; i < 300; i++ {
		r.mu.Lock()
		for _, e := range r.ev {
			if e.name == name {
				r.mu.Unlock()
				return e.data
			}
		}
		r.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s event; got %v", name, r.ev)
	return nil
}

func flacBody() []byte {
	b, err := os.ReadFile("internal/library/testdata/tiny.flac")
	if err != nil {
		panic(err)
	}
	return b
}

func newRig(t *testing.T) *rig {
	t.Helper()
	fk := freelanetest.New(t)
	dir := t.TempDir()
	st, err := newAccountState(fk.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.lane.Activate(context.Background(), freelanetest.GoodAT, "pc"); err != nil {
		t.Fatal(err)
	}
	r := &rig{fk: fk}
	r.a = &App{acc: st}
	r.a.emit = func(n string, d any) { r.mu.Lock(); r.ev = append(r.ev, ev{n, d}); r.mu.Unlock() }
	r.a.fetchTrack = func(context.Context, string) (meta.Track, error) {
		return meta.Track{Title: "T", Artist: "A", Album: "Al", AlbumArtist: "A", TrackNumber: 1, DiscNumber: 1, DeezerID: "111", ISRC: "USUM72401994"}, nil
	}
	fk.Stream("deezer", "111", flacBody(), "audio/flac")
	return r
}

func (r *rig) setLib(t *testing.T) string {
	lib := t.TempDir()
	if err := r.a.SetLibrary(lib); err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestDownloadGoodLink(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	if r.a.Library() != lib {
		t.Fatal("library not stored")
	}
	if err := r.a.DownloadLink("https://www.deezer.com/track/111"); err != nil {
		t.Fatal(err)
	}
	d := r.wait(t, "download:done").(map[string]any)
	if p, _ := d["path"].(string); !strings.HasPrefix(p, lib) || d["source"] != "deezer" {
		t.Fatalf("%v", d)
	}
	if _, err := os.Stat(d["path"].(string)); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadBadLinkNoGatewayCall(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	before := len(r.fk.Hits)
	r.a.DownloadLink("https://example.com/track/111")
	if d := r.wait(t, "download:error").(map[string]string); d["kind"] != "link" {
		t.Fatal(d)
	}
	if len(r.fk.Hits) != before {
		t.Fatal("gateway was called")
	}
}

func TestDownloadNoLibrary(t *testing.T) {
	r := newRig(t)
	r.a.DownloadLink("https://www.deezer.com/track/111")
	if d := r.wait(t, "download:error").(map[string]string); d["kind"] != "library" {
		t.Fatal(d)
	}
}

func TestDownloadDailyLimit(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	r.fk.PerDay, r.fk.TracksToday = 1, 1
	r.a.DownloadLink("https://www.deezer.com/track/111")
	d := r.wait(t, "download:error").(map[string]string)
	if d["kind"] != "daily_limit" || !strings.Contains(d["message"], "resets at") {
		t.Fatal(d)
	}
}

func TestSecondDownloadRefusedAndCancel(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	started := make(chan struct{})
	r.a.fetchTrack = func(ctx context.Context, _ string) (meta.Track, error) {
		close(started)
		<-ctx.Done()
		return meta.Track{}, ctx.Err()
	}
	if err := r.a.DownloadLink("https://www.deezer.com/track/111"); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := r.a.DownloadLink("https://www.deezer.com/track/111"); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("got %v", err)
	}
	r.a.CancelDownload()
	r.wait(t, "download:error")
	for i := 0; i < 100 && func() bool { r.a.dlMu.Lock(); defer r.a.dlMu.Unlock(); return r.a.dlCancel != nil }(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	var files []string
	filepathWalk(lib, &files)
	if len(files) != 0 {
		t.Fatal(files)
	}
	if err := r.a.DownloadLink("not a link"); err != nil { // slot free again
		t.Fatal(err)
	}
}

func filepathWalk(dir string, out *[]string) {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.IsDir() {
			filepathWalk(dir+string(os.PathSeparator)+e.Name(), out)
		} else {
			*out = append(*out, e.Name())
		}
	}
}

func TestSetLibraryRules(t *testing.T) {
	r := newRig(t)
	f := t.TempDir() + "/file"
	os.WriteFile(f, []byte("x"), 0o644)
	for _, p := range []string{"rel/dir", t.TempDir() + "/missing", f} {
		if err := r.a.SetLibrary(p); err == nil {
			t.Fatalf("accepted %q", p)
		}
	}
	if _, err := os.Stat(t.TempDir() + "/missing"); err == nil {
		t.Fatal("created")
	}
}

func TestLibraryDeletedAfterSet(t *testing.T) {
	r := newRig(t)
	os.RemoveAll(r.setLib(t))
	r.a.DownloadLink("https://www.deezer.com/track/111")
	if d := r.wait(t, "download:error").(map[string]string); d["kind"] != "library" {
		t.Fatal(d)
	}
}

func TestDownloadSignedOutAndNoSource(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	r.fk.NotFound = map[string]bool{"deezer": true, "tidal": true}
	r.a.DownloadLink("https://www.deezer.com/track/111")
	if d := r.wait(t, "download:error").(map[string]string); d["kind"] != "no_source" {
		t.Fatal(d)
	}
	r2 := newRig(t)
	r2.setLib(t)
	r2.fk.RevokeAll()
	r2.a.DownloadLink("https://www.deezer.com/track/111")
	if d := r2.wait(t, "download:error").(map[string]string); d["kind"] != "signed_out" {
		t.Fatal(d)
	}
}

func TestMidStreamCancel(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	big := append(flacBody(), make([]byte, 3<<20)...)
	r.fk.Stream("deezer", "111", big, "audio/flac")
	var once sync.Once
	inner := r.a.emit
	r.a.emit = func(n string, d any) {
		inner(n, d)
		if n == "download:progress" {
			once.Do(r.a.CancelDownload)
		}
	}
	r.a.DownloadLink("https://www.deezer.com/track/111")
	if d := r.wait(t, "download:error").(map[string]string); d["message"] != "Download cancelled." {
		t.Fatal(d)
	}
	var files []string
	filepathWalk(lib, &files)
	for _, f := range files {
		if strings.HasSuffix(f, ".flac") {
			t.Fatal(files)
		}
	}
}

func TestSlotFreeBeforeFinalEvent(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	free := make(chan bool, 1)
	inner := r.a.emit
	r.a.emit = func(n string, d any) {
		if n == "download:done" || n == "download:error" {
			r.a.dlMu.Lock()
			free <- r.a.dlCancel == nil
			r.a.dlMu.Unlock()
		}
		inner(n, d)
	}
	r.a.DownloadLink("https://www.deezer.com/track/111")
	r.wait(t, "download:done")
	if !<-free {
		t.Fatal("slot still held when the final event was sent")
	}
}
