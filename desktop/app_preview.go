package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/enrich"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/playlistfile"
)

type TrackView struct {
	RowID, Title, Artist, Album string
	DurationMs                  int
	Explicit                    *bool
	PreviewURL                  string
	HasISRC, Guessed            bool
}

type ReleaseView struct {
	ID, Service, Kind, Title, Artist, ArtURL, Date string
	Truncated                                      bool
	Note                                           string
	Tracks                                         []TrackView
}

type LinkError struct{ Link, Message string }

type PreviewResult struct {
	Releases []ReleaseView
	Junk     []string
	Errors   []LinkError
}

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
			links.Qobuz: meta.Qobuz{}, links.Amazon: meta.Amazon{}, links.SoundCloud: meta.SoundCloud{}, links.YouTubeMusic: meta.YTMusic{},
		}
	}
	return a.loaders[s]
}

func (a *App) deezer() *meta.Deezer {
	if a.dz != nil {
		return a.dz
	}
	return &meta.Deezer{}
}

// loadLink resolves, loads and enriches one link (PF2: RowIDs exist only after Enrich).
func (a *App) loadLink(ctx context.Context, l links.Link) (meta.Release, error) {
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
	if l.Service == links.Tidal { // no public token in the free app (C4 ruling)
		return meta.Release{}, errors.New("TIDAL links are not available in the free app yet. Paste the same release from another service.")
	}
	ld := a.loaderFor(l.Service)
	if ld == nil {
		return meta.Release{}, errors.New("this service is not available in the free app")
	}
	r, err := ld.Load(ctx, l)
	if err != nil {
		return meta.Release{}, err
	}
	enrich.Enrich(ctx, a.deezer(), &r, nil)
	return r, nil
}

// PreviewLinks loads every link in text. Release data stays in Go; the view gets opaque ids.
func (a *App) PreviewLinks(text string) (PreviewResult, error) {
	ls, junk := links.Split(text)
	res := PreviewResult{Junk: junk}
	rels := make([]meta.Release, len(ls))
	errs := make([]error, len(ls))
	var wg sync.WaitGroup
	sem := make(chan struct{}, loadPool)
	ctx := a.context()
	for i, l := range ls {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, l links.Link) {
			defer func() { <-sem; wg.Done() }()
			rels[i], errs[i] = a.loadLink(ctx, l)
		}(i, l)
	}
	wg.Wait()
	var keep []meta.Release
	for i, l := range ls {
		if errs[i] != nil {
			res.Errors = append(res.Errors, LinkError{Link: l.Raw, Message: errs[i].Error()})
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
	rows, skipped, err := playlistfile.Parse(name, data)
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
	res.Releases = a.store([]meta.Release{playlistfile.ToRelease(a.context(), a.deezer(), name, rows)})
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
				DurationMs: t.DurationMs, Explicit: t.Explicit, PreviewURL: t.PreviewURL, HasISRC: t.ISRC != "", Guessed: t.ISRCGuessed})
		}
		views = append(views, v)
	}
	return views
}

// DownloadSelection downloads the chosen rows of a previewed release, in release order.
// Row ids not in the release are ignored; none valid is refused.
func (a *App) DownloadSelection(releaseID string, rowIDs []string) error {
	a.prevMu.Lock()
	r := a.previews[releaseID]
	var tracks []meta.Track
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
		return errors.New("choose an existing music folder first")
	}
	s, err := a.acct()
	if err != nil {
		return err
	}
	ctx, release, err := a.claim()
	if err != nil {
		return err
	}
	go func() {
		defer release()
		cfg, _ := a.jobConfig()
		var last time.Time
		sum := job.DownloadRelease(ctx, s.lane, library.New(lib), tracks, cfg, func(e job.RowEvent) {
			if e.Total > 0 && e.Done < e.Total { // progress tick: at most one per 100 ms; state changes always go out
				if time.Since(last) < 100*time.Millisecond {
					return
				}
				last = time.Now()
			}
			a.send("download:row", e)
		})
		release()
		a.send("download:summary", sum)
	}()
	return nil
}
