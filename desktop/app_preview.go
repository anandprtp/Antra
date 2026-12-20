package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/enrich"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/playlistfile"
	"github.com/anandprtp/Antra/desktop/internal/podcast"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

type TrackView struct {
	RowID, Title, Artist, Album string
	DurationMs                  int
	Explicit                    *bool
	PreviewURL                  string
	HasISRC, Guessed            bool
	Date                        string // release date (a podcast episode's own; the episode picker sorts by it)
}

type ReleaseView struct {
	ID, Service, Kind, Title, Artist, ArtURL, Date string
	Truncated                                      bool
	Note                                           string
	Tracks                                         []TrackView
}

type LinkError struct{ Link, Message string }

type PreviewResult struct {
	Releases  []ReleaseView
	Junk      []string
	Errors    []LinkError
	Cancelled bool     // CancelPreview stopped it; Releases holds what loaded first
	Artists   []string // pasted artist links as artist route ids (service:id); the UI opens the discography picker (C7-R15)
}

// PreviewProgress is the "preview:progress" event: tracks checked so far across the preview.
type PreviewProgress struct{ Done, Total int }

const (
	loadPool     = 4
	maxPlaylistB = 16 << 20
)

func (a *App) loaderFor(s links.Service) meta.Loader {
	a.prevMu.Lock()
	defer a.prevMu.Unlock()
	if a.loaders == nil {
		a.loaders = map[links.Service]meta.Loader{
			links.Deezer: meta.Deezer{}, links.Spotify: &meta.Spotify{}, links.Apple: &meta.Apple{},
			links.Qobuz: meta.Qobuz{Lane: a.qobuzMeta}, links.Amazon: meta.Amazon{}, links.SoundCloud: meta.SoundCloud{}, links.YouTubeMusic: meta.YTMusic{},
			links.Tidal: meta.TidalLane{Fetch: a.tidalMeta}, // through the gateway: no TIDAL token in the free app (C4 ruling)
		}
	}
	return a.loaders[s]
}

// tidalMeta is the TIDAL loader's fetch: the signed-in free lane's /go/v1/free/tidal route.
func (a *App) tidalMeta(ctx context.Context, kind, id string) ([]byte, error) {
	acc, err := a.acct()
	if err != nil {
		return nil, err
	}
	return acc.lane.TidalMeta(ctx, kind, id)
}

// qobuzMeta is the Qobuz loader's fallback when Qobuz's public API refuses: the free lane's /go/v1/free/qobuz route.
func (a *App) qobuzMeta(ctx context.Context, kind, id string) ([]byte, error) {
	acc, err := a.acct()
	if err != nil {
		return nil, err
	}
	return acc.lane.QobuzMeta(ctx, kind, id)
}

// loaderForLink picks the loader by kind first: artist links belong to Search (C7-R15),
// My Library links to the user's own clients; everything else by service.
func (a *App) loaderForLink(l links.Link) (meta.Loader, error) {
	switch l.Kind {
	case links.Artist:
		return nil, errors.New("Open artists in Search")
	case links.Liked, links.LibrarySongs, links.LibraryPlaylist:
		return a.libraryLoader(l)
	}
	return a.loaderFor(l.Service), nil
}

// useSpotifyGuess makes Spotify search the second ISRC guess source: Deezer's search answers [] where Deezer is not
// offered (India), which left YouTube Music songs without an ISRC, album or year (v2 had its mirrors' text search).
func (a *App) useSpotifyGuess() {
	sp, ok := a.loaderFor(links.Spotify).(*meta.Spotify)
	if !ok {
		return
	}
	enrich.SecondGuess = &enrich.Second{Search: sp.SearchTracks, Full: func(ctx context.Context, hit meta.Track) (meta.Track, bool) {
		r, err := sp.Load(ctx, links.Link{Service: links.Spotify, Kind: links.Track, ID: hit.SpotifyID}) // ISRC + album date
		if err != nil || len(r.Tracks) != 1 || r.Tracks[0].ISRC == "" {
			return meta.Track{}, false
		}
		return r.Tracks[0], true
	}}
}

func (a *App) deezer() *meta.Deezer {
	if a.dz != nil {
		return a.dz
	}
	return &meta.Deezer{}
}

// beginPreview cancels a running preview and returns the context of the new one; end
// must be called when it finishes.
func (a *App) beginPreview() (ctx context.Context, end func()) {
	ctx, cancel := context.WithCancel(a.context())
	run := &previewRun{cancel: cancel}
	a.prevMu.Lock()
	if a.prevRun != nil {
		a.prevRun.cancel()
	}
	a.prevRun = run
	a.prevMu.Unlock()
	return ctx, func() {
		cancel()
		a.prevMu.Lock()
		if a.prevRun == run {
			a.prevRun = nil
		}
		a.prevMu.Unlock()
	}
}

type previewRun struct{ cancel context.CancelFunc }

// CancelPreview stops the running preview, if any.
func (a *App) CancelPreview() {
	a.prevMu.Lock()
	defer a.prevMu.Unlock()
	if a.prevRun != nil {
		a.prevRun.cancel()
	}
}

// progressSum adds up the enrich progress of n releases into "preview:progress" events,
// at most one per 100 ms except when a release finishes.
func (a *App) progressSum(n int) func(i int) func(done, total int) {
	var mu sync.Mutex
	done, total := make([]int, n), make([]int, n)
	var last time.Time
	return func(i int) func(int, int) {
		return func(d, t int) {
			mu.Lock()
			done[i], total[i] = d, t
			var p PreviewProgress
			for k := range done {
				p.Done, p.Total = p.Done+done[k], p.Total+total[k]
			}
			send := d == t || time.Since(last) >= 100*time.Millisecond
			if send {
				last = time.Now()
			}
			mu.Unlock()
			if send {
				a.send("preview:progress", p)
			}
		}
	}
}

// loadLink resolves, loads and enriches one link (PF2: RowIDs exist only after Enrich).
func (a *App) loadLink(ctx context.Context, l links.Link, b *enrich.Budget, progress func(done, total int)) (meta.Release, error) {
	if l.Kind == "" {
		c := a.httpc
		if c == nil {
			c = meta.Client()
		}
		r, err := links.Resolve(ctx, c, l)
		if err != nil {
			return meta.Release{}, err
		}
		l = r
	}
	if l.Kind == links.Unsupported || l.Kind == "" {
		if l.Note != "" {
			return meta.Release{}, errors.New(l.Note)
		}
		return meta.Release{}, errors.New("this link is not supported")
	}
	if l.Kind == links.Show || l.Kind == links.Episode { // podcasts (Task 7): own loader, no ISRC enrich
		return podcast.Load(ctx, l, podcastDepsFor(a))
	}
	ld, err := a.loaderForLink(l)
	if err != nil {
		return meta.Release{}, err
	}
	if ld == nil {
		return meta.Release{}, errors.New("this service is not available in the free app")
	}
	r, err := ld.Load(ctx, l)
	if err != nil {
		return meta.Release{}, err
	}
	enrich.Enrich(ctx, a.deezer(), &r, b, progress)
	return r, nil
}

// PreviewLinks loads every link in text. Release data stays in Go; the view gets opaque ids.
func (a *App) PreviewLinks(text string) (PreviewResult, error) {
	all, junk := links.Split(text)
	res := PreviewResult{Junk: junk}
	var ls []links.Link
	for _, l := range all {
		if l.Kind == links.Artist && (l.Service == links.Spotify || l.Service == links.Apple) {
			res.Artists = append(res.Artists, string(l.Service)+":"+l.ID)
			continue
		}
		ls = append(ls, l)
	}
	rels := make([]meta.Release, len(ls))
	errs := make([]error, len(ls))
	var wg sync.WaitGroup
	sem := make(chan struct{}, loadPool)
	ctx, end := a.beginPreview()
	defer end()
	budget := enrich.NewBudget() // one lookup budget for the whole preview
	prog := a.progressSum(len(ls))
	for i, l := range ls {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			errs[i] = ctx.Err()
			continue
		}
		wg.Add(1)
		go func(i int, l links.Link) {
			defer func() { <-sem; wg.Done() }()
			rels[i], errs[i] = a.loadLink(ctx, l, budget, prog(i))
			if rels[i].Link == "" {
				rels[i].Link = l.Raw // History's Open again previews this link (C7-R11)
			}
		}(i, l)
	}
	wg.Wait()
	res.Cancelled = ctx.Err() != nil
	var keep []meta.Release
	for i, l := range ls {
		if errs[i] != nil {
			msg := errs[i].Error()
			if res.Cancelled && errors.Is(errs[i], context.Canceled) {
				msg = "cancelled"
			}
			res.Errors = append(res.Errors, LinkError{Link: l.Raw, Message: msg})
			continue
		}
		keep = append(keep, rels[i])
	}
	res.Releases = a.store(keep)
	return res, nil
}

// PickPlaylistFile opens a playlist file and previews it; an empty result means cancelled.
func (a *App) PickPlaylistFile() (PreviewResult, error) {
	p, err := runtime.OpenFileDialog(a.context(), runtime.OpenDialogOptions{Title: "Choose a playlist file",
		Filters: []runtime.FileFilter{{DisplayName: "Playlists", Pattern: "*.csv;*.m3u;*.m3u8;*.json;*.jspf;*.xspf"}}})
	if err != nil || p == "" {
		return PreviewResult{}, err
	}
	return a.previewFile(p)
}

func (a *App) previewFile(p string) (PreviewResult, error) {
	f, err := os.Open(p)
	if err != nil {
		return PreviewResult{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPlaylistB+1))
	if err != nil {
		return PreviewResult{}, err
	}
	if len(data) > maxPlaylistB {
		return PreviewResult{}, fmt.Errorf("that file is larger than %d MiB", maxPlaylistB>>20)
	}
	name := filepath.Base(p)
	rows, skipped, title, err := playlistfile.ParseTitled(name, data)
	var res PreviewResult
	for _, s := range skipped {
		res.Junk = append(res.Junk, fmt.Sprintf("line %d: %s", s.Line, s.Reason))
	}
	if err != nil || len(rows) == 0 {
		msg := "no tracks found in that file"
		if err != nil {
			msg = err.Error()
		}
		res.Errors = append(res.Errors, LinkError{Link: name, Message: msg})
		return res, nil
	}
	ctx, end := a.beginPreview()
	defer end()
	rel := playlistfile.ToRelease(ctx, a.deezer(), name, rows, a.progressSum(1)(0))
	if title != "" { // the playlist's own name, as v2 used; the file name stays the fallback
		rel.Title = title
	}
	res.Cancelled = ctx.Err() != nil
	res.Releases = a.store([]meta.Release{rel})
	return res, nil
}

// store replaces the previews held in memory with rels and returns their views.
func (a *App) store(rels []meta.Release) []ReleaseView {
	a.prevMu.Lock()
	defer a.prevMu.Unlock()
	a.previews = map[string]*meta.Release{}
	views := []ReleaseView{}
	for i := range rels {
		r := &rels[i]
		var b [12]byte
		_, _ = rand.Read(b[:])
		id := hex.EncodeToString(b[:])
		a.previews[id] = r
		v := ReleaseView{ID: id, Service: string(r.Service), Kind: string(r.Kind), Title: r.Title, Artist: r.Artist,
			ArtURL: r.ArtURL, Date: r.Date, Truncated: r.Truncated, Note: r.Note, Tracks: []TrackView{}}
		for _, t := range r.Tracks {
			v.Tracks = append(v.Tracks, TrackView{RowID: t.RowID, Title: t.Title, Artist: t.Artist, Album: t.Album,
				DurationMs: t.DurationMs, Explicit: t.Explicit, PreviewURL: t.PreviewURL, HasISRC: t.ISRC != "", Guessed: t.ISRCGuessed, Date: t.ReleaseDate})
		}
		views = append(views, v)
	}
	return views
}

// ErrNoLibrary is the error DownloadSelection answers when no music folder is set or it is gone; the UI matches it
// exactly and offers the folder picker (I4).
const ErrNoLibrary = "no_library"

// DownloadSelection downloads the chosen rows of a previewed release, in release order.
// Row ids not in the release are ignored; none valid is refused.
func (a *App) DownloadSelection(releaseID string, rowIDs []string) error {
	a.prevMu.Lock()
	r := a.previews[releaseID]
	var tracks []meta.Track
	complete := false
	if r != nil {
		want := map[string]bool{}
		for _, id := range rowIDs {
			want[id] = true
		}
		for _, t := range r.Tracks {
			if want[t.RowID] {
				tracks = append(tracks, t)
			}
		}
		complete = len(tracks) == len(r.Tracks) && !r.Truncated // the whole release: playlist prune/renumber may run
	}
	a.prevMu.Unlock()
	if r == nil {
		return errors.New("that preview is gone. Preview the link again")
	}
	if len(tracks) == 0 {
		return errors.New("no tracks selected")
	}
	lib := a.Library()
	if fi, err := os.Stat(lib); lib == "" || err != nil || !fi.IsDir() {
		return errors.New(ErrNoLibrary)
	}
	q, err := a.queue()
	if err != nil {
		return err
	}
	st, err := json.Marshal(a.Settings()) // the job keeps this value; later changes apply to the next job
	if err != nil {
		return err
	}
	_, err = q.AddJob(queue.NewJob{Name: r.Title, Art: r.ArtURL, Kind: string(r.Kind), Link: r.Link, Tracks: tracks, Complete: complete, Settings: st})
	return err
}
