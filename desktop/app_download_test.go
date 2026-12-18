package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

type ev struct {
	name string
	data any
}

type rig struct {
	a      *App
	fk     *freelanetest.Server
	mu     sync.Mutex
	ev     []ev
	direct []*fakeDirect
}

func (r *rig) directCalls() (n int64) {
	for _, f := range r.direct {
		n += f.searches.Load()
	}
	return n
}

// fakeDirect stands in for YouTube/JioSaavn/NetEase so no test reaches the internet.
type fakeDirect struct {
	name     string
	searches atomic.Int64
}

func (f *fakeDirect) Name() string { return f.name }
func (f *fakeDirect) Search(context.Context, meta.Track, format.Format) ([]direct.Result, error) {
	f.searches.Add(1)
	return nil, nil
}
func (f *fakeDirect) Open(context.Context, direct.Result, int64) (*freelane.Stream, error) {
	return nil, errors.New("fake")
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

// newRig has fake loaders (a Deezer album of 3 tracks, a Spotify album, a failing Qobuz) and an
// enrich Deezer that answers 404, so nothing touches the network.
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
	dz := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(dz.Close)
	r.a.dz = &meta.Deezer{HTTP: dz.Client(), Base: dz.URL}
	r.a.lyr = &lyrics.Fetcher{HTTP: dz.Client(), LRCLIB: dz.URL, LRCRed: dz.URL, Boidu: dz.URL, LyricsPlus: []string{dz.URL}}
	r.a.directSrc = map[string]direct.Source{}
	for _, n := range []string{"youtube", "jiosaavn", "netease"} {
		f := &fakeDirect{name: n}
		r.direct = append(r.direct, f)
		r.a.directSrc[n] = f
	}
	r.a.loaders = map[links.Service]meta.Loader{
		links.Deezer: fakeLoader(func(l links.Link) (meta.Release, error) {
			return meta.Release{Service: links.Deezer, Kind: l.Kind, Title: "Album " + l.ID, Artist: "A",
				Tracks: []meta.Track{tr("One", "111"), tr("Two", "112"), tr("Three", "113")}}, nil
		}),
		links.Spotify: fakeLoader(func(l links.Link) (meta.Release, error) {
			return meta.Release{Service: links.Spotify, Kind: l.Kind, Title: "Sp " + l.ID, Tracks: []meta.Track{tr("S", "111")}}, nil
		}),
		links.Qobuz: fakeLoader(func(links.Link) (meta.Release, error) { return meta.Release{}, errors.New("qobuz: down") }),
		links.Tidal: meta.TidalLane{Fetch: r.a.tidalMeta}, // the real loader, against the fake gateway
	}
	for _, id := range []string{"111", "112", "113"} {
		fk.Stream("deezer", id, flacBody(), "audio/flac")
	}
	return r
}

// run previews the fake album and downloads the given track indexes.
func (r *rig) run(t *testing.T, idx ...int) ReleaseView {
	t.Helper()
	rv := firstRelease(t, r)
	var ids []string
	for _, i := range idx {
		ids = append(ids, rv.Tracks[i].RowID)
	}
	if err := r.a.DownloadSelection(rv.ID, ids); err != nil {
		t.Fatal(err)
	}
	return rv
}

// final is the last row event for id.
func (r *rig) final(id string) job.RowEvent {
	var last job.RowEvent
	for _, e := range r.rows() {
		if e.RowID == id {
			last = e
		}
	}
	return last
}

func (r *rig) summary(t *testing.T) job.Summary { return r.wait(t, "download:summary").(job.Summary) }

// drain stops the rig's queue and waits for its goroutine, then forgets it.
func (r *rig) drain() {
	queuesMu.Lock()
	q := queues[r.a]
	delete(queues, r.a)
	queuesMu.Unlock()
	if q != nil {
		q.CancelAll()
		q.Wait()
		q.Close()
	}
}

func (r *rig) slotFree() bool { r.a.dlMu.Lock(); defer r.a.dlMu.Unlock(); return r.a.dlCancel == nil }

func (r *rig) setLib(t *testing.T) string {
	lib := t.TempDir()
	t.Cleanup(r.drain) // runs before the temp dirs are removed: the queue must stop writing first
	if err := r.a.SetLibrary(lib); err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestDownloadGoodLink(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	rv := r.run(t, 0)
	if s := r.summary(t); s.Done != 1 || s.DailyLimit != 0 || s.Reset != nil {
		t.Fatalf("%+v", s)
	}
	e := r.final(rv.Tracks[0].RowID)
	if e.State != "done" || e.Result == nil || !strings.HasPrefix(e.Result.Path, lib) || e.Result.Source != "deezer" {
		t.Fatalf("%+v", e)
	}
	if _, err := os.Stat(e.Result.Path); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadBadLinkNoGatewayCall(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	before := len(r.fk.Hits)
	res, _ := r.a.PreviewLinks("https://example.com/track/111")
	if len(res.Releases) != 0 || len(res.Junk) != 1 {
		t.Fatalf("%+v", res)
	}
	if len(r.fk.Hits) != before {
		t.Fatal("gateway was called")
	}
}

func TestDownloadNoLibrary(t *testing.T) {
	r := newRig(t)
	rv := firstRelease(t, r)
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[0].RowID}); err == nil || err.Error() != ErrNoLibrary {
		t.Fatal(err)
	}
}

func TestDownloadDailyLimit(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	r.fk.PerDay, r.fk.TracksToday = 1, 1
	rv := r.run(t, 0)
	s := r.summary(t)
	if s.Reset == nil || s.DailyLimit != 1 || s.Failed != 1 {
		t.Fatalf("%+v", s)
	}
	if e := r.final(rv.Tracks[0].RowID); e.Kind != "daily_limit" || !strings.Contains(e.Err, "daily limit") {
		t.Fatalf("%+v", e)
	}
}

// TestOneJobAtATime: a running DownloadSelection holds the slot; a second is queued behind it, not
// started; cancel stops both and frees the slot.
func TestOneJobAtATime(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	started, unblock := make(chan struct{}), make(chan struct{})
	var once sync.Once
	inner := r.a.emit
	r.a.emit = func(n string, d any) {
		inner(n, d)
		if e, ok := d.(job.RowEvent); ok && e.State == "downloading" {
			once.Do(func() { close(started); <-unblock })
		}
	}
	rv := r.run(t, 0)
	<-started
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[1].RowID}); err != nil {
		t.Fatalf("got %v", err)
	}
	if sn := r.a.DownloadStatus(); len(sn.Jobs) != 2 || sn.Jobs[1].State != "queued" {
		t.Fatalf("%+v", sn)
	}
	r.a.CancelDownload()
	close(unblock)
	if s := r.summary(t); !s.Cancelled {
		t.Fatalf("%+v", s)
	}
	for i := 0; i < 100 && !r.slotFree(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	var files []string
	filepathWalk(lib, &files)
	if len(files) != 0 {
		t.Fatal(files)
	}
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[1].RowID}); err != nil { // slot free again
		t.Fatal(err)
	}
	r.wait(t, "download:summary")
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
	rv := firstRelease(t, r)
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[0].RowID}); err == nil || err.Error() != ErrNoLibrary {
		t.Fatal(err)
	}
}

func TestDownloadSignedOutAndNoSource(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	r.fk.NotFound = map[string]bool{"deezer": true, "tidal": true}
	rv := r.run(t, 0)
	r.summary(t)
	if e := r.final(rv.Tracks[0].RowID); e.Kind != "no_source" {
		t.Fatalf("%+v", e)
	}
	if r.directCalls() == 0 { // the job fell through to the direct sources: the fakes, not the real ones
		t.Fatal("fake direct sources not used")
	}
	if cfg, _ := r.a.jobConfig(); cfg.Direct["youtube"] != r.direct[0] {
		t.Fatal("jobConfig ignores the direct-source seam")
	}
	r2 := newRig(t)
	r2.setLib(t)
	r2.fk.RevokeAll()
	rv = r2.run(t, 0, 1)
	if s := r2.summary(t); !s.SignedOut || s.Failed != 2 {
		t.Fatalf("%+v", s)
	}
	if e := r2.final(rv.Tracks[1].RowID); e.Kind != "signed_out" {
		t.Fatalf("%+v", e)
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
		if e, ok := d.(job.RowEvent); ok && e.Total > 0 {
			once.Do(r.a.CancelDownload)
		}
	}
	rv := r.run(t, 0)
	if s := r.summary(t); !s.Cancelled {
		t.Fatalf("%+v", s)
	}
	if e := r.final(rv.Tracks[0].RowID); e.Kind != "cancelled" {
		t.Fatalf("%+v", e)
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
		if n == "download:summary" {
			free <- r.slotFree()
		}
		inner(n, d)
	}
	r.run(t, 0)
	r.wait(t, "download:summary")
	if !<-free {
		t.Fatal("slot still held when the final event was sent")
	}
}

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t) // SetLibrary on a fresh account keeps the defaults
	s := r.a.Settings()
	if s.Library != lib || s.Format != "flac" || !s.PreferExplicit || s.StrictMatching || !s.Allow16 {
		t.Fatalf("%+v", s)
	}
	if err := r.a.SetSettings(Settings{Library: lib, Format: "bogus", StrictMatching: true}); err != nil {
		t.Fatal(err)
	}
	s = r.a.Settings()
	if s.Format != "flac" || !s.StrictMatching || s.PreferExplicit || s.Allow16 {
		t.Fatalf("%+v", s)
	}
	r.a.SetSettings(Settings{Library: lib, Format: "mp3"})
	if r.a.Settings().Format != "mp3" {
		t.Fatal("mp3 not kept")
	}
	if err := r.a.SetSettings(Settings{Library: "rel/dir"}); err == nil {
		t.Fatal("relative library accepted")
	}
}

func TestOldSettingsFileGetsDefaults(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	p, _ := r.a.settingsPath()
	os.WriteFile(p, []byte(`{"library":`+strconvQuote(lib)+`}`), 0o644)
	if s := r.a.Settings(); s.Library != lib || !s.PreferExplicit || !s.Allow16 || s.Format != "flac" {
		t.Fatalf("%+v", s)
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestMP3JobEndToEnd(t *testing.T) {
	ff, err := ffmpeg.Find()
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	r := newRig(t)
	lib := r.setLib(t)
	r.a.SetSettings(Settings{Library: lib, Format: "mp3", PreferExplicit: true, Allow16: true})
	out := filepath.Join(t.TempDir(), "m.mp3")
	if b, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=d=1", "-c:a", "libmp3lame", "-b:a", "320k", out).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	body, _ := os.ReadFile(out)
	r.fk.Stream("deezer", "111", body, "audio/mpeg")
	rv := r.run(t, 0)
	r.summary(t)
	if e := r.final(rv.Tracks[0].RowID); e.Result == nil || !strings.HasSuffix(e.Result.Path, ".mp3") || !strings.HasPrefix(e.Result.Format, "MP3") {
		t.Fatalf("%+v", e)
	}
}

func TestNoFFmpegKind(t *testing.T) {
	t.Setenv("ANTRA_FFMPEG", "")
	t.Setenv("PATH", "")
	r := newRig(t)
	r.setLib(t)
	mp4 := append([]byte{0, 0, 0, 0x18}, []byte("ftypisom\x00\x00\x02\x00isomiso2")...)
	r.fk.Stream("deezer", "111", append(mp4, make([]byte, 4096)...), "audio/mp4")
	rv := r.run(t, 0)
	r.summary(t)
	if e := r.final(rv.Tracks[0].RowID); e.Kind != "no_ffmpeg" || !strings.Contains(e.Err, "needs FFmpeg") {
		t.Fatalf("%+v", e)
	}
}

func TestSetSettingsEmptyLibraryKeepsFolder(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	s := r.a.Settings()
	s.Library = ""
	s.Format = "mp3"
	if err := r.a.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	got := r.a.Settings()
	if got.Library != lib || got.Format != "mp3" {
		t.Fatalf("got %+v, want library %q format mp3", got, lib)
	}
}

func TestJobConfigUsesSharedClient(t *testing.T) {
	// verify and the cover fetch need the C4 client with its timeouts, not http.DefaultClient
	cfg, _ := (&App{}).jobConfigFor(Settings{})
	if cfg.HTTP != meta.Client() {
		t.Fatalf("cfg.HTTP = %v, want meta.Client()", cfg.HTTP)
	}
}
