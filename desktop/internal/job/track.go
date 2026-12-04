// Package job downloads tracks: which source to use, and what to do when one fails.
package job

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var (
	ErrSignedOut = freelane.ErrSignedOut
	ErrNoSource  = errors.New("job: no source could provide this track")
)

// ErrDailyLimit is the free daily cap; Reset is the next UTC midnight.
type ErrDailyLimit struct {
	Reset time.Time
	Err   error
}

func (e *ErrDailyLimit) Error() string {
	return "job: daily limit reached, resets " + e.Reset.Format(time.RFC3339)
}
func (e *ErrDailyLimit) Unwrap() error { return e.Err }

// NoSourceError carries why each source failed; errors.Is(err, ErrNoSource) matches.
type NoSourceError struct{ Reasons []string }

func (e *NoSourceError) Error() string {
	return ErrNoSource.Error() + ": " + strings.Join(e.Reasons, "; ")
}
func (e *NoSourceError) Is(t error) bool { return t == ErrNoSource }

// Placer puts a finished .part into the library (implemented by the library package).
type Placer interface {
	Place(ctx context.Context, t meta.Track, partPath string) (finalPath string, err error)
	PartPath(t meta.Track) (string, error)
	Exists(t meta.Track) (string, bool)
}

type Result struct {
	Path, Source string
	Skipped      bool
	Reasons      []string
}

// sources is the order and quality asked per service; every one is expected to be FLAC.
var sources = []struct{ service, quality string }{{"deezer", "lossless"}, {"tidal", "lossless"}}

var flacMagic = []byte("fLaC")

// pause waits out a held stream slot (a var so tests stay fast).
var pause = func(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

var isrcRe = regexp.MustCompile(`^[A-Z0-9]{12}$`)

func nextMidnightUTC() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day()+1, 0, 0, 0, 0, time.UTC)
}

// DownloadTrack fetches one FLAC track into the library, trying each source in turn.
func DownloadTrack(ctx context.Context, c *freelane.Client, p Placer, t meta.Track, progress func(done, total int64)) (Result, error) {
	if path, ok := p.Exists(t); ok {
		return Result{Path: path, Skipped: true}, nil
	}
	part, err := p.PartPath(t)
	if err != nil {
		return Result{}, err
	}
	var reasons []string
	var ids freelane.IDs
	idsDone := false
	lookup := func() error { // once, and only for a track with an ISRC
		if idsDone {
			return nil
		}
		idsDone = true
		if !isrcRe.MatchString(strings.ToUpper(strings.TrimSpace(t.ISRC))) {
			return freelane.ErrNoISRC
		}
		var err error
		ids, err = c.IDs(ctx, t)
		return err
	}
	for _, s := range sources {
		fail := func(why string) { reasons = append(reasons, s.service+": "+why); os.Remove(part) }
		id := ""
		if s.service == "deezer" {
			id = t.DeezerID
		}
		if id == "" {
			if err := lookup(); err != nil && !errors.Is(err, freelane.ErrNoISRC) {
				if r, fatal := classify(err); fatal {
					return Result{}, r
				}
				fail(err.Error())
				continue
			}
			if s.service == "deezer" {
				id = ids.Deezer
			} else {
				id = ids.Tidal
			}
		}
		if id == "" {
			why := "not available"
			if !idsDone || !isrcRe.MatchString(strings.ToUpper(strings.TrimSpace(t.ISRC))) {
				why = "no ISRC"
			}
			fail(why)
			continue
		}
		first := true
		open := func(ctx context.Context, from int64) (*freelane.Stream, error) {
			st, err := c.OpenStream(ctx, s.service, id, s.quality, from)
			var le *freelane.LimitError
			if first && errors.As(err, &le) && le.Kind == "rate_limited" { // held slot: wait, once
				first = false
				if perr := pause(ctx, min(max(le.RetryAfter, time.Second), 30*time.Second)); perr != nil {
					return nil, perr
				}
				return c.OpenStream(ctx, s.service, id, s.quality, from)
			}
			first = false
			return st, err
		}
		_, err := download.Fetch(ctx, open, part, flacMagic, progress)
		if err == nil {
			final, perr := p.Place(ctx, t, part)
			if perr != nil {
				return Result{}, perr
			}
			return Result{Path: final, Source: s.service, Reasons: reasons}, nil
		}
		if r, fatal := classify(err); fatal {
			if ctx.Err() == nil { // cancel keeps the part for resume; a limit does not
				os.Remove(part)
			}
			return Result{}, r
		}
		switch {
		case errors.Is(err, freelane.ErrNotAvailable):
			fail("not available")
		case errors.Is(err, download.ErrNeedsRemux):
			fail("needs conversion (coming soon)")
		default:
			fail(err.Error())
		}
	}
	return Result{Reasons: reasons}, &NoSourceError{Reasons: reasons}
}

// classify maps errors that end the whole track (not just one source).
func classify(err error) (error, bool) {
	var le *freelane.LimitError
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, freelane.ErrSignedOut):
		return err, true
	case errors.As(err, &le) && le.Kind == "daily_limit":
		return &ErrDailyLimit{Reset: nextMidnightUTC(), Err: err}, true
	}
	return nil, false
}
