package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestSearchCatalogBinding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"results":[{"trackId":1,"trackName":"S","artistName":"A","trackViewUrl":"https://music.apple.com/us/album/x/2?i=1"}]}`))
	}))
	defer srv.Close()
	st, err := newAccountState("http://127.0.0.1:1", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{acc: st, loaders: map[links.Service]meta.Loader{
		links.Spotify: &meta.Spotify{}, links.Apple: &meta.Apple{HTTP: srv.Client(), ITunes: srv.URL}}}
	r := a.SearchCatalog("s", "song", "apple")
	if r.Source != "apple" || len(r.Rows) != 1 || r.Rows[0].URL != "https://music.apple.com/us/album/x/2?i=1" {
		t.Fatalf("%+v", r)
	}
	if got := a.DiscoverRegions(); len(got) != 34 || got[0].Code != "global" {
		t.Fatalf("%v", got)
	}
	if g := a.DiscoverGenres("spotify", "us"); len(g) != 0 {
		t.Fatalf("%v", g)
	}
}
