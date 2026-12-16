package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	fp "path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	jwt   = "eyJhbGciOiJFUzI1NiJ9.eyJpc3MiOiJ0ZXN0IiwiZXhwIjo0MTAyNDQ0ODAwfQ.c2ln"
	idA   = "0000000000000000000001"
	idB   = "0000000000000000000002"
	idC   = "0000000000000000000003"
	idPL  = "0000000000000000000009"
	idPL2 = "0000000000000000000008"
)

// fake serves Spotify (token + pathfinder), Apple (web player, AMP) and iTunes on one server.
type fake struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	hits    map[string]int
	queries []map[string]any // spotify variables per call
	sp      func(op string, vars map[string]any) (int, any)
	amp     func(path, rawQuery string) (int, any)
	it      func(path, rawQuery string) (int, any)
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, hits: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits[r.URL.Path]++
		f.mu.Unlock()
		reply := func(st int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(st)
			if s, ok := v.(string); ok {
				fmt.Fprint(w, s)
				return
			}
			json.NewEncoder(w).Encode(v)
		}
		switch {
		case r.URL.Path == "/api/token":
			reply(200, map[string]any{"accessToken": "tok", "isAnonymous": true,
				"accessTokenExpirationTimestampMs": time.Now().Add(time.Hour).UnixMilli()})
		case r.URL.Path == "/pathfinder/v2/query":
			var b struct {
				OperationName string
				Variables     map[string]any
			}
			json.NewDecoder(r.Body).Decode(&b)
			f.mu.Lock()
			f.queries = append(f.queries, b.Variables)
			f.mu.Unlock()
			if f.sp == nil {
				reply(500, "")
				return
			}
			st, v := f.sp(b.OperationName, b.Variables)
			if st != 200 {
				reply(st, v)
				return
			}
			reply(200, map[string]any{"data": v})
		case r.URL.Path == "/us/browse":
			fmt.Fprint(w, `<script src="/assets/index.js"></script>`)
		case strings.HasPrefix(r.URL.Path, "/assets/"):
			fmt.Fprintf(w, `var x="%s";`, jwt)
		case strings.HasPrefix(r.URL.Path, "/v1/catalog/"):
			if f.amp == nil {
				reply(500, "")
				return
			}
			st, v := f.amp(r.URL.Path, r.URL.RawQuery)
			reply(st, v)
		default:
			if f.it == nil {
				reply(500, "")
				return
			}
			st, v := f.it(r.URL.Path, r.URL.RawQuery)
			reply(st, v)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

func (f *fake) cat(dir string) *Catalog {
	return &Catalog{
		Spotify: &meta.Spotify{HTTP: f.srv.Client(), Web: f.srv.URL, API: f.srv.URL, SPClient: f.srv.URL},
		Apple:   &meta.Apple{HTTP: f.srv.Client(), Web: f.srv.URL, AMPBase: f.srv.URL, ITunes: f.srv.URL},
		Dir:     dir, PreferExplicit: true,
	}
}

func spURI(kind, id string) string { return "spotify:" + kind + ":" + id }

func img(url string) map[string]any {
	return map[string]any{"sources": []any{map[string]any{"url": url, "width": 300}, map[string]any{"url": "http://insecure/x.jpg", "width": 640}}}
}

func names(n ...string) map[string]any {
	var items []any
	for _, s := range n {
		items = append(items, map[string]any{"profile": map[string]any{"name": s}})
	}
	return map[string]any{"items": items}
}

func ctx() context.Context { return context.Background() }

func TestSearchSpotifyEachKind(t *testing.T) {
	f := newFake(t)
	f.sp = func(op string, v map[string]any) (int, any) {
		if op != "searchDesktop" {
			t.Errorf("op %s", op)
		}
		return 200, map[string]any{"searchV2": map[string]any{
			"tracksV2": map[string]any{"items": []any{
				map[string]any{"item": map[string]any{"data": map[string]any{
					"uri": spURI("track", idA), "name": "Song", "artists": names("A1", "A2"), "contentRating": map[string]any{"label": "EXPLICIT"},
					"duration": map[string]any{"totalMilliseconds": 123000}, "albumOfTrack": map[string]any{"name": "Alb", "coverArt": img("https://i/s.jpg")}}}},
				map[string]any{"item": nil}, nil, // null levels
				map[string]any{"item": map[string]any{"data": map[string]any{"uri": spURI("track", idB), "name": "Clean", "contentRating": map[string]any{"label": "CLEAN"}}}},
				map[string]any{"item": map[string]any{"data": map[string]any{"uri": "spotify:local:x", "name": "Local"}}},
			}},
			"albumsV2": map[string]any{"items": []any{
				map[string]any{"data": map[string]any{"uri": spURI("album", idA), "name": "Album", "artists": names("A1"), "coverArt": img("https://i/a.jpg"), "date": map[string]any{"year": 2019}}},
				map[string]any{"data": nil},
			}},
			"artists": map[string]any{"items": []any{
				map[string]any{"data": map[string]any{"uri": spURI("artist", idC), "profile": map[string]any{"name": "Art"}, "visuals": map[string]any{"avatarImage": img("https://i/v.jpg")}}},
			}},
		}}
	}
	c := f.cat("")
	r := c.Search(ctx(), "  hello  ", "song", "spotify")
	if r.Source != "spotify" || len(r.Rows) != 2 || r.Note != "" {
		t.Fatalf("%+v", r)
	}
	s := r.Rows[0]
	if s.Kind != "song" || s.ID != idA || s.Title != "Song" || s.Artist != "A1, A2" || s.Album != "Alb" || s.DurationMs != 123000 ||
		s.ArtURL != "https://i/s.jpg" || s.URL != "https://open.spotify.com/track/"+idA || s.Explicit == nil || !*s.Explicit {
		t.Fatalf("%+v", s)
	}
	if r.Rows[1].Explicit == nil || *r.Rows[1].Explicit {
		t.Fatalf("clean row %+v", r.Rows[1])
	}
	if q := f.queries[0]["searchTerm"]; q != "hello" {
		t.Fatalf("query not trimmed: %q", q)
	}
	a := c.Search(ctx(), "x", "album", "spotify")
	if len(a.Rows) != 1 || a.Rows[0].Year != "2019" || a.Rows[0].URL != "https://open.spotify.com/album/"+idA || a.Rows[0].Explicit != nil {
		t.Fatalf("%+v", a)
	}
	ar := c.Search(ctx(), "x", "artist", "spotify")
	if len(ar.Rows) != 1 || ar.Rows[0].Title != "Art" || ar.Rows[0].ArtURL != "https://i/v.jpg" || ar.Rows[0].URL != "https://open.spotify.com/artist/"+idC {
		t.Fatalf("%+v", ar)
	}
}

func TestSearchEmptyQueryNoCall(t *testing.T) {
	f := newFake(t)
	c := f.cat("")
	for _, q := range []string{"", "   "} {
		r := c.Search(ctx(), q, "song", "spotify")
		if len(r.Rows) != 0 || r.Rows == nil {
			t.Fatalf("%+v", r)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.hits) != 0 {
		t.Fatalf("network used: %v", f.hits)
	}
}

func itSong() map[string]any {
	return map[string]any{"results": []any{
		map[string]any{"trackId": 11, "trackName": "Itsong", "artistName": "Ita", "collectionName": "Itcol", "trackViewUrl": "https://music.apple.com/us/album/itcol/5?i=11&uo=4",
			"artworkUrl100": "https://is/x/100x100bb.jpg", "trackTimeMillis": 1000, "trackExplicitness": "explicit", "releaseDate": "1975-10-31T12:00:00Z"},
		map[string]any{"trackName": "", "trackViewUrl": "https://x"},
		map[string]any{"trackName": "http only", "trackViewUrl": "http://music.apple.com/x"},
	}}
}

func TestSearchFallsBackToApple(t *testing.T) {
	for name, sp := range map[string]func(string, map[string]any) (int, any){
		"error": func(string, map[string]any) (int, any) { return 500, "boom" },
		"empty": func(string, map[string]any) (int, any) { return 200, map[string]any{"searchV2": map[string]any{}} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.sp = sp
			f.it = func(path, q string) (int, any) {
				if path != "/search" || !strings.Contains(q, "entity=song") || !strings.Contains(q, "media=music") {
					t.Errorf("itunes %s?%s", path, q)
				}
				return 200, itSong()
			}
			r := f.cat("").Search(ctx(), "x", "song", "spotify")
			if r.Source != "apple" || r.Note == "" || len(r.Rows) != 1 {
				t.Fatalf("%+v", r)
			}
			s := r.Rows[0]
			if s.ID != "11" || s.URL != "https://music.apple.com/us/album/itcol/5?i=11" || s.ArtURL != "https://is/x/300x300bb.jpg" ||
				s.Year != "1975" || s.Explicit == nil || !*s.Explicit || s.DurationMs != 1000 {
				t.Fatalf("%+v", s)
			}
		})
	}
}

func TestSearchAppleAlbumAndArtist(t *testing.T) {
	f := newFake(t)
	f.it = func(path, q string) (int, any) {
		if strings.Contains(q, "entity=album") {
			return 200, map[string]any{"results": []any{map[string]any{"collectionId": 5, "collectionName": "Alb", "artistName": "Ar",
				"collectionViewUrl": "https://music.apple.com/us/album/alb/5?uo=4", "collectionExplicitness": "cleaned", "releaseDate": "2001-01-01T00:00:00Z"}}}
		}
		return 200, map[string]any{"results": []any{map[string]any{"artistId": 77, "artistName": "Ar"}, map[string]any{"artistName": "no id"}}}
	}
	f.amp = func(path, q string) (int, any) {
		if path != "/v1/catalog/us/artists" || q != "ids=77" {
			t.Errorf("amp %s?%s", path, q)
		}
		return 200, map[string]any{"data": []any{map[string]any{"id": "77", "attributes": map[string]any{"artwork": map[string]any{"url": "https://a/{w}x{h}.jpg", "width": 1000}}}}}
	}
	c := f.cat("")
	al := c.Search(ctx(), "x", "album", "apple")
	if al.Source != "apple" || len(al.Rows) != 1 || al.Rows[0].URL != "https://music.apple.com/us/album/alb/5" || al.Rows[0].Explicit == nil || *al.Rows[0].Explicit {
		t.Fatalf("%+v", al)
	}
	ar := c.Search(ctx(), "x", "artist", "apple")
	if len(ar.Rows) != 1 || ar.Rows[0].ID != "77" || ar.Rows[0].ArtURL != "https://a/300x300.jpg" || ar.Rows[0].URL != "https://music.apple.com/us/artist/77" {
		t.Fatalf("%+v", ar)
	}
}

func TestSearchBothDown(t *testing.T) {
	f := newFake(t)
	r := f.cat("").Search(ctx(), "x", "song", "spotify")
	if len(r.Rows) != 0 || r.Note == "" || r.Source != "apple" {
		t.Fatalf("%+v", r)
	}
}

func discoItem(id, name, typ string, year int) map[string]any {
	d := map[string]any{"id": id, "uri": spURI("album", id), "name": name, "type": typ, "coverArt": img("https://i/" + id)}
	if year > 0 {
		d["date"] = map[string]any{"year": year}
	}
	return d
}

func TestDiscographySpotifyPagesAndGroups(t *testing.T) {
	f := newFake(t)
	f.sp = func(op string, v map[string]any) (int, any) {
		if op == "queryArtistOverview" {
			return 200, map[string]any{"artistUnion": map[string]any{"profile": map[string]any{"name": "Artist"},
				"visuals": map[string]any{"avatarImage": img("https://i/avatar")}}}
		}
		page := func(items ...any) any {
			return map[string]any{"artistUnion": map[string]any{"discography": map[string]any{"all": map[string]any{"totalCount": 4,
				"items": []any{map[string]any{"releases": map[string]any{"items": items}}, map[string]any{"releases": nil}}}}}}
		}
		if v["offset"].(float64) == 0 {
			return 200, page(discoItem(idA, "First", "ALBUM", 2020), discoItem(idB, "Nodate", "SINGLE", 0), discoItem(idA, "Dup of first", "ALBUM", 2020))
		}
		return 200, page(discoItem(idC, "Comp", "COMPILATION", 2018), discoItem(idPL, "Ep", "EP", 2017))
	}
	d := f.cat("").Discography(ctx(), "spotify", idA)
	if d.Error != "" || d.Name != "Artist" || d.ArtURL != "https://i/avatar" {
		t.Fatalf("%+v", d)
	}
	got := map[string][]string{}
	for _, g := range d.Groups {
		for _, r := range g.Releases {
			got[g.Kind] = append(got[g.Kind], r.Title+"|"+r.Year)
		}
	}
	want := map[string]string{"album": "First|2020", "single": "Nodate|,Ep|2017", "compilation": "Comp|2018"}
	for k, w := range want {
		if strings.Join(got[k], ",") != w {
			t.Fatalf("%s = %v want %s (all %v)", k, got[k], w, got)
		}
	}
	if d.Groups[0].Kind != "album" || d.Groups[1].Kind != "single" || d.Groups[2].Kind != "compilation" {
		t.Fatalf("order %+v", d.Groups)
	}
	if len(f.queries) != 3 { // overview + 2 pages (second stops at totalCount)
		t.Fatalf("%d queries", len(f.queries))
	}
}

func TestDiscographyErrors(t *testing.T) {
	f := newFake(t)
	c := f.cat("")
	for _, d := range []Discography{c.Discography(ctx(), "spotify", "bad"), c.Discography(ctx(), "apple", "x/y"), c.Discography(ctx(), "other", idA), c.Discography(ctx(), "spotify", idA)} {
		if d.Error == "" || len(d.Groups) != 0 || d.Groups == nil {
			t.Fatalf("%+v", d)
		}
	}
}

func TestDiscographyAppleCollapse(t *testing.T) {
	f := newFake(t)
	f.it = func(path, q string) (int, any) {
		if path != "/lookup" || !strings.Contains(q, "id=42") || !strings.Contains(q, "entity=album") {
			t.Errorf("%s?%s", path, q)
		}
		col := func(id int, name, expl, date string) any {
			return map[string]any{"wrapperType": "collection", "collectionId": id, "collectionName": name, "artistName": "Ar",
				"collectionExplicitness": expl, "releaseDate": date, "artworkUrl100": "https://is/100x100bb.jpg"}
		}
		return 200, map[string]any{"results": []any{
			map[string]any{"wrapperType": "artist", "artistName": "Ar"},
			col(1, "Album (Clean)", "cleaned", "2020-01-01T00:00:00Z"),
			col(2, "Album", "explicit", "2020-05-05T00:00:00Z"),
			col(3, "Hit - Single", "notExplicit", "2021-01-01T00:00:00Z"),
			col(4, "Live - EP", "notExplicit", ""),
			col(5, "Album", "notExplicit", "2015-01-01T00:00:00Z"), // same title, other year: kept
		}}
	}
	f.amp = func(path, q string) (int, any) { return 404, "" }
	c := f.cat("")
	d := c.Discography(ctx(), "apple", "42")
	if d.Name != "Ar" || d.Error != "" {
		t.Fatalf("%+v", d)
	}
	albums := d.Groups[0]
	if albums.Kind != "album" || len(albums.Releases) != 2 || albums.Releases[0].ID != "2" || albums.Releases[1].ID != "5" {
		t.Fatalf("explicit pair not collapsed to the explicit one: %+v", albums)
	}
	if albums.Releases[0].URL != "https://music.apple.com/us/album/2" {
		t.Fatalf("%+v", albums.Releases[0])
	}
	singles := d.Groups[1]
	if singles.Kind != "single" || len(singles.Releases) != 2 || singles.Releases[0].Title != "Hit" || singles.Releases[1].Title != "Live" || singles.Releases[1].Year != "" {
		t.Fatalf("%+v", singles)
	}
	c.PreferExplicit = false
	if r := c.Discography(ctx(), "apple", "42").Groups[0].Releases; r[0].ID != "1" {
		t.Fatalf("without prefer_explicit the first one stays: %+v", r)
	}
}

func TestSpotifyDiscover(t *testing.T) {
	f := newFake(t)
	var chartURIs []string
	f.sp = func(op string, v map[string]any) (int, any) {
		switch op {
		case "fetchPlaylist":
			chartURIs = append(chartURIs, v["uri"].(string))
			tr := func(album string) any {
				return map[string]any{"itemV2": map[string]any{"data": map[string]any{"albumOfTrack": map[string]any{"uri": spURI("album", album), "name": "Al " + album,
					"artists": names("Z"), "coverArt": img("https://i/c")}}}}
			}
			return 200, map[string]any{"playlistV2": map[string]any{"content": map[string]any{"items": []any{tr(idA), tr(idA), tr(idB), map[string]any{"itemV2": nil}, nil}}}}
		case "searchDesktop":
			pl := func(id, owner string) any {
				return map[string]any{"data": map[string]any{"uri": spURI("playlist", id), "name": "PL " + id, "ownerV2": map[string]any{"data": map[string]any{"name": owner}},
					"images": map[string]any{"items": []any{img("https://i/p")}}}}
			}
			return 200, map[string]any{"searchV2": map[string]any{"playlists": map[string]any{"items": []any{pl(idPL, "Spotify"), pl(idPL2, "Some User"), pl(idPL, "Spotify")}}}}
		}
		return 500, ""
	}
	c := f.cat("")
	r := c.Discover(ctx(), "spotify", "in", "ignored-genre")
	if r.Error != "" || len(r.TopAlbums) != 2 || r.TopAlbums[0].ID != idA || r.TopAlbums[0].Artist != "Z" || r.TopAlbums[0].URL != "https://open.spotify.com/album/"+idA {
		t.Fatalf("%+v", r)
	}
	if len(r.TopPlaylists) != 1 || r.TopPlaylists[0].ID != idPL || r.TopPlaylists[0].Artist != "Spotify" || len(r.GenrePlaylists) != 0 || r.GenrePlaylists == nil {
		t.Fatalf("%+v", r.TopPlaylists)
	}
	if chartURIs[0] != "spotify:playlist:37i9dQZEVXbLZ52XmnySJg" {
		t.Fatalf("india chart: %v", chartURIs)
	}
	c.Discover(ctx(), "spotify", "nowhere", "")
	if chartURIs[1] != "spotify:playlist:"+spTop50["global"] {
		t.Fatalf("unknown region must use Global: %v", chartURIs)
	}
	c.Discover(ctx(), "spotify", "sg", "") // valid region with no own chart
	if chartURIs[2] != "spotify:playlist:"+spTop50["global"] {
		t.Fatalf("region without chart: %v", chartURIs)
	}
}

func apCard(id, name string) any {
	who := map[string]any{"artistName": "Ar"}
	if strings.HasPrefix(id, "pl.") {
		who = map[string]any{"curatorName": "Cur"}
	}
	return map[string]any{"id": id, "attributes": map[string]any{"name": name, "artistName": who["artistName"], "curatorName": who["curatorName"], "url": "https://music.apple.com/us/x/" + id,
		"artwork": map[string]any{"url": "https://a/{w}x{h}.jpg", "width": 600, "height": 600}}}
}

func appleFake(t *testing.T) *fake {
	f := newFake(t)
	f.amp = func(path, q string) (int, any) {
		switch {
		case path == "/v1/catalog/us/charts" && strings.Contains(q, "types=albums"):
			if strings.Contains(q, "genre=15") {
				return 200, map[string]any{"results": map[string]any{"albums": []any{map[string]any{"data": []any{apCard("g1", "Genre Album")}}}}}
			}
			return 200, map[string]any{"results": map[string]any{"albums": []any{map[string]any{"data": []any{apCard("a1", "A1"), map[string]any{"id": ""}}}}}}
		case path == "/v1/catalog/us/charts" && strings.Contains(q, "types=playlists"):
			return 200, map[string]any{"results": map[string]any{"playlists": []any{map[string]any{"data": []any{apCard("pl.1", "P1")}}}}}
		case path == "/v1/catalog/us/genres":
			return 200, map[string]any{"data": []any{
				map[string]any{"id": "34", "attributes": map[string]any{"name": "Music"}},
				map[string]any{"id": "20", "attributes": map[string]any{"name": "Rock"}},
				map[string]any{"id": "15", "attributes": map[string]any{"name": "Jazz"}}}}
		case path == "/v1/catalog/us/search":
			if !strings.Contains(q, "term=Jazz") {
				t.Errorf("search %s", q)
			}
			return 200, map[string]any{"results": map[string]any{"playlists": map[string]any{"data": []any{apCard("pl.j", "Jazz Hits")}}}}
		}
		return 404, ""
	}
	return f
}

func TestAppleDiscoverAndGenres(t *testing.T) {
	f := appleFake(t)
	c := f.cat("")
	g := c.Genres(ctx(), "apple", "us")
	if len(g) != 2 || g[0].Name != "Jazz" || g[1].Name != "Rock" {
		t.Fatalf("%+v", g)
	}
	if sg := c.Genres(ctx(), "spotify", "us"); sg == nil || len(sg) != 0 {
		t.Fatalf("spotify genres %+v", sg)
	}
	r := c.Discover(ctx(), "apple", "us", "")
	if r.Error != "" || len(r.TopAlbums) != 1 || r.TopAlbums[0].ArtURL != "https://a/600x600.jpg" || r.TopAlbums[0].Artist != "Ar" ||
		len(r.TopPlaylists) != 1 || r.TopPlaylists[0].Artist != "Cur" || r.TopPlaylists[0].Kind != "playlist" {
		t.Fatalf("%+v", r)
	}
	r = c.Discover(ctx(), "apple", "global", "15")
	if len(r.TopAlbums) != 1 || r.TopAlbums[0].ID != "g1" || len(r.GenrePlaylists) != 1 || r.GenrePlaylists[0].Title != "Jazz Hits" || len(r.TopPlaylists) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestDiscoverCache(t *testing.T) {
	f := appleFake(t)
	dir := t.TempDir()
	clock := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	c := f.cat(dir)
	c.Now = func() time.Time { return clock }
	c.Discover(ctx(), "apple", "us", "")
	n := f.count("/v1/catalog/us/charts")
	if n != 2 {
		t.Fatalf("charts calls %d", n)
	}
	r := c.Discover(ctx(), "apple", "us", "")
	if f.count("/v1/catalog/us/charts") != n || r.CachedAt != "2026-12-01T12:00:00Z" || len(r.TopAlbums) != 1 {
		t.Fatalf("hit made a call or lost data: %+v", r)
	}
	// a different genre is its own key
	c.Discover(ctx(), "apple", "us", "15")
	if f.count("/v1/catalog/us/charts") == n {
		t.Fatal("genre shares the key")
	}
	clock = clock.Add(cacheTTL + time.Minute)
	n = f.count("/v1/catalog/us/charts")
	c.Discover(ctx(), "apple", "us", "")
	if f.count("/v1/catalog/us/charts") == n {
		t.Fatal("expired entry served")
	}
	if fi, err := os.Stat(fp.Join(dir, cacheFile)); err != nil || fi.Size() > cacheMax {
		t.Fatalf("%v %v", fi, err)
	}
}

func TestDiscoverCacheCorrupt(t *testing.T) {
	f := appleFake(t)
	dir := t.TempDir()
	p := fp.Join(dir, cacheFile)
	os.WriteFile(p, []byte("{not json"), 0o600)
	r := f.cat(dir).Discover(ctx(), "apple", "us", "")
	if len(r.TopAlbums) != 1 {
		t.Fatalf("%+v", r)
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("corrupt file not kept: %v", err)
	}
	var m map[string]any
	if b, _ := os.ReadFile(p); json.Unmarshal(b, &m) != nil {
		t.Fatal("cache not rewritten")
	}
}

func TestDiscoverPartialNotCached(t *testing.T) {
	f := appleFake(t)
	base := f.amp
	fail := true
	f.amp = func(path, q string) (int, any) {
		if fail && strings.Contains(q, "types=albums") {
			return 500, ""
		}
		return base(path, q)
	}
	dir := t.TempDir()
	c := f.cat(dir)
	r := c.Discover(ctx(), "apple", "us", "")
	if len(r.TopPlaylists) != 1 || len(r.TopAlbums) != 0 || r.Error == "" || r.CachedAt != "" {
		t.Fatalf("albums error must not abort, nor be cached: %+v", r)
	}
	if _, err := os.Stat(fp.Join(dir, cacheFile)); err == nil {
		t.Fatal("partial result cached")
	}
	fail = false
	if r := c.Discover(ctx(), "apple", "us", ""); r.Error != "" || len(r.TopAlbums) != 1 || r.CachedAt == "" {
		t.Fatalf("complete result expected: %+v", r)
	}
	// Spotify: one failed playlist search makes it partial
	g := newFake(t)
	g.sp = func(op string, v map[string]any) (int, any) {
		if op == "fetchPlaylist" {
			return 200, map[string]any{"playlistV2": map[string]any{"content": map[string]any{"items": []any{map[string]any{"itemV2": map[string]any{"data": map[string]any{
				"albumOfTrack": map[string]any{"uri": spURI("album", idA), "name": "X"}}}}}}}}
		}
		if v["searchTerm"] == "RapCaviar" {
			return 500, ""
		}
		return 200, map[string]any{"searchV2": map[string]any{}}
	}
	d2 := t.TempDir()
	if r := g.cat(d2).Discover(ctx(), "spotify", "global", ""); len(r.TopAlbums) != 1 || r.Error == "" {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(fp.Join(d2, cacheFile)); err == nil {
		t.Fatal("partial spotify result cached")
	}
}

func TestDiscoverEmptyNotCached(t *testing.T) {
	f := newFake(t)
	f.amp = func(path, q string) (int, any) {
		return 200, map[string]any{"results": map[string]any{"albums": []any{map[string]any{"data": []any{}}}}}
	}
	dir := t.TempDir()
	c := f.cat(dir)
	r := c.Discover(ctx(), "apple", "us", "")
	if r.Error == "" || r.CachedAt != "" || r.TopAlbums == nil {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(fp.Join(dir, cacheFile)); err == nil {
		t.Fatal("empty result cached")
	}
}

func TestCacheStaysBounded(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	big := strings.Repeat("x", 600<<10)
	for i := 0; i < 5; i++ {
		cachePut(dir, fmt.Sprint("k", i), cacheEntry{At: now.Unix() + int64(i), Discover: &DiscoverResult{TopAlbums: []CatalogRow{{Title: big}}}}, now)
	}
	fi, err := os.Stat(fp.Join(dir, cacheFile))
	if err != nil || fi.Size() > cacheMax {
		t.Fatalf("%v %v", fi, err)
	}
	if _, ok := cacheGet(dir, "k4", now); !ok {
		t.Fatal("newest entry dropped")
	}
	if _, ok := cacheGet(dir, "k0", now); ok {
		t.Fatal("oldest entry kept")
	}
}

func TestRegions(t *testing.T) {
	r := Regions()
	if len(r) != 34 || r[0] != (Region{"global", "Global"}) {
		t.Fatalf("%d %+v", len(r), r[0])
	}
	seen := map[string]bool{}
	for _, x := range r {
		if seen[x.Code] || x.Name == "" {
			t.Fatalf("bad region %+v", x)
		}
		seen[x.Code] = true
	}
}

// TestLive runs one real search per source: ANTRA_LIVE=1 go test -run TestLive ./internal/catalog
func TestLive(t *testing.T) {
	if os.Getenv("ANTRA_LIVE") != "1" {
		t.Skip("set ANTRA_LIVE=1")
	}
	c := &Catalog{Spotify: &meta.Spotify{}, Apple: &meta.Apple{}}
	for _, src := range []string{"spotify", "apple"} {
		ar := c.Search(ctx(), "the weeknd", "artist", src)
		if len(ar.Rows) == 0 {
			t.Fatalf("%s artist search: %+v", src, ar)
		}
		d := c.Discography(ctx(), src, ar.Rows[0].ID)
		t.Logf("%s discography %s: %d groups, error %q", src, d.Name, len(d.Groups), d.Error)
		if d.Error != "" || len(d.Groups) == 0 {
			t.Errorf("%s discography: %+v", src, d)
		}
		dc := c.Discover(ctx(), src, "us", "")
		t.Logf("%s discover: %d albums, %d playlists, error %q", src, len(dc.TopAlbums), len(dc.TopPlaylists), dc.Error)
		if dc.Error != "" || len(dc.TopAlbums) == 0 {
			t.Errorf("%s discover: %+v", src, dc)
		}
		r := c.Search(ctx(), "blinding lights", "song", src)
		t.Logf("%s -> source %s, %d rows, note %q", src, r.Source, len(r.Rows), r.Note)
		if len(r.Rows) == 0 || r.Source != src {
			t.Errorf("%s: %+v", src, r)
		}
	}
}
