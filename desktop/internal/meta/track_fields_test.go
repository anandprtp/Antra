package meta

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

func TestLoadersFillTagFields(t *testing.T) {
	ctx := context.Background()

	t.Run("deezer album", func(t *testing.T) {
		head := readJSON(t, "album.json") // real album head: label, upc, nb_tracks
		// /album/{id} also carries genres.data[].name on the real API
		head["genres"] = map[string]any{"data": []any{map[string]any{"id": 165, "name": "R&B"}}}
		mux := http.NewServeMux()
		mux.HandleFunc("/album/53105092/tracks", pager(t, 57, 25, false))
		mux.HandleFunc("/album/53105092", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, head) })
		r, err := deezerFor(t, mux).Load(ctx, links.Link{Service: links.Deezer, Kind: links.Album, ID: "53105092"})
		if err != nil {
			t.Fatal(err)
		}
		tr := r.Tracks[0]
		if tr.Label != "RCA Records Label" || tr.UPC != "886446902050" || !reflect.DeepEqual(tr.Genres, []string{"R&B"}) ||
			tr.TrackTotal != 57 || tr.DiscTotal != 2 || tr.AlbumID != "53105092" || tr.Kind != "album" {
			t.Fatalf("%+v", tr)
		}
	})

	t.Run("deezer playlist", func(t *testing.T) {
		pl := readJSON(t, "playlist.json")
		mux := http.NewServeMux()
		mux.HandleFunc("/playlist/7", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, pl) })
		r, err := deezerFor(t, mux).Load(ctx, links.Link{Service: links.Deezer, Kind: links.Playlist, ID: "7"})
		if err != nil {
			t.Fatal(err)
		}
		for i, tr := range r.Tracks {
			if tr.Kind != "playlist" || tr.PlaylistName != r.Title || tr.PlaylistOwner != r.Artist || tr.PlaylistPosition != i+1 {
				t.Fatalf("%d: %+v", i, tr)
			}
		}
	})

	t.Run("spotify album", func(t *testing.T) {
		f := newSpFake(t)
		f.query = func(op, hash string, vars map[string]any) (int, any) {
			return 200, albumPage(t, int(vars["offset"].(float64)), 50, 120)
		}
		r, err := f.client().Load(ctx, links.Link{Service: links.Spotify, Kind: links.Album, ID: "1ATL5GLyefJaxhQzSPVrLX"})
		if err != nil {
			t.Fatal(err)
		}
		for i, tr := range r.Tracks {
			if tr.SpotifyID != spID(i+1) || tr.TrackTotal != 120 || tr.DiscTotal != 1 || tr.Kind != "album" {
				t.Fatalf("%d: %+v", i, tr)
			}
		}
	})

	t.Run("apple album", func(t *testing.T) {
		f := newApFake(t)
		f.handler = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/v1/catalog/us/albums/1499378108" {
				return false
			}
			songs := apSongs(t, 1, 2)
			at := songs[0].(map[string]any)["attributes"].(map[string]any)
			at["composerName"], at["genreNames"] = "Abel Tesfaye", []any{"R&B/Soul", "Music"}
			at["audioTraits"], at["iswc"] = []any{"lossless", "atmos"}, "T-123.456.789-0"
			al := apHead(t, songs, "")
			ah := al["attributes"].(map[string]any)
			ah["upc"], ah["recordLabel"], ah["trackCount"] = "00602508", "XO", 14
			writeJSON(w, map[string]any{"data": []any{al}})
			return true
		}
		r, err := f.apple().Load(ctx, apLink(links.Album, "1499378108", "us"))
		if err != nil {
			t.Fatal(err)
		}
		tr := r.Tracks[0]
		if tr.Composer != "Abel Tesfaye" || !reflect.DeepEqual(tr.Genres, []string{"R&B/Soul", "Music"}) ||
			!reflect.DeepEqual(tr.AudioTraits, []string{"lossless", "atmos"}) || tr.ISWC != "T-123.456.789-0" ||
			tr.Label != "XO" || tr.UPC != "00602508" || tr.TrackTotal != 14 || tr.AlbumID != "1499378108" || tr.Kind != "album" {
			t.Fatalf("%+v", tr)
		}
		if r.Tracks[1].Composer != "" {
			t.Fatalf("a field the payload lacks must stay empty: %+v", r.Tracks[1])
		}
	})

	t.Run("tidal playlist and qobuz album", func(t *testing.T) {
		s := &tidalServer{playlistRaw: []any{
			map[string]any{"type": "track", "item": tidalItem(t, 1)},
			map[string]any{"type": "track", "item": tidalItem(t, 2)},
		}}
		r, err := s.loader(t).Load(ctx, links.Link{Service: links.Tidal, Kind: links.Playlist, ID: "36ea71a8-445e-41a4-82ab-6628c581535d"})
		if err != nil {
			t.Fatal(err)
		}
		if tr := r.Tracks[1]; tr.Kind != "playlist" || tr.PlaylistName != "Example Playlist" || tr.PlaylistPosition != 2 {
			t.Fatalf("%+v", tr)
		}
		q, err := (&qobuzServer{}).loader(t).Load(ctx, links.Link{Service: links.Qobuz, Kind: links.Album, ID: "0093624915713"})
		if err != nil {
			t.Fatal(err)
		}
		if tr := q.Tracks[2]; tr.Kind != "album" || tr.AlbumID != "0093624915713" || tr.TrackTotal != 3 || tr.DiscTotal != 1 {
			t.Fatalf("%+v", tr)
		}
	})
}
