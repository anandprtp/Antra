// Package enrich fills what a loader left out: ISRC (guessed, flagged),
// release date, preview URL and a row id per track.
package enrich

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/anandprtp/Antra/desktop/internal/match"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	poolSize    = 8
	maxLookups  = 5000
	minScore    = 0.82
	maxDeltaSec = 5
)

// guessCandidate decides whether a Deezer hit is the wanted recording
// (C4-R3): the score (which caps any mix/version mismatch at 0.40) must reach
// 0.82 and both durations must be known and within 5 s.
func guessCandidate(t, c meta.Track) bool {
	if t.DurationMs <= 0 || c.DurationMs <= 0 {
		return false
	}
	if d := t.DurationMs - c.DurationMs; d > maxDeltaSec*1000 || d < -maxDeltaSec*1000 {
		return false
	}
	title := c.Title
	if v := strings.TrimSpace(c.Version); v != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(v)) {
		title += " (" + v + ")"
	}
	return match.Score(t, match.Candidate{Title: title, Artists: c.Artists, DurationMs: c.DurationMs}) >= minScore
}

// GuessISRC searches Deezer for t and returns the ISRC of the best hit that
// passes guessCandidate. It costs one search plus one track read.
func GuessISRC(ctx context.Context, d *meta.Deezer, t meta.Track) (string, bool) {
	tr, ok := guess(ctx, d, t, nil)
	return tr.ISRC, ok && tr.ISRC != ""
}

func guess(ctx context.Context, d *meta.Deezer, t meta.Track, spend func() bool) (meta.Track, bool) {
	if spend != nil && !spend() {
		return meta.Track{}, false
	}
	hits, err := d.SearchTracks(ctx, strings.TrimSpace(t.Artist+" "+t.Title))
	if err != nil {
		return meta.Track{}, false
	}
	best, bestD := -1, 1<<30
	for i, h := range hits {
		if !guessCandidate(t, h) {
			continue
		}
		dd := t.DurationMs - h.DurationMs
		if dd < 0 {
			dd = -dd
		}
		if dd < bestD {
			best, bestD = i, dd
		}
	}
	if best < 0 {
		return meta.Track{}, false
	}
	if spend != nil && !spend() {
		return meta.Track{}, false
	}
	full, err := d.TrackByRef(ctx, hits[best].DeezerID) // search hits lack the ISRC
	if err != nil || full.ISRC == "" {
		return meta.Track{}, false
	}
	return full, true
}

// Enrich fills r in place. Existing ISRCs, dates, previews and row ids are
// never replaced.
func Enrich(ctx context.Context, d *meta.Deezer, r *meta.Release, progress func(done, total int)) {
	stampRowIDs(r)
	var used atomic.Int64
	spend := func() bool { return used.Add(1) <= maxLookups }
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
		sem  = make(chan struct{}, poolSize)
	)
	total := len(r.Tracks)
	for i := range r.Tracks {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(t *meta.Track) {
			defer func() { <-sem; wg.Done() }()
			enrichTrack(ctx, d, t, spend)
			if progress != nil {
				mu.Lock()
				done++
				progress(done, total)
				mu.Unlock()
			}
		}(&r.Tracks[i])
	}
	wg.Wait()
}

func enrichTrack(ctx context.Context, d *meta.Deezer, t *meta.Track, spend func() bool) {
	if t.ISRC != "" && t.PreviewURL != "" && (t.Year > 0 || t.ReleaseDate != "") {
		return
	}
	var src meta.Track
	var ok bool
	switch {
	case t.ISRC != "" && spend():
		src, ok = readRef(ctx, d, "isrc:"+t.ISRC)
	case t.ISRC == "" && t.DeezerID != "" && spend():
		src, ok = readRef(ctx, d, t.DeezerID)
	}
	if t.ISRC == "" && !ok {
		if g, gok := guess(ctx, d, *t, spend); gok {
			src, ok = g, true
			t.ISRC, t.ISRCGuessed = g.ISRC, true
		}
	} else if t.ISRC == "" && ok && src.ISRC != "" {
		t.ISRC = src.ISRC // read by Deezer id: the source's own ISRC, not a guess
	}
	if !ok {
		return
	}
	if t.PreviewURL == "" {
		t.PreviewURL = src.PreviewURL
	}
	if t.ReleaseDate == "" && t.Year == 0 {
		t.ReleaseDate, t.Year = src.ReleaseDate, src.Year
	}
	if t.Year == 0 && len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
}

func readRef(ctx context.Context, d *meta.Deezer, ref string) (meta.Track, bool) {
	tr, err := d.TrackByRef(ctx, ref)
	return tr, err == nil
}

func stampRowIDs(r *meta.Release) {
	seen := map[string]bool{}
	for i := range r.Tracks {
		if id := r.Tracks[i].RowID; id != "" {
			seen[id] = true
		}
	}
	for i := range r.Tracks {
		if r.Tracks[i].RowID != "" {
			continue
		}
		for {
			var b [3]byte
			_, _ = rand.Read(b[:])
			id := fmt.Sprintf("r%d-%s", i, hex.EncodeToString(b[:]))
			if !seen[id] {
				seen[id], r.Tracks[i].RowID = true, id
				break
			}
		}
	}
}
