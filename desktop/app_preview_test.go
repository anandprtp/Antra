package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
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

func TestPreviewTwoLinks(t *testing.T) {
	r := newRig(t)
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
	r := newRig(t)
	res, err := r.a.PreviewLinks("https://open.spotify.com/collection/albums\nhttps://www.qobuz.com/us-en/album/x/abc123\nhttps://tidal.com/browse/album/1")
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
	if m := res.Errors[2].Message; m != "TIDAL links are not available in the free app yet. Paste the same release from another service." {
		t.Fatal(m)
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
	r := newRig(t)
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
	r := newRig(t)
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
	r := newRig(t)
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

// rt answers requests by host.
type rt map[string]func(*http.Request) *http.Response

func (m rt) RoundTrip(q *http.Request) (*http.Response, error) {
	if f := m[q.URL.Host]; f != nil {
		return f(q), nil
	}
	return nil, errors.New("unexpected host " + q.URL.Host)
}

func TestPreviewShortLink(t *testing.T) {
	r := newRig(t)
	r.a.httpc = &http.Client{Transport: rt{"link.deezer.com": func(q *http.Request) *http.Response {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://www.deezer.com/album/77"}}, Body: http.NoBody, Request: q}
	}}}
	res, err := r.a.PreviewLinks("https://link.deezer.com/s/abc")
	if err != nil || len(res.Releases) != 1 || res.Releases[0].Title != "Album 77" {
		t.Fatalf("%+v %v", res, err)
	}
	r.a.httpc = &http.Client{Transport: rt{"link.deezer.com": func(q *http.Request) *http.Response {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://evil.example/album/77"}}, Body: http.NoBody, Request: q}
	}}}
	if res, _ := r.a.PreviewLinks("https://link.deezer.com/s/abc"); len(res.Releases) != 0 || len(res.Errors) != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestPreviewPlaylistFile(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	good := filepath.Join(dir, "mix.csv")
	os.WriteFile(good, []byte("Track Name,Artist Name(s),ISRC\nOne,A,USUM72401110\nTwo,B,USUM72401120\n"), 0o644)
	res, err := r.a.previewFile(good)
	if err != nil || len(res.Releases) != 1 || res.Releases[0].Title != "mix" || len(res.Releases[0].Tracks) != 2 || res.Releases[0].Tracks[0].RowID == "" {
		t.Fatalf("%+v %v", res, err)
	}
	empty := filepath.Join(dir, "empty.csv")
	os.WriteFile(empty, []byte("Track Name,Artist Name(s)\n,A\n"), 0o644)
	res, err = r.a.previewFile(empty)
	if err != nil || len(res.Releases) != 0 || len(res.Errors) != 1 || len(res.Junk) == 0 || !strings.HasPrefix(res.Junk[0], "line ") {
		t.Fatalf("%+v %v", res, err)
	}
	big := filepath.Join(dir, "big.csv")
	os.WriteFile(big, make([]byte, maxPlaylistB+1), 0o644)
	if _, err := r.a.previewFile(big); err == nil || !strings.Contains(err.Error(), "16 MiB") {
		t.Fatal(err)
	}
}

// TestPreviewArtistLinksOpenArtist (C7-R15): a pasted artist link is handed back as an artist route id, not an error.
func TestPreviewArtistLinksOpenArtist(t *testing.T) {
	r := newRig(t)
	res, err := r.a.PreviewLinks("https://open.spotify.com/intl-de/artist/4rOoJ6Egrf8K2IrywzwOMk?si=1\nhttps://music.apple.com/us/artist/drake/271256")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 || len(res.Releases) != 0 {
		t.Fatalf("%+v", res)
	}
	if got := strings.Join(res.Artists, ","); got != "spotify:4rOoJ6Egrf8K2IrywzwOMk,apple:271256" {
		t.Fatalf("artists %q", got)
	}
}
