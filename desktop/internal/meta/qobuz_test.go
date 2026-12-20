package meta

import (
	"errors"
	"context"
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

func qobuzFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/qobuz/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// qobuzServer is the web origin (shell + bundle) and the catalogue API in one.
type qobuzServer struct {
	mu       sync.Mutex
	bundles  int
	api      []*http.Request
	perPage  int // playlist/album page size the server really gives
	status   int // non-zero: every API call answers it
	statusAt int // answer status only for API calls numbered >= this (1-based, 0 = all)
}

func (s *qobuzServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/track/1":
			w.Write(qobuzFile(t, "shell.html"))
		case strings.HasSuffix(r.URL.Path, "/js/main.js"):
			s.mu.Lock()
			s.bundles++
			s.mu.Unlock()
			w.Write(qobuzFile(t, "main.js"))
		case strings.HasPrefix(r.URL.Path, "/api/"):
			s.mu.Lock()
			s.api = append(s.api, r)
			n := len(s.api)
			s.mu.Unlock()
			if s.status != 0 && n >= s.statusAt {
				w.WriteHeader(s.status)
				return
			}
			s.api2(t, w, r)
		default:
			w.WriteHeader(404)
		}
	}
}

func (s *qobuzServer) api2(t *testing.T, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	off, _ := strconv.Atoi(q.Get("offset"))
	switch r.URL.Path {
	case "/api/playlist/get", "/api/album/get":
		file := "playlist.json"
		if r.URL.Path == "/api/album/get" {
			file = "album.json"
		}
		m := jsonMap(t, qobuzFile(t, file))
		tr := m["tracks"].(map[string]any)
		all := tr["items"].([]any)
		var page []any
		for i := off; i < len(all) && (s.perPage == 0 || len(page) < s.perPage); i++ {
			page = append(page, all[i])
		}
		tr["items"], tr["offset"] = page, off
		writeJSON(w, m)
	case "/api/track/get":
		w.Write(qobuzFile(t, "track.json"))
	default:
		w.WriteHeader(404)
	}
}

func (s *qobuzServer) loader(t *testing.T) Qobuz {
	srv := httptest.NewServer(s.handler(t))
	t.Cleanup(srv.Close)
	resetQobuzIDs()
	return Qobuz{Base: srv.URL + "/api", Web: srv.URL}
}

func resetQobuzIDs() {
	qobuzIDs.Lock()
	qobuzIDs.m = map[string]qobuzID{}
	qobuzIDs.Unlock()
}

func TestQobuzAppID(t *testing.T) {
	s := &qobuzServer{}
	q := s.loader(t)
	for i := 0; i < 2; i++ {
		if _, err := q.Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Album, ID: "0093624915713"}); err != nil {
			t.Fatal(err)
		}
	}
	if s.bundles != 1 {
		t.Fatalf("bundle fetched %d times, want once (cached)", s.bundles)
	}
	for _, r := range s.api {
		if r.Header.Get("X-App-Id") != "712109809" {
			t.Fatalf("app id %q", r.Header.Get("X-App-Id"))
		}
		for _, h := range []string{"X-User-Auth-Token", "Authorization", "Cookie"} {
			if r.Header.Get(h) != "" {
				t.Fatalf("%s sent", h)
			}
		}
		if r.URL.Query().Get("user_auth_token") != "" {
			t.Fatal("user token in query")
		}
	}
}

func TestQobuzAppIDRefetchedOnceOnRefusal(t *testing.T) {
	s := &qobuzServer{status: 403}
	_, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Album, ID: "x"})
	if err == nil || !strings.Contains(err.Error(), "qobuz") || !strings.Contains(err.Error(), "403") {
		t.Fatal(err)
	}
	if s.bundles != 2 || len(s.api) != 2 {
		t.Fatalf("bundles=%d api=%d, want one refetch and no loop", s.bundles, len(s.api))
	}
}

func TestQobuzRefusedNamesService(t *testing.T) {
	for _, code := range []int{401, 404} {
		s := &qobuzServer{status: code}
		_, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Playlist, ID: "1"})
		if err == nil || !strings.Contains(err.Error(), "qobuz") || !strings.Contains(err.Error(), strconv.Itoa(code)) {
			t.Fatalf("%d: %v", code, err)
		}
	}
}

func TestQobuzAlbumTitlesKeepVersion(t *testing.T) {
	s := &qobuzServer{}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Album, ID: "0093624915713"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Dookie" || r.Artist != "Green Day" || r.Date != "1994-02-01" || len(r.Tracks) != 3 || r.Truncated {
		t.Fatalf("%+v", r)
	}
	want := []struct{ title, version string }{{"Sabotage", ""}, {"Flagpole Sitta", "Live At London Stadium"}, {"Poison", "Edit"}}
	for i, w := range want {
		tr := r.Tracks[i]
		if tr.Title != w.title || tr.Version != w.version {
			t.Fatalf("%d: %q / %q", i, tr.Title, tr.Version)
		}
	}
	tr := r.Tracks[0]
	if tr.Album != "Dookie" || tr.AlbumArtist != "Green Day" || tr.Artist != "Green Day" || tr.ISRC != "USRE11600001" ||
		tr.Explicit == nil || !*tr.Explicit || r.Tracks[1].Explicit == nil || *r.Tracks[1].Explicit ||
		tr.DurationMs != 181000 || tr.ReleaseDate != "1994-02-01" || tr.Year != 1994 || tr.Source != "qobuz" ||
		!strings.HasPrefix(tr.ArtURL, "https://static.qobuz.com/") {
		t.Fatalf("%+v", tr)
	}
}

func TestQobuzVersionAlreadyInTitleNotRepeated(t *testing.T) {
	for _, c := range []struct{ title, v, want string }{
		{"Song (Live)", "Live", ""}, {"Song - Live", "Live", ""}, {"Alive", "Live", "Live"}, {"Song", "Live", "Live"},
	} {
		if got := qobuzToTrack(qobuzTrack{Title: c.title, Version: c.v}, nil).Version; got != c.want {
			t.Fatalf("%q+%q: version %q, want %q", c.title, c.v, got, c.want)
		}
	}
}

func TestQobuzPlaylistPaged(t *testing.T) {
	s := &qobuzServer{perPage: 2} // gives 2 per page whatever limit asks
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Playlist, ID: "3211894"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "'90s Workout" || r.Artist != "Qobuz" || len(r.Tracks) != 6 || r.Truncated {
		t.Fatalf("title=%q artist=%q n=%d trunc=%v note=%q", r.Title, r.Artist, len(r.Tracks), r.Truncated, r.Note)
	}
	if !strings.HasPrefix(r.ArtURL, "https://") {
		t.Fatalf("art %q", r.ArtURL)
	}
	var offs []string
	for _, rq := range s.api {
		offs = append(offs, rq.URL.Query().Get("offset"))
	}
	if strings.Join(offs, ",") != "0,2,4" {
		t.Fatalf("offsets %v", offs)
	}
	seen := map[string]bool{}
	for _, tr := range r.Tracks {
		k := fmt.Sprint(tr.Title, tr.ISRC)
		if seen[k] || tr.Album == "" || tr.ISRC == "" {
			t.Fatalf("dup or gap: %+v", tr)
		}
		seen[k] = true
	}
	if r.Tracks[1].Title != "Flagpole Sitta" || r.Tracks[1].Album != "Flagpole Sitta" || r.Tracks[1].Artist != "Harvey Danger" {
		t.Fatalf("%+v", r.Tracks[1])
	}
}

func TestQobuzPlaylistPageFailsKeepsEarlierPages(t *testing.T) {
	s := &qobuzServer{perPage: 2, status: 500, statusAt: 2}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Playlist, ID: "3211894"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 2 || !r.Truncated || !strings.Contains(r.Note, "qobuz") {
		t.Fatalf("n=%d trunc=%v note=%q", len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestQobuzTrack(t *testing.T) {
	s := &qobuzServer{}
	r, err := s.loader(t).Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Track, ID: "35615398"})
	if err != nil || len(r.Tracks) != 1 || r.Tracks[0].Title != "Flagpole Sitta" || r.Tracks[0].Album == "" || r.Tracks[0].ISRC == "" || r.Tracks[0].QobuzID == "" {
		t.Fatalf("%v %+v", err, r)
	}
}

// QZ-M1: Qobuz's public API 404s some links from some countries (India); the gateway's Qobuz mirror walks regions.
// A refusal falls back to the lane; a working API never calls it; a lane failure keeps the API's error.
func TestQobuzLaneFallback(t *testing.T) {
	lane := []byte(`{"title":"Estigia","artist":"Stamina","artwork_url":"https://static.qobuz.com/images/covers/a_600.jpg",
		"date":"2024-03-01","total_tracks":2,"tracks":[{"id":"2501","title":"Uno","artists":["Stamina"],"album":"Estigia",
		"album_id":"uq8ew5w1qak96","album_artist":"Stamina","date":"2024-03-01","isrc":"esa011234567","track_number":1,"disc_number":1,
		"duration_ms":300000}]}`)
	var asked []string
	s := &qobuzServer{status: 404}
	q := s.loader(t)
	q.Lane = func(ctx context.Context, kind, id string) ([]byte, error) {
		asked = append(asked, kind+"/"+id)
		return lane, nil
	}
	r, err := q.Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Album, ID: "uq8ew5w1qak96"})
	if err != nil || r.Service != links.Qobuz || r.Title != "Estigia" || len(r.Tracks) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	tr := r.Tracks[0]
	if tr.QobuzID != "2501" || tr.Source != "qobuz" || tr.ISRC != "ESA011234567" || tr.TrackTotal != 2 || tr.Year != 2024 {
		t.Fatalf("track %+v", tr)
	}
	if len(asked) != 1 || asked[0] != "album/uq8ew5w1qak96" {
		t.Fatalf("lane asked %v", asked)
	}
	ok := &qobuzServer{}
	q2 := ok.loader(t)
	q2.Lane = func(context.Context, string, string) ([]byte, error) { t.Fatal("lane called while the API works"); return nil, nil }
	if _, err := q2.Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Album, ID: "0093624915713"}); err != nil {
		t.Fatal(err)
	}
	q.Lane = func(context.Context, string, string) ([]byte, error) { return nil, errors.New("qobuz: not found on Qobuz") }
	if _, err := q.Load(context.Background(), links.Link{Service: links.Qobuz, Kind: links.Album, ID: "x"}); err == nil ||
		!strings.Contains(err.Error(), "404") {
		t.Fatalf("lane failure must keep the API error: %v", err)
	}
}
