// Package job downloads tracks: which source to use, and what to do when one fails.
package job

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/media"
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
	Place(ctx context.Context, t meta.Track, partPath, ext string) (finalPath string, err error)
	PartPath(t meta.Track, ext string) (string, error)
	Exists(t meta.Track, ext string) (string, bool)
	Tidy(t meta.Track)
}

type Result struct {
	Path, Source string
	Skipped      bool
	Reasons      []string // short, user-facing
	Debug        []string // raw errors
}

// sources is the order and quality asked per service; every one is expected to be FLAC.
var sources = []struct{ service, quality string }{{"deezer", "lossless"}, {"tidal", "lossless"}}

func onlyFLAC(k media.Kind) bool { return k == media.FLAC }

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

// openStream is c.OpenStream; a var so tests can inject transport failures.
var openStream = func(ctx context.Context, c *freelane.Client, service, id, quality string, from int64) (*freelane.Stream, error) {
	return c.OpenStream(ctx, service, id, quality, from)
}

// short turns an error into a fixed user-facing phrase.
func short(err error) string {
	var le *freelane.LimitError
	var ne net.Error
	switch {
	case errors.Is(err, freelane.ErrNotAvailable):
		return "not available"
	case errors.Is(err, download.ErrWrongBody):
		return "needs conversion (coming soon)"
	case errors.Is(err, freelane.ErrNoISRC):
		return "no ISRC"
	case errors.Is(err, freelane.ErrUnavailable) && !errors.Is(err, context.DeadlineExceeded):
		return "temporarily unavailable"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return "timed out"
	case errors.As(err, &le) && le.Kind == "rate_limited":
		return "rate limited"
	case errors.Is(err, download.ErrShort):
		return "download interrupted"
	}
	return "failed"
}

// claim makes sure a .part is only ever resumed by the source that wrote it: a marker file
// "<part>.src" holds service:id. A part without a matching marker is deleted.
func claim(part, key string) {
	got, err := os.ReadFile(part + ".src")
	if _, serr := os.Stat(part); serr == nil && (err != nil || string(got) != key) {
		os.Remove(part)
	}
	os.WriteFile(part+".src", []byte(key), 0o600)
}

func rmPart(part string) { os.Remove(part); os.Remove(part + ".src") }

// DownloadTrack fetches one FLAC track into the library, trying each source in turn.
func DownloadTrack(ctx context.Context, c *freelane.Client, p Placer, t meta.Track, progress func(done, total int64)) (res Result, err error) {
	if path, ok := p.Exists(t, ".flac"); ok {
		return Result{Path: path, Skipped: true}, nil
	}
	part, err := p.PartPath(t, ".flac")
	if err != nil {
		return Result{}, err
	}
	defer func() { // a failed track leaves no empty folders; a kept .part keeps its folder
		if err != nil {
			if _, serr := os.Stat(part); os.IsNotExist(serr) {
				p.Tidy(t)
			}
		}
	}()
	var reasons, debug []string
	var ids freelane.IDs
	var idsErr error
	idsDone := false
	lookup := func() error { // once, and only for a track with an ISRC
		if idsDone {
			return idsErr
		}
		idsDone = true
		if !isrcRe.MatchString(strings.ToUpper(strings.TrimSpace(t.ISRC))) {
			idsErr = freelane.ErrNoISRC
			return idsErr
		}
		ids, idsErr = c.IDs(ctx, t, false)
		return idsErr
	}
	for _, s := range sources {
		fail := func(err error, why string) {
			reasons = append(reasons, s.service+": "+why)
			debug = append(debug, s.service+": "+err.Error())
			rmPart(part)
		}
		id := ""
		if s.service == "deezer" {
			id = t.DeezerID
		}
		if id == "" {
			if err := lookup(); err != nil && !errors.Is(err, freelane.ErrNoISRC) {
				if r, fatal := classify(ctx, err); fatal {
					return Result{}, r
				}
				fail(err, "id lookup failed ("+short(err)+")")
				continue
			}
			if s.service == "deezer" {
				id = ids.Deezer
			} else {
				id = ids.Tidal
			}
		}
		if id == "" {
			e := freelane.ErrNotAvailable
			if !isrcRe.MatchString(strings.ToUpper(strings.TrimSpace(t.ISRC))) {
				e = freelane.ErrNoISRC
			}
			fail(e, short(e))
			continue
		}
		claim(part, s.service+":"+id)
		first := true
		open := func(ctx context.Context, from int64) (*freelane.Stream, error) {
			st, err := openStream(ctx, c, s.service, id, s.quality, from)
			var le *freelane.LimitError
			if first && errors.As(err, &le) && le.Kind == "rate_limited" { // held slot: wait, once
				first = false
				if perr := pause(ctx, min(max(le.RetryAfter, time.Second), 30*time.Second)); perr != nil {
					return nil, perr
				}
				return openStream(ctx, c, s.service, id, s.quality, from)
			}
			first = false
			return st, err
		}
		_, err := download.Fetch(ctx, open, part, onlyFLAC, progress)
		if err == nil {
			final, perr := p.Place(ctx, t, part, ".flac")
			if perr != nil && final == "" {
				return Result{}, perr
			}
			if perr != nil { // published, only the leftover .part could not be removed
				log.Printf("job: placed %s but could not remove %s: %v", final, part, perr)
			}
			os.Remove(part + ".src")
			return Result{Path: final, Source: s.service, Reasons: reasons, Debug: debug}, nil
		}
		if r, fatal := classify(ctx, err); fatal {
			if ctx.Err() == nil && !errors.Is(r, ErrSignedOut) { // cancel and sign-out keep the part for resume; a limit does not
				rmPart(part)
			}
			return Result{}, r
		}
		fail(err, short(err))
	}
	return Result{Reasons: reasons, Debug: debug}, &NoSourceError{Reasons: reasons}
}

// classify maps errors that end the whole track (not just one source).
// A cancel/deadline is fatal only when the caller's own context ended; a transport timeout is not.
func classify(ctx context.Context, err error) (error, bool) {
	var le *freelane.LimitError
	switch {
	case ctx.Err() != nil:
		return ctx.Err(), true
	case errors.Is(err, freelane.ErrSignedOut):
		return err, true
	case errors.As(err, &le) && le.Kind == "daily_limit":
		return &ErrDailyLimit{Reset: nextMidnightUTC(), Err: err}, true
	}
	return nil, false
}
