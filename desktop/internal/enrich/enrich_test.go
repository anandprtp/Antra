package enrich

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestMain(m *testing.M) {
	Limit, quotaWait = NewLimiter(0), 10*time.Millisecond
	secondLimit = NewLimiter(0)
	os.Exit(m.Run())
}

// fakeDeezer answers /search with hits and /track/<ref> from tracks.
type fakeDeezer struct {
	hits   string
	tracks map[string]string
	calls  atomic.Int64
}

func (f *fakeDeezer) start(t *testing.T) *meta.Deezer {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if strings.HasPrefix(r.URL.Path, "/search") {
			fmt.Fprint(w, `{"data":[`+f.hits+`]}`)
			return
		}
		if j, ok := f.tracks[strings.TrimPrefix(r.URL.Path, "/track/")]; ok {
			fmt.Fprint(w, j)
			return
		}
		fmt.Fprint(w, `{"error":{"message":"no data","code":800}}`)
	}))
	t.Cleanup(s.Close)
	return &meta.Deezer{Base: s.URL}
}

func hit(id, title, ver string, dur int) string {
	return fmt.Sprintf(`{"id":%s,"title":%q,"title_version":%q,"duration":%d,"artist":{"name":"Artist"}}`, id, title, ver, dur)
}

func full(id, title string, dur int, isrc string) string {
	return fmt.Sprintf(`{"id":%s,"title":%q,"duration":%d,"isrc":%q,"release_date":"2019-05-03","preview":"https://cdn.example/p.mp3","artist":{"name":"Artist"}}`, id, title, dur, isrc)
}

func want(title, ver string, durMs int) meta.Track {
	return meta.Track{Title: title, Version: ver, Artist: "Artist", Artists: []string{"Artist"}, DurationMs: durMs}
}

func TestGuessAccepted(t *testing.T) {
	f := &fakeDeezer{hits: hit("7", "Song", "", 200), tracks: map[string]string{"7": full("7", "Song", 200, "USABC1234567")}}
	d := f.start(t)
	r := meta.Release{Tracks: []meta.Track{want("Song", "", 201500)}}
	Enrich(context.Background(), d, &r, nil, nil)
	g := r.Tracks[0]
	if g.ISRC != "USABC1234567" || !g.ISRCGuessed {
		t.Fatalf("got %q guessed=%v", g.ISRC, g.ISRCGuessed)
	}
	if isrc, ok := GuessISRC(context.Background(), d, want("Song", "", 200000)); !ok || isrc != "USABC1234567" {
		t.Fatalf("GuessISRC = %q %v", isrc, ok)
	}
}

func TestGuessRejectsMix(t *testing.T) { // BUG-MIX-1
	f := &fakeDeezer{hits: hit("7", "My Feeling", "", 228), tracks: map[string]string{"7": full("7", "My Feeling", 228, "USABC1234567")}}
	d := f.start(t)
	if _, ok := GuessISRC(context.Background(), d, want("My Feeling (Daddy'S Prime Time Edit)", "", 228000)); ok {
		t.Fatal("plain version accepted for an edit")
	}
	f.hits = hit("7", "My Feeling", "Daddy'S Prime Time Edit", 228)
	if _, ok := GuessISRC(context.Background(), d, want("My Feeling", "", 228000)); ok {
		t.Fatal("edit accepted for the plain version")
	}
	// control: the same edit on both sides is accepted
	if _, ok := GuessISRC(context.Background(), d, want("My Feeling", "Daddy'S Prime Time Edit", 228000)); !ok {
		t.Fatal("matching edit rejected")
	}
}

func TestGuessRejectsMissingDuration(t *testing.T) {
	f := &fakeDeezer{hits: hit("7", "Song", "", 0), tracks: map[string]string{"7": full("7", "Song", 200, "USABC1234567")}}
	d := f.start(t)
	if _, ok := GuessISRC(context.Background(), d, want("Song", "", 200000)); ok {
		t.Fatal("hit without duration accepted")
	}
	f.hits = hit("7", "Song", "", 200)
	if _, ok := GuessISRC(context.Background(), d, want("Song", "", 0)); ok {
		t.Fatal("track without duration accepted")
	}
	if _, ok := GuessISRC(context.Background(), d, want("Song", "", 210000)); ok {
		t.Fatal("10 s apart accepted")
	}
}

func TestGuessRejectsLowScore(t *testing.T) {
	f := &fakeDeezer{hits: hit("7", "Totally Different", "", 200), tracks: map[string]string{"7": full("7", "Totally Different", 200, "USABC1234567")}}
	d := f.start(t)
	if _, ok := GuessISRC(context.Background(), d, want("Song", "", 200000)); ok {
		t.Fatal("unrelated title accepted")
	}
}

func TestRealISRCUntouched(t *testing.T) {
	f := &fakeDeezer{hits: hit("7", "Song", "", 200), tracks: map[string]string{"isrc:USREAL000001": full("9", "Song", 200, "USREAL000001")}}
	d := f.start(t)
	tr := want("Song", "", 200000)
	tr.ISRC, tr.PreviewURL, tr.Year = "USREAL000001", "https://x/p", 2001
	r := meta.Release{Tracks: []meta.Track{tr}}
	Enrich(context.Background(), d, &r, nil, nil)
	if f.calls.Load() != 0 || r.Tracks[0].ISRC != "USREAL000001" || r.Tracks[0].ISRCGuessed {
		t.Fatalf("calls=%d %+v", f.calls.Load(), r.Tracks[0])
	}
}

func TestYearBackfill(t *testing.T) {
	f := &fakeDeezer{tracks: map[string]string{"isrc:USREAL000001": full("9", "Song", 200, "USREAL000001")}}
	d := f.start(t)
	tr := want("Song", "", 200000)
	tr.ISRC = "USREAL000001"
	r := meta.Release{Tracks: []meta.Track{tr}}
	Enrich(context.Background(), d, &r, nil, nil)
	if g := r.Tracks[0]; g.Year != 2019 || g.ReleaseDate != "2019-05-03" || g.ISRCGuessed {
		t.Fatalf("%+v", g)
	}
}

func TestPreviewByISRC(t *testing.T) {
	f := &fakeDeezer{tracks: map[string]string{
		"isrc:USREAL000001": full("9", "Song", 200, "USREAL000001"),
		"55":                `{"id":55,"title":"Other","preview":"http://insecure/p.mp3","isrc":"USOTHER00002","artist":{"name":"A"}}`,
	}}
	d := f.start(t)
	a := want("Song", "", 200000)
	a.ISRC, a.Year = "USREAL000001", 2019
	b := want("Other", "", 0)
	b.DeezerID, b.Year = "55", 2000
	r := meta.Release{Tracks: []meta.Track{a, b}}
	Enrich(context.Background(), d, &r, nil, nil)
	if r.Tracks[0].PreviewURL != "https://cdn.example/p.mp3" {
		t.Fatalf("by ISRC: %q", r.Tracks[0].PreviewURL)
	}
	if r.Tracks[1].PreviewURL != "" || r.Tracks[1].ISRC != "USOTHER00002" || r.Tracks[1].ISRCGuessed {
		t.Fatalf("by id (http preview dropped, source ISRC kept): %+v", r.Tracks[1])
	}
}

func TestRowIDsUnique(t *testing.T) {
	f := &fakeDeezer{}
	d := f.start(t)
	r := meta.Release{}
	for i := 0; i < 2000; i++ {
		tr := want("Same", "", 0)
		tr.ISRC, tr.PreviewURL, tr.Year = "USREAL000001", "https://x/p", 2000
		r.Tracks = append(r.Tracks, tr)
	}
	Enrich(context.Background(), d, &r, nil, nil)
	ids := map[string]bool{}
	first := make([]string, len(r.Tracks))
	for i, tr := range r.Tracks {
		if tr.RowID == "" || ids[tr.RowID] {
			t.Fatalf("row %d id %q empty or repeated", i, tr.RowID)
		}
		ids[tr.RowID], first[i] = true, tr.RowID
	}
	Enrich(context.Background(), d, &r, nil, nil)
	for i, tr := range r.Tracks {
		if tr.RowID != first[i] {
			t.Fatalf("row %d id changed", i)
		}
	}
}

func TestProgress(t *testing.T) {
	f := &fakeDeezer{}
	d := f.start(t)
	tr := want("S", "", 0)
	tr.ISRC, tr.PreviewURL, tr.Year = "USREAL000001", "https://x/p", 2000
	r := meta.Release{Tracks: []meta.Track{tr, tr, tr}}
	last := 0
	Enrich(context.Background(), d, &r, nil, func(done, total int) { last = done; _ = total })
	if last != 3 {
		t.Fatalf("progress ended at %d", last)
	}
}

// anyDeezer answers every /track/<id> with a full track, after quota errors per path
// as told, and records call times and the most calls in flight at once.
type anyDeezer struct {
	mu       sync.Mutex
	quota    int // quota errors to answer per path before the real answer; -1 = always
	seen     map[string]int
	times    []time.Time
	inFlight int
	maxIn    int
	delay    time.Duration
}

func (f *anyDeezer) start(t *testing.T) *meta.Deezer {
	f.seen = map[string]int{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.times = append(f.times, time.Now())
		f.inFlight++
		if f.inFlight > f.maxIn {
			f.maxIn = f.inFlight
		}
		f.seen[r.URL.Path]++
		n := f.seen[r.URL.Path]
		f.mu.Unlock()
		defer func() { f.mu.Lock(); f.inFlight--; f.mu.Unlock() }()
		time.Sleep(f.delay)
		if f.quota < 0 || n <= f.quota {
			fmt.Fprint(w, `{"error":{"type":"Exception","message":"Quota limit exceeded","code":4}}`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/search") {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/track/")
		fmt.Fprint(w, full("1", "Song", 200, "USABC"+fmt.Sprintf("%07s", strings.TrimPrefix(id, "isrc:"))[:7]))
	}))
	t.Cleanup(s.Close)
	return &meta.Deezer{Base: s.URL}
}

func (f *anyDeezer) calls() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.times) }

// byID is n tracks known only by a Deezer id: each costs one read.
func byID(n int) meta.Release {
	r := meta.Release{}
	for i := 0; i < n; i++ {
		tr := want("Song", "", 200000)
		tr.DeezerID = fmt.Sprint(1000 + i)
		r.Tracks = append(r.Tracks, tr)
	}
	return r
}

func TestLimiterSpacing(t *testing.T) {
	old := Limit
	Limit = NewLimiter(20 * time.Millisecond)
	t.Cleanup(func() { Limit = old })
	f := &anyDeezer{}
	d := f.start(t)
	r := byID(6)
	Enrich(context.Background(), d, &r, nil, nil)
	if len(f.times) != 6 {
		t.Fatalf("calls=%d", len(f.times))
	}
	first, last := f.times[0], f.times[0]
	for _, ts := range f.times {
		if ts.Before(first) {
			first = ts
		}
		if ts.After(last) {
			last = ts
		}
	}
	if span := last.Sub(first); span < 90*time.Millisecond { // 6 calls 20 ms apart: at least 100 ms
		t.Fatalf("6 calls in %v: not spaced", span)
	}
}

func TestLimiterSharedAcrossEnrich(t *testing.T) {
	old := Limit
	Limit = NewLimiter(20 * time.Millisecond)
	t.Cleanup(func() { Limit = old })
	f := &anyDeezer{}
	d := f.start(t)
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); r := byID(4); Enrich(context.Background(), d, &r, nil, nil) }()
	}
	wg.Wait()
	if el := time.Since(start); el < 130*time.Millisecond { // 8 calls through one limiter: at least 140 ms
		t.Fatalf("8 calls from two Enrich in %v: limiter not shared", el)
	}
}

func TestBudgetSharedAcrossReleases(t *testing.T) {
	f := &anyDeezer{}
	d := f.start(t)
	b := newBudget(3)
	r1, r2 := byID(2), byID(2)
	Enrich(context.Background(), d, &r1, b, nil)
	Enrich(context.Background(), d, &r2, b, nil)
	if f.calls() != 3 {
		t.Fatalf("calls=%d, want 3", f.calls())
	}
	if r1.Note != "" || r2.Note != "1 track could not be matched" {
		t.Fatalf("notes %q / %q", r1.Note, r2.Note)
	}
}

func TestCap5000(t *testing.T) {
	f := &anyDeezer{}
	d := f.start(t)
	r := byID(5100)
	Enrich(context.Background(), d, &r, nil, nil)
	if f.calls() != 5000 {
		t.Fatalf("calls=%d, want 5000", f.calls())
	}
	if r.Note != "100 tracks could not be matched" {
		t.Fatalf("note %q", r.Note)
	}
}

func TestPoolBound(t *testing.T) {
	f := &anyDeezer{delay: 10 * time.Millisecond}
	d := f.start(t)
	r := byID(40)
	Enrich(context.Background(), d, &r, nil, nil)
	if f.maxIn > poolSize || f.maxIn < 2 {
		t.Fatalf("max in flight %d", f.maxIn)
	}
}

func TestQuotaRetriedOnce(t *testing.T) {
	f := &anyDeezer{quota: 1}
	d := f.start(t)
	r := byID(1)
	Enrich(context.Background(), d, &r, nil, nil)
	if f.calls() != 2 || r.Tracks[0].ISRC == "" || r.Note != "" {
		t.Fatalf("calls=%d %+v note=%q", f.calls(), r.Tracks[0], r.Note)
	}
}

func TestQuotaTwiceCounted(t *testing.T) {
	f := &anyDeezer{quota: -1}
	d := f.start(t)
	r := byID(1)
	r.Note = "only the first 5000 rows were used"
	Enrich(context.Background(), d, &r, nil, nil)
	// read by id: 2 tries; guess search: 2 tries
	if f.calls() != 4 || r.Tracks[0].ISRC != "" {
		t.Fatalf("calls=%d %+v", f.calls(), r.Tracks[0])
	}
	if r.Note != "only the first 5000 rows were used; 1 track could not be matched" {
		t.Fatalf("note %q", r.Note)
	}
}

// secondSource is a fake second guess source (Spotify search in the app): hits without ISRC, isrcs by title.
func secondSource(t *testing.T, hits []meta.Track, isrcs map[string]string) *atomic.Int64 {
	var n atomic.Int64
	old := SecondGuess
	SecondGuess = &Second{
		Search: func(context.Context, string) ([]meta.Track, error) { n.Add(1); return hits, nil },
		Full: func(_ context.Context, h meta.Track) (meta.Track, bool) {
			h.ISRC, h.ReleaseDate, h.Album = isrcs[h.Title], "2011-02-01", "Spotify Album"
			return h, h.ISRC != ""
		},
	}
	t.Cleanup(func() { SecondGuess = old })
	return &n
}

// Deezer's search answers [] (India): the second source finds the recording, its ISRC is read on Deezer for the
// date and album, and a mix of the same title is never taken (BUG-MIX-1 rule).
func TestSecondGuessWhenDeezerSearchEmpty(t *testing.T) {
	f := &fakeDeezer{tracks: map[string]string{"isrc:GBABC2200001": `{"id":5,"title":"Song","duration":200,"isrc":"GBABC2200001","release_date":"2009-03-01","album":{"title":"The Album"},"artist":{"name":"Artist"}}`}}
	d := f.start(t)
	secondSource(t, []meta.Track{
		{Title: "Song (Extended Mix)", Artist: "Artist", Artists: []string{"Artist"}, DurationMs: 200000},
		{Title: "Song", Artist: "Artist", Artists: []string{"Artist"}, DurationMs: 200400},
	}, map[string]string{"Song (Extended Mix)": "GBMIX0000001", "Song": "gbabc2200001"})
	r := meta.Release{Tracks: []meta.Track{want("Song", "", 201000)}}
	Enrich(context.Background(), d, &r, nil, nil)
	if g := r.Tracks[0]; g.ISRC != "GBABC2200001" || !g.ISRCGuessed || g.Year != 2009 || g.Album != "The Album" {
		t.Fatalf("%+v", g)
	}
	secondSource(t, []meta.Track{{Title: "Song (Extended Mix)", Artist: "Artist", Artists: []string{"Artist"}, DurationMs: 200000}},
		map[string]string{"Song (Extended Mix)": "GBMIX0000001"})
	r = meta.Release{Tracks: []meta.Track{want("Song", "", 201000)}}
	Enrich(context.Background(), d, &r, nil, nil)
	if g := r.Tracks[0]; g.ISRC != "" {
		t.Fatalf("a mix was taken: %+v", g)
	}
}

// An ISRC Deezer does not have: the second source's own album and date are used (year backfill).
func TestSecondGuessNotOnDeezer(t *testing.T) {
	d := (&fakeDeezer{}).start(t)
	secondSource(t, []meta.Track{{Title: "Song", Artist: "Artist", Artists: []string{"Artist"}, DurationMs: 200400}},
		map[string]string{"Song": "GBXYZ8700010"})
	r := meta.Release{Tracks: []meta.Track{want("Song", "", 201000)}}
	Enrich(context.Background(), d, &r, nil, nil)
	if g := r.Tracks[0]; g.ISRC != "GBXYZ8700010" || !g.ISRCGuessed || g.Year != 2011 || g.Album != "Spotify Album" {
		t.Fatalf("%+v", g)
	}
}

func TestSecondGuessNotAskedWhenDeezerFinds(t *testing.T) {
	f := &fakeDeezer{hits: hit("7", "Song", "", 200), tracks: map[string]string{"7": full("7", "Song", 200, "USABC1234567")}}
	d := f.start(t)
	n := secondSource(t, nil, nil)
	r := meta.Release{Tracks: []meta.Track{want("Song", "", 201500)}}
	Enrich(context.Background(), d, &r, nil, nil)
	if r.Tracks[0].ISRC != "USABC1234567" || n.Load() != 0 {
		t.Fatalf("%+v second calls=%d", r.Tracks[0], n.Load())
	}
}
