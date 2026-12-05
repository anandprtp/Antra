package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

const newAlbumHash = "aaaa1111bbbb2222cccc3333dddd4444eeee5555ffff6666aaaa7777bbbb8888"

func spFixture(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile("testdata/spotify/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func spID(n int) string { return fmt.Sprintf("%022d", n) }

// spFake is a stand-in for the token endpoint, pathfinder, spclient and the
// web player's index + bundle.
type spFake struct {
	t        *testing.T
	srv      *httptest.Server
	query    func(op, hash string, vars map[string]any) (int, any)
	isrc     func(gid string) (int, any)
	tokens   atomic.Int32
	bundles  atomic.Int32
	queries  atomic.Int32
	isrcHits atomic.Int32
}

func newSpFake(t *testing.T) *spFake {
	f := &spFake{t: t}
	bundle, err := os.ReadFile("testdata/spotify/bundle.js")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokens.Add(1)
		q := r.URL.Query()
		if q.Get("totpVer") != spotifyTOTPVersion || len(q.Get("totp")) != 6 || q.Get("totp") != q.Get("totpServer") {
			http.Error(w, "bad totp", 400)
			return
		}
		writeJSON(w, map[string]any{"accessToken": "tok", "isAnonymous": true,
			"accessTokenExpirationTimestampMs": time.Now().Add(time.Hour).UnixMilli()})
	})
	mux.HandleFunc("/pathfinder/v2/query", func(w http.ResponseWriter, r *http.Request) {
		f.queries.Add(1)
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no token", 401)
			return
		}
		var body struct {
			Variables     map[string]any `json:"variables"`
			OperationName string         `json:"operationName"`
			Extensions    struct {
				PersistedQuery struct {
					SHA256Hash string `json:"sha256Hash"`
				} `json:"persistedQuery"`
			} `json:"extensions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		st, v := f.query(body.OperationName, body.Extensions.PersistedQuery.SHA256Hash, body.Variables)
		if s, ok := v.(string); ok {
			w.WriteHeader(st)
			io.WriteString(w, s)
			return
		}
		w.WriteHeader(st)
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("/metadata/4/track/", func(w http.ResponseWriter, r *http.Request) {
		f.isrcHits.Add(1)
		gid := strings.TrimPrefix(r.URL.Path, "/metadata/4/track/")
		st, v := 404, any(map[string]any{})
		if f.isrc != nil {
			st, v = f.isrc(gid)
		}
		w.WriteHeader(st)
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("/cdn/build/web-player/web-player.abc123.js", func(w http.ResponseWriter, r *http.Request) {
		f.bundles.Add(1)
		w.Write(bundle)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><script src="%s/cdn/build/web-player/web-player.abc123.js"></script></html>`, f.srv.URL)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *spFake) client() *Spotify {
	return &Spotify{HTTP: f.srv.Client(), Web: f.srv.URL, API: f.srv.URL, SPClient: f.srv.URL}
}

// albumPage builds a getAlbum answer holding tracks [offset, offset+n) of total.
func albumPage(t *testing.T, offset, n, total int) map[string]any {
	page := spFixture(t, "album_page.json")
	au := page["data"].(map[string]any)["albumUnion"].(map[string]any)
	tv := au["tracksV2"].(map[string]any)
	proto := tv["items"].([]any)[0].(map[string]any)
	b, _ := json.Marshal(proto)
	var items []any
	for i := offset; i < offset+n && i < total; i++ {
		var it map[string]any
		json.Unmarshal(b, &it)
		tr := it["track"].(map[string]any)
		tr["uri"] = "spotify:track:" + spID(i+1)
		tr["name"] = fmt.Sprintf("Song %d", i+1)
		tr["trackNumber"] = i + 1
		items = append(items, it)
	}
	tv["items"] = items
	tv["totalCount"] = total
	return page
}

func TestTOTP(t *testing.T) {
	if got := totp([]byte("12345678901234567890"), time.Unix(59, 0), 30, 8); got != "94287082" {
		t.Fatalf("RFC 6238 vector: got %s", got)
	}
	// Spotify's secret and period, cross-checked with pyotp.TOTP(secret).at(1700000000).
	if got := spotifyTOTP(time.Unix(1700000000, 0)); got != "371599" {
		t.Fatalf("spotify code: got %s", got)
	}
	if spotifyTOTPVersion != "61" {
		t.Fatalf("version %s", spotifyTOTPVersion)
	}
}

func TestGID(t *testing.T) {
	got, err := spotifyGID("6rqhFgbbKwnb9MLmUQDhG6")
	if err != nil || got != "d3aca7e43e3b452cbfa9ddd2eab9497e" {
		t.Fatalf("got %q %v", got, err)
	}
	for _, bad := range []string{"", "short", "6rqhFgbbKwnb9MLmUQDhG!", "ZZZZZZZZZZZZZZZZZZZZZZ"} {
		if _, err := spotifyGID(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}

func TestAlbumPagesByReceived(t *testing.T) {
	f := newSpFake(t)
	var limits []any
	var mu sync.Mutex
	f.query = func(op, hash string, vars map[string]any) (int, any) {
		if op != "getAlbum" {
			return 400, "wrong op"
		}
		mu.Lock()
		limits = append(limits, vars["limit"])
		mu.Unlock()
		off := int(vars["offset"].(float64))
		return 200, albumPage(t, off, 50, 120)
	}
	r, err := f.client().Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Album, ID: "1ATL5GLyefJaxhQzSPVrLX"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 120 || r.Truncated {
		t.Fatalf("got %d tracks truncated=%v %q", len(r.Tracks), r.Truncated, r.Note)
	}
	for i, tr := range r.Tracks {
		if tr.Title != fmt.Sprintf("Song %d", i+1) || tr.TrackNumber != i+1 {
			t.Fatalf("track %d: %q #%d", i, tr.Title, tr.TrackNumber)
		}
		if tr.Album != "Scorpion" || tr.AlbumArtist != "Drake" || tr.Artist != "Drake" || tr.Source != "spotify" {
			t.Fatalf("track %d: %+v", i, tr)
		}
		if tr.ArtURL != "https://i.scdn.co/image/ab67616d0000b273f907de96b9a4fbc04accc0d5" || tr.DurationMs != 136186 {
			t.Fatalf("track %d art/duration: %+v", i, tr)
		}
	}
	if r.Title != "Scorpion" || r.Artist != "Drake" || r.Date != "2018-06-29" || r.Kind != links.Album {
		t.Fatalf("release: %+v", r)
	}
	if len(limits) != 3 || limits[0] != float64(300) {
		t.Fatalf("limits %v", limits)
	}
	if f.tokens.Load() != 1 {
		t.Fatalf("token fetched %d times, want 1 (cached)", f.tokens.Load())
	}
}

func TestAlbumRepeatedFirstPageStops(t *testing.T) {
	f := newSpFake(t)
	f.query = func(op, hash string, vars map[string]any) (int, any) {
		return 200, albumPage(t, 0, 50, 120) // ignores offset
	}
	r, err := f.client().Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Album, ID: "1ATL5GLyefJaxhQzSPVrLX"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 50 || !r.Truncated {
		t.Fatalf("got %d truncated=%v", len(r.Tracks), r.Truncated)
	}
}

func TestPlaylistNullItems(t *testing.T) {
	f := newSpFake(t)
	f.query = func(op, hash string, vars map[string]any) (int, any) {
		if op != "fetchPlaylist" {
			return 400, "wrong op"
		}
		p := spFixture(t, "playlist_page.json")
		pl := p["data"].(map[string]any)["playlistV2"].(map[string]any)
		c := pl["content"].(map[string]any)
		items := c["items"].([]any)
		second := items[1].(map[string]any)["itemV2"].(map[string]any)["data"].(map[string]any)
		second["artists"] = nil
		second["contentRating"] = nil
		c["items"] = []any{items[0], map[string]any{"itemV2": nil}, nil, items[1]}
		c["totalCount"] = 4
		return 200, p
	}
	r, err := f.client().Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Playlist, ID: "37i9dQZEVXbMDoHDwVN2tF"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 2 {
		t.Fatalf("got %d tracks: %+v", len(r.Tracks), r.Tracks)
	}
	if r.Artist != "Spotify" || r.Title != "Top 50 - Global" || r.ArtURL != "https://mosaic.scdn.co/640/abc" {
		t.Fatalf("release header: %+v", r)
	}
	if r.Tracks[0].Title != "All I Want for Christmas Is You" || r.Tracks[0].Artist != "Mariah Carey" || r.Tracks[0].Album != "Merry Christmas" {
		t.Fatalf("first: %+v", r.Tracks[0])
	}
	if r.Tracks[1].Artist != "" || len(r.Tracks[1].Artists) != 0 || r.Tracks[1].Explicit != nil || r.Tracks[1].Title == "" {
		t.Fatalf("null-artists track: %+v", r.Tracks[1])
	}
}

func TestHashRotation(t *testing.T) {
	f := newSpFake(t)
	f.query = func(op, hash string, vars map[string]any) (int, any) {
		off := int(vars["offset"].(float64))
		// the first page is served with the old hash, then Spotify rotates mid-walk
		if (off == 0 && hash == spotifyHashes["getAlbum"]) || hash == newAlbumHash {
			return 200, albumPage(t, off, 50, 120)
		}
		return 412, `"Invalid query hash"`
	}
	s := f.client()
	r, err := s.Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Album, ID: "1ATL5GLyefJaxhQzSPVrLX"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 120 || f.bundles.Load() != 1 {
		t.Fatalf("tracks %d bundles %d", len(r.Tracks), f.bundles.Load())
	}
	// pages: 0 old ok, 50 old 412, 50 new ok, 100 new ok
	if f.queries.Load() != 4 {
		t.Fatalf("queries %d", f.queries.Load())
	}

	// A hash the bundle cannot cure is an error after one retry, not a loop.
	g := newSpFake(t)
	g.query = func(op, hash string, vars map[string]any) (int, any) { return 412, `"Invalid query hash"` }
	if _, err := g.client().Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Album, ID: "1ATL5GLyefJaxhQzSPVrLX"}); err == nil {
		t.Fatal("want error")
	}
	if g.bundles.Load() != 1 || g.queries.Load() != 2 {
		t.Fatalf("bundles %d queries %d", g.bundles.Load(), g.queries.Load())
	}
}

func TestISRCFromSPClient(t *testing.T) {
	f := newSpFake(t)
	f.query = func(op, hash string, vars map[string]any) (int, any) {
		return 200, albumPage(t, int(vars["offset"].(float64)), 50, 20)
	}
	gidOK := map[string]string{}
	for i := 1; i <= 20; i += 2 {
		g, _ := spotifyGID(spID(i))
		gidOK[g] = fmt.Sprintf("USRC1%07d", i)
	}
	f.isrc = func(gid string) (int, any) {
		if isrc, ok := gidOK[gid]; ok {
			m := spFixture(t, "spclient_track.json")
			m["external_id"] = []any{map[string]any{"type": "isrc", "id": strings.ToLower(isrc)}}
			return 200, m
		}
		return 404, map[string]any{}
	}
	r, err := f.client().Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Album, ID: "1ATL5GLyefJaxhQzSPVrLX"})
	if err != nil {
		t.Fatal(err)
	}
	for i, tr := range r.Tracks {
		want := ""
		if (i+1)%2 == 1 {
			want = fmt.Sprintf("USRC1%07d", i+1)
		}
		if tr.ISRC != want || tr.ISRCGuessed {
			t.Errorf("track %d: isrc %q want %q", i+1, tr.ISRC, want)
		}
	}
	if f.isrcHits.Load() != 20 {
		t.Fatalf("spclient hits %d", f.isrcHits.Load())
	}
}

func TestSingleTrack(t *testing.T) {
	f := newSpFake(t)
	f.query = func(op, hash string, vars map[string]any) (int, any) {
		if op != "getTrack" || vars["uri"] != "spotify:track:6rqhFgbbKwnb9MLmUQDhG6" {
			return 400, "wrong"
		}
		return 200, spFixture(t, "track.json")
	}
	f.isrc = func(gid string) (int, any) { return 200, spFixture(t, "spclient_track.json") }
	r, err := f.client().Load(context.Background(), links.Link{Service: links.Spotify, Kind: links.Track, ID: "6rqhFgbbKwnb9MLmUQDhG6"})
	if err != nil {
		t.Fatal(err)
	}
	tr := r.Tracks[0]
	if len(r.Tracks) != 1 || tr.Title != "Speak To Me - 2011 Remastered Version" || tr.Artist != "Pink Floyd" ||
		tr.ISRC != "GBN9Y1100076" || tr.Year != 1973 || tr.Explicit == nil || *tr.Explicit {
		t.Fatalf("%+v", tr)
	}
}

func TestExplicit(t *testing.T) {
	cases := []struct {
		in   string
		want *bool
	}{
		{`{"contentRating":{"label":"EXPLICIT"}}`, ptrBool(true)},
		{`{"contentRating":{"label":"NONE"}}`, ptrBool(false)},
		{`{"contentRating":{}}`, nil},
		{`{"contentRating":null}`, nil},
		{`{}`, nil},
	}
	for _, c := range cases {
		var tr spTrack
		if err := json.Unmarshal([]byte(c.in), &tr); err != nil {
			t.Fatal(err)
		}
		got := tr.explicit()
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: got %v", c.in, got)
		}
	}
}

func ptrBool(b bool) *bool { return &b }
