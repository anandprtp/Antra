package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

type fakeLoader func(links.Link) (meta.Release, error)

func (f fakeLoader) Load(_ context.Context, l links.Link) (meta.Release, error) { return f(l) }

func tr(title, dz string) meta.Track {
	return meta.Track{Title: title, Artist: "A", Artists: []string{"A"}, Album: "Al", AlbumArtist: "A", TrackNumber: 1, DiscNumber: 1,
		DeezerID: dz, ISRC: "USUM7240" + dz + "0", PreviewURL: "https://cdn.example/p.mp3", Year: 2020}
}

// previewRig adds fake loaders and an enrich Deezer that answers 404 to everything.
func previewRig(t *testing.T) *rig {
	r := newRig(t)
	dz := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(dz.Close)
	r.a.dz = &meta.Deezer{HTTP: dz.Client(), Base: dz.URL}
	r.a.loaders = map[links.Service]meta.Loader{
		links.Deezer: fakeLoader(func(l links.Link) (meta.Release, error) {
			return meta.Release{Service: links.Deezer, Kind: l.Kind, Title: "Album " + l.ID, Artist: "A",
				Tracks: []meta.Track{tr("One", "111"), tr("Two", "112"), tr("Three", "113")}}, nil
		}),
		links.Spotify: fakeLoader(func(l links.Link) (meta.Release, error) {
			return meta.Release{Service: links.Spotify, Kind: l.Kind, Title: "Sp " + l.ID, Tracks: []meta.Track{tr("S", "111")}}, nil
		}),
		links.Qobuz: fakeLoader(func(links.Link) (meta.Release, error) { return meta.Release{}, errors.New("qobuz: down") }),
	}
	for _, id := range []string{"111", "112", "113"} {
		r.fk.Stream("deezer", id, flacBody(), "audio/flac")
	}
	return r
}

func TestPreviewTwoLinks(t *testing.T) {
	r := previewRig(t)
	res, err := r.a.PreviewLinks("https://www.deezer.com/album/5 junk https://open.spotify.com/album/4aawyAB9vmqN3uQ7FjRGTy")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Releases) != 2 || res.Releases[0].Title != "Album 5" || res.Releases[1].Service != "spotify" || len(res.Junk) != 1 {
		t.Fatalf("%+v", res)
	}
	rv := res.Releases[0]
	if rv.ID == "" || len(rv.Tracks) != 3 || rv.Tracks[0].RowID == "" || rv.Tracks[0].RowID == rv.Tracks[1].RowID || !rv.Tracks[0].HasISRC {
		t.Fatalf("%+v", rv)
	}
}

func TestPreviewUnsupported(t *testing.T) {
	r := previewRig(t)
	res, err := r.a.PreviewLinks("https://open.spotify.com/collection/tracks\nhttps://www.qobuz.com/us-en/album/x/abc123\nhttps://tidal.com/browse/album/1")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Releases) != 0 || len(res.Errors) != 3 {
		t.Fatalf("%+v", res)
	}
	for _, e := range res.Errors {
		if e.Link == "" || e.Message == "" {
			t.Fatalf("%+v", e)
		}
	}
}

func firstRelease(t *testing.T, r *rig) ReleaseView {
	res, err := r.a.PreviewLinks("https://www.deezer.com/album/5")
	if err != nil || len(res.Releases) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	return res.Releases[0]
}

func TestSelectionUnknownRowsIgnored(t *testing.T) {
	r := previewRig(t)
	r.setLib(t)
	rv := firstRelease(t, r)
	if err := r.a.DownloadSelection(rv.ID, []string{"nope"}); err == nil {
		t.Fatal("unknown rows accepted")
	}
	if err := r.a.DownloadSelection(rv.ID, []string{"nope", rv.Tracks[2].RowID}); err != nil {
		t.Fatal(err)
	}
	s := r.wait(t, "download:summary").(job.Summary)
	if s.Done != 1 {
		t.Fatalf("%+v", s)
	}
	for _, e := range r.rows() {
		if e.RowID != rv.Tracks[2].RowID {
			t.Fatalf("event for %q", e.RowID)
		}
	}
}

func TestSelectionUnknownRelease(t *testing.T) {
	r := previewRig(t)
	r.setLib(t)
	rv := firstRelease(t, r)
	if err := r.a.DownloadSelection("bogus", []string{rv.Tracks[0].RowID}); err == nil {
		t.Fatal("unknown release accepted")
	}
	// a new preview drops the old one
	firstRelease(t, r)
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[0].RowID}); err == nil {
		t.Fatal("dropped release accepted")
	}
}

func (r *rig) rows() []job.RowEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []job.RowEvent
	for _, e := range r.ev {
		if e.name == "download:row" {
			out = append(out, e.data.(job.RowEvent))
		}
	}
	return out
}

func TestDownloadSelectionRunsSelectedOnly(t *testing.T) {
	r := previewRig(t)
	r.setLib(t)
	rv := firstRelease(t, r)
	pick := []string{rv.Tracks[0].RowID, rv.Tracks[2].RowID}
	if err := r.a.DownloadSelection(rv.ID, pick); err != nil {
		t.Fatal(err)
	}
	s := r.wait(t, "download:summary").(job.Summary)
	if s.Done != 2 || s.Failed != 0 {
		t.Fatalf("%+v", s)
	}
	done := map[string]bool{}
	for _, e := range r.rows() {
		if e.RowID == rv.Tracks[1].RowID {
			t.Fatal("unselected row ran")
		}
		if e.State == "done" {
			done[e.RowID] = true
		}
	}
	if !done[pick[0]] || !done[pick[1]] {
		t.Fatal(done)
	}
}

func TestOneJobAtATime(t *testing.T) {
	r := previewRig(t)
	r.setLib(t)
	rv := firstRelease(t, r)
	started := make(chan struct{})
	r.a.fetchTrack = func(ctx context.Context, _ string) (meta.Track, error) {
		close(started)
		<-ctx.Done()
		return meta.Track{}, ctx.Err()
	}
	r.a.DownloadLink("https://www.deezer.com/track/111")
	<-started
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[0].RowID}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("got %v", err)
	}
	r.a.CancelDownload()
	r.wait(t, "download:error")
}
