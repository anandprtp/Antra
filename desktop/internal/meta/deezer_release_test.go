package meta

import (
	"errors"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

func readJSON(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile("testdata/deezer/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// item clones the captured paged track item as track n (1-based).
func item(t *testing.T, n int) map[string]any {
	m := readJSON(t, "album_track_item.json")
	m["id"] = 1000 + n
	m["title"] = fmt.Sprintf("Song %d", n)
	m["isrc"] = fmt.Sprintf("USRC1%07d", n)
	m["track_position"] = n
	m["disk_number"] = 1 + n/40
	return m
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// pager serves /{kind}/{id}/tracks like Deezer: pages of at most perPage
// whatever limit asks for. ignoreIndex makes it always answer the first page.
func pager(t *testing.T, n, perPage int, ignoreIndex bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idx, _ := strconv.Atoi(r.URL.Query().Get("index"))
		if ignoreIndex {
			idx = 0
		}
		var data []any
		for i := idx; i < n && len(data) < perPage; i++ {
			data = append(data, item(t, i+1))
		}
		writeJSON(w, map[string]any{"data": data, "total": n})
	}
}

func deezerFor(t *testing.T, mux *http.ServeMux) Deezer {
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return Deezer{HTTP: s.Client(), Base: s.URL}
}

func TestDeezerAlbumAllTracks(t *testing.T) {
	head := readJSON(t, "album.json") // embeds 2 tracks, nb_tracks 57, no next
	mux := http.NewServeMux()
	mux.HandleFunc("/album/53105092/tracks", pager(t, 57, 25, false))
	mux.HandleFunc("/album/53105092", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Language") != "en" { // else Deezer localises "Various Artists" by IP
			t.Errorf("Accept-Language %q", r.Header.Get("Accept-Language"))
		}
		writeJSON(w, head)
	})
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "53105092"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 57 || r.Truncated {
		t.Fatalf("tracks %d truncated %v", len(r.Tracks), r.Truncated)
	}
	for i, tr := range r.Tracks {
		if tr.Title != fmt.Sprintf("Song %d", i+1) || tr.ISRC == "" || tr.TrackNumber != i+1 || tr.DiscNumber == 0 {
			t.Fatalf("track %d: %+v", i, tr)
		}
		if tr.Album != r.Title || tr.AlbumArtist != "Chris Brown" || tr.ArtURL != r.ArtURL || tr.Source != "deezer" {
			t.Fatalf("track %d album fields: %+v", i, tr)
		}
	}
	if r.Artist != "Chris Brown" || !strings.Contains(r.ArtURL, "1000x1000") || r.Date != "2017-12-13" {
		t.Errorf("release: %q %q %q", r.Artist, r.ArtURL, r.Date)
	}
}

func TestDeezerPlaylistOver400(t *testing.T) {
	pl := readJSON(t, "playlist.json")
	pl["nb_tracks"] = 450
	pl["tracks"] = map[string]any{"data": []any{item(t, 1), item(t, 2)}} // embedded subset
	mux := http.NewServeMux()
	mux.HandleFunc("/playlist/7/tracks", pager(t, 450, 100, false))
	mux.HandleFunc("/playlist/7", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, pl) })
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Playlist, ID: "7"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 450 || r.Truncated || r.Artist != "Deezer Charts" {
		t.Fatalf("%d %v %q", len(r.Tracks), r.Truncated, r.Artist)
	}
	if r.Tracks[449].Title != "Song 450" {
		t.Errorf("last %q", r.Tracks[449].Title)
	}
}

func TestDeezerWalkStopsOnRepeat(t *testing.T) {
	head := readJSON(t, "album.json")
	head["nb_tracks"] = 999
	mux := http.NewServeMux()
	mux.HandleFunc("/album/1/tracks", func(w http.ResponseWriter, r *http.Request) {
		var data []any
		for i := 1; i <= 25; i++ {
			data = append(data, item(t, i))
		}
		writeJSON(w, map[string]any{"data": data}) // ignores index, no total
	})
	mux.HandleFunc("/album/1", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, head) })
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 25 {
		t.Fatalf("got %d, want 25 with no duplicates", len(r.Tracks))
	}
}

func TestDeezerWalkCapsAt5000(t *testing.T) {
	head := readJSON(t, "album.json")
	head["nb_tracks"] = 6000
	mux := http.NewServeMux()
	mux.HandleFunc("/album/1/tracks", pager(t, 6000, 100, false))
	mux.HandleFunc("/album/1", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, head) })
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 5000 || !r.Truncated || r.Note == "" {
		t.Fatalf("%d %v %q", len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestDeezerWalkFailureKeepsPartial(t *testing.T) {
	head := readJSON(t, "album.json")
	head["nb_tracks"] = 150
	mux := http.NewServeMux()
	mux.HandleFunc("/album/1/tracks", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("index") != "0" {
			http.Error(w, "boom", 500)
			return
		}
		pager(t, 150, 100, false)(w, r)
	})
	mux.HandleFunc("/album/1", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, head) })
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "1"})
	if err != nil || len(r.Tracks) != 100 || !r.Truncated || !strings.Contains(r.Note, "500") {
		t.Fatalf("%v %d %v %q", err, len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestDeezerTrack(t *testing.T) {
	b, _ := os.ReadFile("testdata/deezer_track.json")
	mux := http.NewServeMux()
	mux.HandleFunc("/track/3135556", func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Track, ID: "3135556"})
	if err != nil || len(r.Tracks) != 1 || r.Kind != links.Track || r.Title != "Harder, Better, Faster, Stronger" || r.Tracks[0].ISRC != "GBDUW0000059" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestDeezerErrorBody(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/album/1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":{"message":"no data"}}`))
	})
	if _, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "1"}); err == nil {
		t.Error("error body accepted")
	}
}

func TestDeezerQuotaAndNotFound(t *testing.T) { // both come back as HTTP 200 with an error body
	mux := http.NewServeMux()
	mux.HandleFunc("/track/1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":{"type":"Exception","message":"Quota limit exceeded","code":4}}`))
	})
	mux.HandleFunc("/track/2", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":{"type":"DataException","message":"no data","code":800}}`))
	})
	d := deezerFor(t, mux)
	if _, err := d.TrackByRef(context.Background(), "1"); !errors.Is(err, ErrDeezerQuota) {
		t.Errorf("quota: %v", err)
	}
	if _, err := d.TrackByRef(context.Background(), "2"); !errors.Is(err, ErrDeezerNotFound) {
		t.Errorf("not found: %v", err)
	}
}

func TestGetJSONCap(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"x":"` + strings.Repeat("a", 9<<20) + `"}`))
	}))
	defer s.Close()
	var v map[string]any
	if err := getJSON(context.Background(), s.Client(), s.URL, nil, &v); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("9 MiB body: %v", err)
	}
	s2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 404) }))
	defer s2.Close()
	if err := getJSON(context.Background(), s2.Client(), s2.URL, nil, &v); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("404: %v", err)
	}
}

func TestPreviewHTTPSOnly(t *testing.T) {
	d := deezerTrack{Preview: "http://cdn.example/p.mp3"}
	if got := deezerToTrack(d, deezerAlbumCtx{}).PreviewURL; got != "" {
		t.Errorf("http preview kept: %q", got)
	}
	d.Preview = "https://cdn.example/p.mp3"
	if got := deezerToTrack(d, deezerAlbumCtx{}).PreviewURL; got == "" {
		t.Error("https preview dropped")
	}
}

func TestDeezerPlaylistWalkFailureIsTruncated(t *testing.T) {
	pl := readJSON(t, "playlist.json")
	pl["nb_tracks"] = 450
	pl["tracks"] = map[string]any{"data": []any{item(t, 1), item(t, 2)}}
	mux := http.NewServeMux()
	mux.HandleFunc("/playlist/7/tracks", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) })
	mux.HandleFunc("/playlist/7", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, pl) })
	r, err := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Playlist, ID: "7"})
	if err != nil || len(r.Tracks) != 2 || !r.Truncated || !strings.Contains(r.Note, "500") {
		t.Fatalf("%v %d %v %q", err, len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestDeezerWalkEndsShortIsTruncated(t *testing.T) {
	head := readJSON(t, "album.json")
	head["nb_tracks"] = 60
	mux := http.NewServeMux()
	mux.HandleFunc("/album/1/tracks", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("index") == "0" {
			var data []any
			for i := 1; i <= 30; i++ {
				data = append(data, item(t, i))
			}
			writeJSON(w, map[string]any{"data": data, "total": 60})
			return
		}
		writeJSON(w, map[string]any{"data": []any{}})
	})
	mux.HandleFunc("/album/1", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, head) })
	r, _ := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "1"})
	if len(r.Tracks) != 30 || !r.Truncated || r.Note == "" {
		t.Fatalf("%d %v %q", len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestDeezerExactly5000NotTruncated(t *testing.T) {
	head := readJSON(t, "album.json")
	head["nb_tracks"] = 5000
	mux := http.NewServeMux()
	mux.HandleFunc("/album/1/tracks", pager(t, 5000, 100, false))
	mux.HandleFunc("/album/1", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, head) })
	r, _ := deezerFor(t, mux).Load(context.Background(), links.Link{Service: links.Deezer, Kind: links.Album, ID: "1"})
	if len(r.Tracks) != 5000 || r.Truncated || r.Note != "" {
		t.Fatalf("%d %v %q", len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestItemFieldsSurviveEmptyAlbumCtx(t *testing.T) {
	d := deezerTrack{ReleaseDate: "2020-01-02"}
	d.Album.Artist.Name = "AA"
	d.Album.CoverXL = "https://x/c.jpg"
	got := deezerToTrack(d, deezerAlbumCtx{title: "T"})
	if got.ReleaseDate != "2020-01-02" || got.AlbumArtist != "AA" || got.ArtURL != "https://x/c.jpg" {
		t.Errorf("%+v", got)
	}
}

func TestGetJSONNotJSON(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }))
	defer s.Close()
	var v map[string]any
	if err := getJSON(context.Background(), s.Client(), s.URL, nil, &v); err == nil {
		t.Error("non-JSON 2xx accepted")
	}
}

func TestNewClientShared(t *testing.T) {
	if newClient() != newClient() {
		t.Error("newClient built a second client")
	}
}
