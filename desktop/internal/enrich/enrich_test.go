package enrich

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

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
		fmt.Fprint(w, `{"error":{"message":"no data"}}`)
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
	Enrich(context.Background(), d, &r, nil)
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
	Enrich(context.Background(), d, &r, nil)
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
	Enrich(context.Background(), d, &r, nil)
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
	Enrich(context.Background(), d, &r, nil)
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
	Enrich(context.Background(), d, &r, nil)
	ids := map[string]bool{}
	first := make([]string, len(r.Tracks))
	for i, tr := range r.Tracks {
		if tr.RowID == "" || ids[tr.RowID] {
			t.Fatalf("row %d id %q empty or repeated", i, tr.RowID)
		}
		ids[tr.RowID], first[i] = true, tr.RowID
	}
	Enrich(context.Background(), d, &r, nil)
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
	Enrich(context.Background(), d, &r, func(done, total int) { last = done; _ = total })
	if last != 3 {
		t.Fatalf("progress ended at %d", last)
	}
}
