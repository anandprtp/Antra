package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

func jsonMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func tidalFixture(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile("testdata/tidal/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return jsonMap(t, b)
}

func tidalItem(t *testing.T, n int) map[string]any {
	m := tidalFixture(t, "track_item.json")
	m["id"] = 86697482 + n
	m["title"] = fmt.Sprintf("Song %d", n)
	m["isrc"] = fmt.Sprintf("usabc19%05d", n)
	m["trackNumber"] = n
	return m
}

// tidalServer answers like TIDAL's v1 API and records every request.
type tidalServer struct {
	mu          sync.Mutex
	reqs        []*http.Request
	perPage     int
	n           int
	ignoreOff   bool
	status      int
	playlistRaw []any
}

func (s *tidalServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r)
		s.mu.Unlock()
		if s.status != 0 {
			w.WriteHeader(s.status)
			return
		}
		p := r.URL.Path
		switch {
		case p == "/v1/albums/86697482":
			writeJSON(w, tidalFixture(t, "album.json"))
		case p == "/v1/albums/86697482/tracks":
			off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			if s.ignoreOff {
				off = 0
			}
			var items []any
			for i := off; i < s.n && len(items) < s.perPage; i++ {
				items = append(items, tidalItem(t, i+1))
			}
			writeJSON(w, map[string]any{"items": items, "totalNumberOfItems": s.n})
		case p == "/v1/playlists/36ea71a8-445e-41a4-82ab-6628c581535d":
			writeJSON(w, tidalFixture(t, "playlist.json"))
		case p == "/v1/playlists/36ea71a8-445e-41a4-82ab-6628c581535d/items":
			writeJSON(w, map[string]any{"items": s.playlistRaw, "totalNumberOfItems": len(s.playlistRaw)})
		case p == "/v1/tracks/86697483":
			m := tidalItem(t, 1)
			writeJSON(w, m)
		default:
			w.WriteHeader(404)
		}
	}
}

func (s *tidalServer) loader(t *testing.T) Tidal {
	srv := httptest.NewServer(s.handler(t))
	t.Cleanup(srv.Close)
	return Tidal{Base: srv.URL, Token: "test-token"}
}

func TestTidalAlbumPaged(t *testing.T) {
	s := &tidalServer{perPage: 2, n: 5} // the server answers 2 per page whatever limit asks
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Album, ID: "86697482"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 5 || r.Truncated {
		t.Fatalf("tracks=%d truncated=%v note=%q", len(r.Tracks), r.Truncated, r.Note)
	}
	if r.Title != "Example Album" || r.Artist != "Example Artist" || r.Date != "2019-04-12" {
		t.Fatalf("head %+v", r)
	}
	seen := map[string]bool{}
	for i, tr := range r.Tracks {
		if seen[tr.Title] || tr.Title != fmt.Sprintf("Song %d", i+1) {
			t.Fatalf("order/dup at %d: %q", i, tr.Title)
		}
		seen[tr.Title] = true
	}
	tr := r.Tracks[0]
	if tr.ISRC != "USABC1900001" || tr.Explicit == nil || !*tr.Explicit || tr.Version != "Live" || tr.Title != "Song 1" ||
		!tidalTrackID.MatchString(tr.TidalID) {
		t.Fatalf("track %+v", tr)
	}
	if tr.Album != "Example Album" || tr.AlbumArtist != "Example Artist" || tr.ReleaseDate != "2019-04-12" || tr.Year != 2019 ||
		tr.DurationMs != 201000 || tr.TrackNumber != 1 || tr.DiscNumber != 1 || tr.Source != "tidal" {
		t.Fatalf("track %+v", tr)
	}
	if len(tr.Artists) != 2 || tr.Artists[1] != "Guest Person" || tr.Artist != "Example Artist" {
		t.Fatalf("artists %+v", tr)
	}
	if tr.ArtURL != "https://resources.tidal.com/images/0e3d9e2a/7f2c/4b3a/9f6e/1a2b3c4d5e6f/1280x1280.jpg" {
		t.Fatalf("art %q", tr.ArtURL)
	}
	var offs []string
	for _, rq := range s.reqs {
		if rq.Header.Get("X-Tidal-Token") != "test-token" {
			t.Fatalf("no token on %s", rq.URL)
		}
		if rq.URL.Query().Get("countryCode") != "US" {
			t.Fatalf("no country on %s", rq.URL)
		}
		if strings.HasSuffix(rq.URL.Path, "/tracks") {
			offs = append(offs, rq.URL.Query().Get("offset"))
		}
	}
	if strings.Join(offs, ",") != "0,2,4" {
		t.Fatalf("offsets %v", offs)
	}
}

func TestTidalOffsetIgnoredEndsWalk(t *testing.T) {
	s := &tidalServer{perPage: 2, n: 5, ignoreOff: true}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Album, ID: "86697482"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 2 || !r.Truncated || r.Note == "" {
		t.Fatalf("tracks=%d truncated=%v note=%q", len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestTidalPlaylistUUID(t *testing.T) {
	s := &tidalServer{playlistRaw: []any{
		map[string]any{"type": "track", "item": tidalItem(t, 1)},
		map[string]any{"type": "video", "item": map[string]any{"id": 5, "title": "A video"}},
		map[string]any{"type": "track", "item": tidalItem(t, 2)},
	}}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Playlist, ID: "36ea71a8-445e-41a4-82ab-6628c581535d"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Example Playlist" || r.Artist != "TIDAL" || len(r.Tracks) != 2 || r.Truncated {
		t.Fatalf("%+v", r)
	}
	if r.Tracks[1].Title != "Song 2" || r.Tracks[1].Album != "Example Album" || r.Tracks[1].ISRC != "USABC1900002" {
		t.Fatalf("%+v", r.Tracks[1])
	}
	if r.ArtURL != "https://resources.tidal.com/images/1a2b3c4d/1111/2222/3333/444455556666/1280x1280.jpg" {
		t.Fatalf("art %q", r.ArtURL)
	}
}

func TestTidalTrackAsksAlbumForDate(t *testing.T) {
	s := &tidalServer{}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Track, ID: "86697483"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 1 || r.Tracks[0].ReleaseDate != "2019-04-12" || r.Tracks[0].AlbumArtist != "Example Artist" {
		t.Fatalf("%+v", r.Tracks)
	}
}

func TestTidalExplicitUnknownStaysNil(t *testing.T) {
	m := tidalItem(t, 1)
	delete(m, "explicit")
	s := &tidalServer{playlistRaw: []any{map[string]any{"type": "track", "item": m}}}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Playlist, ID: "36ea71a8-445e-41a4-82ab-6628c581535d"})
	if err != nil || len(r.Tracks) != 1 || r.Tracks[0].Explicit != nil {
		t.Fatalf("%v %+v", err, r.Tracks)
	}
}

func TestTidalRefusedNamesService(t *testing.T) {
	for _, code := range []int{401, 403, 404} {
		s := &tidalServer{status: code}
		_, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Album, ID: "86697482"})
		if err == nil || !strings.Contains(err.Error(), "tidal") || !strings.Contains(err.Error(), strconv.Itoa(code)) {
			t.Fatalf("%d: %v", code, err)
		}
	}
}

func TestTidalNoTokenFailsClearly(t *testing.T) {
	_, err := Tidal{Base: "http://127.0.0.1:1"}.Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Album, ID: "1"})
	if err == nil || !strings.Contains(err.Error(), "tidal") || !strings.Contains(err.Error(), "token") {
		t.Fatal(err)
	}
}

func TestTidalMidWalkFailureKeepsEarlierPages(t *testing.T) {
	base := &tidalServer{perPage: 2, n: 5}
	h := base.handler(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") == "2" {
			w.WriteHeader(500)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	r, err := Tidal{Base: srv.URL, Token: "x"}.Load(context.Background(), links.Link{Service: links.Tidal, Kind: links.Album, ID: "86697482"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 2 || !r.Truncated || !strings.Contains(r.Note, "tidal") {
		t.Fatalf("n=%d trunc=%v note=%q", len(r.Tracks), r.Truncated, r.Note)
	}
}
