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
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

const ytAlbumList = "OLAK5uy_k47QV7r7DblltHRB-1yRp-ZyrKYN4gkt0"

func ytFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/ytmusic/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type ytServer struct {
	mu     sync.Mutex
	bodies []map[string]any
	hdrs   []http.Header
	paths  []string
	custom func(w http.ResponseWriter, body map[string]any) bool
}

func (s *ytServer) loader(t *testing.T) YTMusic {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		s.hdrs = append(s.hdrs, r.Header.Clone())
		s.paths = append(s.paths, r.URL.Path)
		s.mu.Unlock()
		if s.custom != nil && s.custom(w, body) {
			return
		}
		switch {
		case r.URL.Path == "/youtubei/v1/next":
			w.Write(ytFile(t, "next.json"))
		case body["continuation"] == "TOKEN-PAGE-2":
			w.Write(ytFile(t, "playlist_p2.json"))
		case body["browseId"] == "VL"+ytAlbumList:
			w.Write(ytFile(t, "album.json"))
		case body["browseId"] == "VLPLrEnWoR732-BHrPp_Pm8_VleD68f9s14-":
			w.Write(ytFile(t, "playlist_p1.json"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return YTMusic{Base: srv.URL + "/youtubei/v1"}
}

func ytLink(kind links.Kind, id string) links.Link {
	return links.Link{Service: links.YouTubeMusic, Kind: kind, ID: id}
}

func TestYTMusicAlbumList(t *testing.T) {
	s := &ytServer{}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Album, ytAlbumList))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Random Access Memories (Drumless Edition)" || r.Artist != "Daft Punk" || len(r.Tracks) != 4 || r.Truncated {
		t.Fatalf("release = %+v (%d tracks)", r, len(r.Tracks))
	}
	t0 := r.Tracks[0]
	if t0.Title != "Give Life Back to Music (Drumless Edition)" || t0.Artist != "Daft Punk" || t0.YouTubeID != "asPohQE-tB4" || t0.DurationMs != 276000 ||
		t0.Album != r.Title || t0.AlbumArtist != "Daft Punk" || t0.Source != "youtubemusic" || t0.ISRC != "" {
		t.Fatalf("track 1 = %+v", t0)
	}
	if !strings.HasPrefix(t0.ArtURL, "https://") || !strings.Contains(t0.ArtURL, "w544-h544") || r.ArtURL != t0.ArtURL {
		t.Fatalf("art = %q / %q", t0.ArtURL, r.ArtURL)
	}
	for i, tr := range r.Tracks {
		if tr.YouTubeID == "" || tr.TrackNumber != i+1 || tr.DurationMs <= 0 {
			t.Errorf("track %d = %+v", i, tr)
		}
	}
	if r.Tracks[1].Explicit == nil || !*r.Tracks[1].Explicit || r.Tracks[0].Explicit != nil {
		t.Fatalf("explicit = %v / %v; a badge means explicit, no badge means unknown", r.Tracks[1].Explicit, r.Tracks[0].Explicit)
	}
	// the request: WEB_REMIX browse of the playlist form of the list id, a browser UA and Origin
	body := s.bodies[0]
	cl := body["context"].(map[string]any)["client"].(map[string]any)
	if cl["clientName"] != "WEB_REMIX" || body["browseId"] != "VL"+ytAlbumList || s.paths[0] != "/youtubei/v1/browse" {
		t.Fatalf("request = %v %s", body, s.paths[0])
	}
	if s.hdrs[0].Get("Origin") != "https://music.youtube.com" || !strings.Contains(s.hdrs[0].Get("User-Agent"), "Mozilla") {
		t.Fatalf("headers = %v", s.hdrs[0])
	}
}

func TestYTMusicPlaylistFollowsContinuation(t *testing.T) {
	s := &ytServer{}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Playlist, "PLrEnWoR732-BHrPp_Pm8_VleD68f9s14-"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Popular Right Now" || len(r.Tracks) != 5 || r.Truncated {
		t.Fatalf("release = %q %d tracks truncated=%v note=%q", r.Title, len(r.Tracks), r.Truncated, r.Note)
	}
	seen := map[string]bool{}
	for i, tr := range r.Tracks {
		if seen[tr.YouTubeID] || tr.TrackNumber != i+1 {
			t.Fatalf("track %d = %+v", i, tr)
		}
		seen[tr.YouTubeID] = true
	}
	if r.Tracks[0].Title != "BACKR00MS (feat. Travis Scott)" || r.Tracks[0].Artist != "Playboi Carti" || r.Tracks[0].DurationMs != 161000 {
		t.Fatalf("track 1 = %+v", r.Tracks[0])
	}
	if len(s.bodies) != 2 || s.bodies[1]["continuation"] != "TOKEN-PAGE-2" {
		t.Fatalf("requests = %v", s.bodies)
	}
}

func TestYTMusicContinuationFailureKeepsFirstPage(t *testing.T) {
	s := &ytServer{custom: func(w http.ResponseWriter, body map[string]any) bool {
		if body["continuation"] != nil {
			w.WriteHeader(500)
			return true
		}
		return false
	}}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Playlist, "PLrEnWoR732-BHrPp_Pm8_VleD68f9s14-"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 3 || !r.Truncated || r.Note == "" {
		t.Fatalf("tracks=%d truncated=%v note=%q", len(r.Tracks), r.Truncated, r.Note)
	}
}

func TestYTMusicContinuationLoopStops(t *testing.T) {
	ytP1 := ytFile(t, "playlist_p1.json")
	// the server keeps handing back the same page and the same token
	s := &ytServer{custom: func(w http.ResponseWriter, body map[string]any) bool {
		if body["continuation"] != nil {
			w.Write(ytP1)
			return true
		}
		return false
	}}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Playlist, "PLrEnWoR732-BHrPp_Pm8_VleD68f9s14-"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 3 || len(s.bodies) > 3 {
		t.Fatalf("tracks=%d requests=%d: a repeated first item must end the walk", len(r.Tracks), len(s.bodies))
	}
}

func TestYTMusicPageCap(t *testing.T) {
	n := 0
	s := &ytServer{custom: func(w http.ResponseWriter, body map[string]any) bool {
		n++
		item := fmt.Sprintf(`{"musicResponsiveListItemRenderer":{"flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"S%d"}]}}},{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"A"}]}}}],"playlistItemData":{"videoId":"v%d"}}}`, n, n)
		cont := fmt.Sprintf(`{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"t%d"}}}}`, n)
		if body["continuation"] != nil {
			fmt.Fprintf(w, `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[%s,%s]}}]}`, item, cont)
			return true
		}
		fmt.Fprintf(w, `{"contents":{"twoColumnBrowseResultsRenderer":{"secondaryContents":{"sectionListRenderer":{"contents":[{"musicPlaylistShelfRenderer":{"contents":[%s,%s]}}]}}}}}`, item, cont)
		return true
	}}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Playlist, "PLendless"))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || !strings.Contains(r.Note, "200") || len(s.bodies) > 200 {
		t.Fatalf("truncated=%v note=%q requests=%d", r.Truncated, r.Note, len(s.bodies))
	}
}

func TestYTMusicTrackByNext(t *testing.T) {
	s := &ytServer{}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Track, "asPohQE-tB4"))
	if err != nil || len(r.Tracks) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	tr := r.Tracks[0]
	if tr.YouTubeID != "asPohQE-tB4" || tr.Title != "Give Life Back to Music (Drumless Edition)" || tr.Artist != "Daft Punk" ||
		tr.Album != "Random Access Memories (Drumless Edition)" || tr.DurationMs != 276000 || tr.Year != 2023 || !strings.HasPrefix(tr.ArtURL, "https://") {
		t.Fatalf("track = %+v", tr)
	}
	if s.paths[0] != "/youtubei/v1/next" || s.bodies[0]["videoId"] != "asPohQE-tB4" {
		t.Fatalf("request = %s %v", s.paths[0], s.bodies[0])
	}
	// a different video answered first in the queue is not the asked track
	if _, err := s.loader(t).Load(context.Background(), ytLink(links.Track, "zzzzzzzzzzz")); err == nil {
		t.Fatal("the answer for another video must not load as the asked one")
	}
}

func TestYTMusicNothingInAnswer(t *testing.T) {
	s := &ytServer{custom: func(w http.ResponseWriter, body map[string]any) bool { w.Write([]byte(`{}`)); return true }}
	if r, err := s.loader(t).Load(context.Background(), ytLink(links.Album, ytAlbumList)); err == nil || len(r.Tracks) != 0 {
		t.Fatalf("empty answer = %+v, %v; want an error", r, err)
	}
}

func TestYTMusicArtistRunWithoutText(t *testing.T) {
	s := &ytServer{custom: func(w http.ResponseWriter, body map[string]any) bool {
		fmt.Fprint(w, `{"contents":{"twoColumnBrowseResultsRenderer":{"secondaryContents":{"sectionListRenderer":{"contents":[{"musicPlaylistShelfRenderer":{"contents":[{"musicResponsiveListItemRenderer":{"flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Song"}]}}},{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"navigationEndpoint":{"browseEndpoint":{"browseEndpointContextSupportedConfigs":{"browseEndpointContextMusicConfig":{"pageType":"MUSIC_PAGE_TYPE_ARTIST"}}}}}]}}}],"playlistItemData":{"videoId":"v1"}}}]}}]}}}}}`)
		return true
	}}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Playlist, "PLx"))
	if err != nil || len(r.Tracks) != 1 || r.Tracks[0].Title != "Song" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestYTMusicPlaylistHeaderArt(t *testing.T) {
	s := &ytServer{}
	r, err := s.loader(t).Load(context.Background(), ytLink(links.Playlist, "PLrEnWoR732-BHrPp_Pm8_VleD68f9s14-"))
	if err != nil || !strings.HasPrefix(r.ArtURL, "https://") {
		t.Fatalf("%v art=%q", err, r.ArtURL)
	}
}
