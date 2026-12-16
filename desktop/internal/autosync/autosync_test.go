package autosync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

// Expected strings come from the Python _track_id of antra/json_cli.py (_run_auto_sync):
//
//	isrc if set, else f"{', '.join(artists)}:{title}".lower()
//
// computed with: python -c "...def tid(t): return t.isrc or f'{\", \".join(t.artists)}:{t.title}'.lower()..."
func TestIdentityMatchesPython(t *testing.T) {
	tr := func(isrc string, guessed bool, title string, artists ...string) meta.Track {
		return meta.Track{ISRC: isrc, ISRCGuessed: guessed, Title: title, Artists: artists, Artist: artists[0]}
	}
	for _, c := range []struct {
		t    meta.Track
		want string
	}{
		{tr("USUM71703861", false, "Starboy", "The Weeknd"), "USUM71703861"},
		{tr("", false, "Get Lucky", "Daft Punk", "Pharrell Williams"), "daft punk, pharrell williams:get lucky"},
		{tr("", false, "T.N.T.", "AC/DC"), "ac/dc:t.n.t."},
		{tr("", false, "Halo (Live)", "BEYONC\u00c9"), "beyonc\u00e9:halo (live)"},
		{tr("", false, "Hoppipolla", "Sigur R\u00f3s"), "sigur r\u00f3s:hoppipolla"},
		// a guessed ISRC never existed for the Python fetch, so it must not change the identity
		{tr("GBXXX0000001", true, "Get Lucky", "Daft Punk", "Pharrell Williams"), "daft punk, pharrell williams:get lucky"},
	} {
		if got := Identity(c.t); got != c.want {
			t.Errorf("Identity(%q) = %q, want %q", c.t.Title, got, c.want)
		}
	}
	if got := Identity(meta.Track{Title: "X", Artist: "A B"}); got != "a b:x" { // no Artists slice: the joined Artist
		t.Errorf("fallback %q", got)
	}
}

type env struct {
	st    *Store
	rel   map[string]meta.Release
	loadE map[string]error
	jobs  []queue.NewJob
	enqE  error
	in    bool
}

func newEnv(t *testing.T) *env {
	return &env{st: OpenStore(filepath.Join(t.TempDir(), "tracked.json")), rel: map[string]meta.Release{}, loadE: map[string]error{}, in: true}
}

func (e *env) deps() Deps {
	return Deps{
		Store: e.st, Now: func() time.Time { return time.Unix(1000, 0) },
		Load: func(_ context.Context, u string) (meta.Release, error) { return e.rel[u], e.loadE[u] },
		Enqueue: func(j queue.NewJob) (string, error) {
			if e.enqE != nil {
				return "", e.enqE
			}
			e.jobs = append(e.jobs, j)
			return "job", nil
		},
		SignedIn: func() bool { return e.in },
	}
}

func rel(isrcs ...string) meta.Release {
	r := meta.Release{Title: "Mix", ArtURL: "https://x/a.jpg"}
	for _, i := range isrcs {
		r.Tracks = append(r.Tracks, meta.Track{ISRC: i, Title: i, Artists: []string{"A"}})
	}
	return r
}

func ids(t *testing.T, e *env, u string) []string {
	for _, p := range e.st.List() {
		if p.URL == u {
			return p.LastTrackIDs
		}
	}
	t.Fatal("not tracked")
	return nil
}

func TestNewTracksEnqueuedOnce(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", Name: "Mix", LastTrackIDs: []string{"A", "B"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = rel("A", "B", "C", "D")
	res := Run(context.Background(), e.deps())
	if len(e.jobs) != 1 {
		t.Fatalf("jobs %d", len(e.jobs))
	}
	j := e.jobs[0]
	if j.Origin != "autosync" || j.Complete || j.Link != "u" || len(j.Tracks) != 2 || j.Tracks[0].ISRC != "C" {
		t.Fatalf("job %+v", j)
	}
	if !reflect.DeepEqual(ids(t, e, "u"), []string{"A", "B", "C", "D"}) || res.Playlists[0].New != 2 {
		t.Fatalf("ids %v res %+v", ids(t, e, "u"), res)
	}
	Run(context.Background(), e.deps()) // nothing new: no second job
	if len(e.jobs) != 1 {
		t.Fatal("enqueued twice")
	}
}

func TestFailedLoadKeepsIDs(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A"}, LastSyncTS: 5, SyncEnabled: true})
	e.loadE["u"] = errors.New("boom")
	res := Run(context.Background(), e.deps())
	if len(e.jobs) != 0 || !reflect.DeepEqual(ids(t, e, "u"), []string{"A"}) || res.Playlists[0].Err == "" {
		t.Fatalf("%v %+v", e.jobs, res)
	}
}

func TestEmptyLoadEnqueuesNothing(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A", "B"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = meta.Release{} // a load that came back with no tracks
	res := Run(context.Background(), e.deps())
	if len(e.jobs) != 0 || len(ids(t, e, "u")) != 2 || res.Playlists[0].Err == "" {
		t.Fatalf("%v %+v", e.jobs, res)
	}
}

func TestEnqueueFailureKeepsIDs(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = rel("A", "B")
	e.enqE = errors.New("queue full")
	Run(context.Background(), e.deps())
	if !reflect.DeepEqual(ids(t, e, "u"), []string{"A"}) {
		t.Fatalf("ids advanced: %v", ids(t, e, "u"))
	}
}

func TestFirstSyncIsBaseline(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", SyncEnabled: true}) // never synced, no ids
	e.rel["u"] = rel("A", "B", "C")
	Run(context.Background(), e.deps())
	if len(e.jobs) != 0 || len(ids(t, e, "u")) != 3 {
		t.Fatalf("whole playlist enqueued: %v", e.jobs)
	}
}

func TestDisabledAndSignedOut(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "off", LastTrackIDs: []string{"A"}, LastSyncTS: 5, SyncEnabled: false})
	e.rel["off"] = rel("A", "B")
	Run(context.Background(), e.deps())
	if len(e.jobs) != 0 {
		t.Fatal("disabled playlist synced")
	}
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = rel("A", "B")
	e.in = false
	res := Run(context.Background(), e.deps())
	if res.Skipped != "sign_in" || len(e.jobs) != 0 || len(ids(t, e, "u")) != 1 {
		t.Fatalf("%+v %v", res, e.jobs)
	}
}

func TestFiresOncePerMinute(t *testing.T) {
	loc := time.UTC
	st := Schedule{Enabled: true, Hour: 3, Minute: 0, Days: 127}
	at := func(d, h, m, s int) time.Time { return time.Date(2026, 12, d, h, m, s, 0, loc) } // 2026-12-14 is a Monday
	var last time.Time
	fire := func(now time.Time) bool {
		if Due(now, st, last) {
			last = now
			return true
		}
		return false
	}
	if !fire(at(14, 3, 0, 5)) || fire(at(14, 3, 0, 40)) {
		t.Fatal("two ticks in the minute should fire once")
	}
	if fire(at(14, 2, 0, 0)) || fire(at(14, 3, 1, 0)) {
		t.Fatal("fired outside the minute")
	}
	// clock moved back an hour, then forward again into the same minute and date
	if fire(at(14, 3, 0, 50)) {
		t.Fatal("double fire after the clock went back and forward")
	}
	if !fire(at(15, 3, 0, 5)) { // next day is fine
		t.Fatal("next day did not fire")
	}
	if Due(at(14, 3, 0, 0), Schedule{Enabled: false, Hour: 3, Days: 127}, time.Time{}) {
		t.Fatal("disabled schedule fired")
	}
}

func TestDayBitmask(t *testing.T) {
	for i := 0; i < 7; i++ { // 2026-12-14 Monday = bit 0
		now := time.Date(2026, 12, 14+i, 3, 0, 0, 0, time.UTC)
		for bit := 0; bit < 7; bit++ {
			if got := Due(now, Schedule{Enabled: true, Hour: 3, Days: 1 << bit}, time.Time{}); got != (bit == i) {
				t.Errorf("weekday %s bit %d: %v", now.Weekday(), bit, got)
			}
		}
	}
}

func TestStoreRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tracked.json")
	s := OpenStore(p)
	s.Upsert(Tracked{URL: "u", Name: "n", SyncEnabled: true})
	if !s.SetEnabled("u", false) || s.SetEnabled("zzz", true) {
		t.Fatal("SetEnabled")
	}
	if l := OpenStore(p).List(); len(l) != 1 || l[0].SyncEnabled || l[0].Name != "n" {
		t.Fatalf("%+v", l)
	}
	s.Remove("u")
	if len(OpenStore(p).List()) != 0 {
		t.Fatal("remove")
	}
}

func TestUntrackDuringRunNotResurrected(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = rel("A", "B")
	d := e.deps()
	d.Load = func(_ context.Context, u string) (meta.Release, error) { e.st.Remove(u); return e.rel[u], nil }
	Run(context.Background(), d)
	if len(e.st.List()) != 0 || len(e.jobs) != 0 {
		t.Fatalf("resurrected or enqueued: %+v %v", e.st.List(), e.jobs)
	}
}

func TestToggleDuringRunWins(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = rel("A", "B")
	d := e.deps()
	d.Load = func(_ context.Context, u string) (meta.Release, error) {
		e.st.SetEnabled(u, false)
		return e.rel[u], nil
	}
	Run(context.Background(), d)
	if l := e.st.List(); len(l) != 1 || l[0].SyncEnabled || len(e.jobs) != 0 {
		t.Fatalf("%+v %v", l, e.jobs)
	}
}

func TestPartialLoadNeverShrinksIDs(t *testing.T) {
	e := newEnv(t)
	e.st.Upsert(Tracked{URL: "u", LastTrackIDs: []string{"A", "B", "C"}, LastSyncTS: 5, SyncEnabled: true})
	e.rel["u"] = rel("A", "D") // partial page: B and C missing, D new
	Run(context.Background(), e.deps())
	if !reflect.DeepEqual(ids(t, e, "u"), []string{"A", "B", "C", "D"}) {
		t.Fatalf("%v", ids(t, e, "u"))
	}
	e.rel["u"] = rel("A", "B", "C", "D")
	Run(context.Background(), e.deps())
	if len(e.jobs) != 1 {
		t.Fatalf("full load re-queued old tracks: %d jobs", len(e.jobs))
	}
}

func TestReadErrorNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tracked.json")
	os.WriteFile(p, []byte(`[{"url":"u","name":"n","last_track_ids":["A"],"last_sync_ts":1,"sync_enabled":true}]`), 0o600)
	orig := readFile
	readFile = func(string) ([]byte, error) { return nil, errors.New("sharing violation") }
	s := OpenStore(p)
	if err := s.Upsert(Tracked{URL: "x"}); err == nil {
		t.Fatal("Upsert accepted while the file is unreadable")
	}
	readFile = orig
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), `"u"`) {
		t.Fatalf("file replaced: %s", b)
	}
	if err := s.Upsert(Tracked{URL: "x"}); err != nil || len(s.List()) != 2 { // read works again: loads, then adds
		t.Fatalf("no recovery: %v %v", err, s.List())
	}
}
