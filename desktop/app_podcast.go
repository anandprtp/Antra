package main

import (
	"context"
	"errors"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/podcast"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

var (
	anonSpotifyOnce sync.Once
	anonSpotify     *meta.Spotify // shared anonymous instance: its token and healed hashes are reused
)

// podcastDepsFor builds the podcast clients: the anonymous Spotify and, when an sp_dc is
// connected, a user instance. A var so tests use fakes.
var podcastDepsFor = func(a *App) podcast.Deps {
	anonSpotifyOnce.Do(func() { anonSpotify = &meta.Spotify{} })
	return podcast.Deps{Spotify: anonSpotify, User: a.userSpotify()} // the shared My Library store and user instance
}

// runPodcasts downloads a podcast job: no gateway, no daily budget, no job slot (DESIGN §12).
func (a *App) runPodcasts(ctx context.Context, w queue.Work, st Settings, qev func(job.RowEvent)) job.Summary {
	d := podcastDepsFor(a)
	ff, _ := ffmpeg.Find()
	ev := func(e job.RowEvent) { qev(e); a.testEvent("download:row", e) }
	var sum job.Summary
	for _, t := range w.Tracks {
		ev(job.RowEvent{RowID: t.RowID, State: "waiting"})
	}
	for _, t := range w.Tracks {
		if ctx.Err() != nil {
			sum.Cancelled = true
			sum.Failed++
			ev(job.RowEvent{RowID: t.RowID, State: "failed", Kind: "cancelled", Err: "cancelled"})
			continue
		}
		ev(job.RowEvent{RowID: t.RowID, State: "downloading"})
		p, err := podcast.Download(ctx, ff, t, st.Library, st.prefs(), d)
		res := &job.Result{Path: p, Source: "podcast"}
		switch {
		case errors.Is(err, podcast.ErrExists):
			res.Skipped = true
			sum.Skipped++
			ev(job.RowEvent{RowID: t.RowID, State: "skipped", Result: res})
		case err == nil:
			sum.Done++
			ev(job.RowEvent{RowID: t.RowID, State: "done", Result: res})
		default:
			kind := podcastFailKind(err)
			if ctx.Err() != nil {
				kind, sum.Cancelled = "cancelled", true
			}
			sum.Failed++
			ev(job.RowEvent{RowID: t.RowID, State: "failed", Kind: kind, Err: err.Error()})
		}
	}
	return sum
}

// podcastFailKind names the two podcast failures the user can act on; the UI has fixed copy for each.
func podcastFailKind(err error) string {
	switch {
	case errors.Is(err, podcast.ErrNeedsSpotify):
		return "needs_spotify"
	case errors.Is(err, podcast.ErrTooLarge):
		return "too_large"
	}
	return "other"
}
