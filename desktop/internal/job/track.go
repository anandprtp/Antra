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

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/match"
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

// Config is what the user asked for. FFmpeg "" means not found; Direct maps a direct source name to it.
type Config struct {
	Format                          format.Format
	PreferExplicit, Strict, Allow16 bool
	FFmpeg                          string
	Direct                          map[string]direct.Source
}

type Result struct {
	Path, Source string
	Format       string // e.g. "FLAC 24-bit/96kHz", "MP3 128kbps"
	Skipped      bool
	DailyLimit   bool     // the gateway answered daily_limit; the file came from a direct source
	Reasons      []string // short, user-facing, one per step: "<service>[:<quality>]: <why>"
	Debug        []string // raw errors
}

// acceptFor says which sniffed bodies a job may keep fetching: lossless jobs FLAC or MP4 (the
// codec inside is checked after), lossy jobs any audio.
func acceptFor(f format.Format) func(media.Kind) bool {
	if f.Lossless() {
		return func(k media.Kind) bool { return k == media.FLAC || k == media.MP4 }
	}
	return func(k media.Kind) bool { return k != media.Unknown }
}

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
	var wb *download.WrongBodyError
	switch {
	case errors.Is(err, freelane.ErrNotAvailable):
		return "not available"
	case errors.As(err, &wb):
		if wb.Kind == media.Unknown {
			return "not audio"
		}
		return "lossy, refused"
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
// "<part>.src" holds service:quality:id. A part without a matching marker is deleted.
func claim(part, key string) {
	got, err := os.ReadFile(part + ".src")
	if _, serr := os.Stat(part); serr == nil && (err != nil || string(got) != key) {
		os.Remove(part)
	}
	os.WriteFile(part+".src", []byte(key), 0o600)
}

// rmPart removes a part and everything that hangs off it (marker, conversion output).
func rmPart(part string) {
	for _, p := range []string{part, part + ".src", part + ".out", part + ".out.tmp"} {
		os.Remove(p)
	}
}

const needsFF = "needs FFmpeg (not found)"

// needsFFmpeg says a step cannot work without FFmpeg: every step of a non-FLAC target, and the
// steps that always serve MP4 (tidal hires, amazon, apple) for a FLAC target.
func needsFFmpeg(f format.Format, s format.Step) bool {
	if f.Ext() != ".flac" {
		return true
	}
	return s.Service == "amazon" || s.Service == "apple" || (s.Service == "tidal" && s.Quality == "hires")
}

// gatewayID picks the id a gateway service streams by from the ids answer.
func gatewayID(service string, ids freelane.IDs) string {
	return map[string]string{"deezer": ids.Deezer, "tidal": ids.Tidal, "amazon": ids.ASIN, "apple": ids.Apple}[service]
}

// DownloadTrack walks the format's source ladder until one step gives a file it can place.
func DownloadTrack(ctx context.Context, c *freelane.Client, p Placer, t meta.Track, cfg Config, progress func(done, total int64)) (res Result, err error) {
	ext := cfg.Format.Ext()
	if path, ok := p.Exists(t, ext); ok {
		if part, err := p.PartPath(t, ext); err == nil {
			rmPart(part) // leftovers of an earlier run would otherwise stay forever
		}
		return Result{Path: path, Skipped: true}, nil
	}
	part, err := p.PartPath(t, ext)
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
	steps := format.Ladder(cfg.Format, format.Options{Allow16: cfg.Allow16})
	withApple := false
	for _, s := range steps {
		withApple = withApple || s.NeedsApple
	}
	validISRC := isrcRe.MatchString(strings.ToUpper(strings.TrimSpace(t.ISRC)))
	var reasons, debug []string
	var daily *ErrDailyLimit
	var ids freelane.IDs
	var idsErr error
	idsDone := false
	lookup := func() error { // once, and only for a track with an ISRC
		if !idsDone {
			idsDone = true
			if !validISRC {
				idsErr = freelane.ErrNoISRC
			} else {
				ids, idsErr = c.IDs(ctx, t, withApple)
			}
		}
		return idsErr
	}
	accept := acceptFor(cfg.Format)
	noFF := cfg.FFmpeg == ""
	if noFF { // a FLAC body is all that can be used; an MP4 is refused at the 12-byte sniff
		accept = func(k media.Kind) bool { return k == media.FLAC }
	}
	for _, s := range steps {
		label := s.Service
		if s.Quality != "" {
			label += ":" + s.Quality
		}
		claimed := false
		// fail records a failed step; only the step that claimed the part may remove it.
		fail := func(err error, why string) {
			reasons = append(reasons, label+": "+why)
			debug = append(debug, label+": "+err.Error())
			if claimed {
				rmPart(part)
			}
		}
		if noFF && needsFFmpeg(cfg.Format, s) {
			fail(errors.New("ffmpeg not found"), needsFF)
			continue
		}
		// stop records a failed step, or returns the error that ends the whole track (cancel and
		// sign-out keep the part for resume). A daily limit only ends the gateway steps (R4).
		stop := func(err error, why string) error {
			r, end := classify(ctx, err)
			var dl *ErrDailyLimit
			switch {
			case end && errors.As(r, &dl):
				daily = dl
				fail(err, "daily limit reached")
			case end:
				return r
			default:
				fail(err, why)
			}
			return nil
		}
		var open download.Opener
		var key string
		if s.Kind == format.Gateway {
			if daily != nil {
				reasons = append(reasons, label+": skipped (daily limit)")
				continue
			}
			id := ""
			if s.Service == "deezer" {
				id = t.DeezerID
			}
			if id == "" {
				if err := lookup(); err != nil && !errors.Is(err, freelane.ErrNoISRC) {
					if r := stop(err, "id lookup failed ("+short(err)+")"); r != nil {
						return Result{Reasons: reasons, Debug: debug}, r
					}
					continue
				}
				id = gatewayID(s.Service, ids)
			}
			if id == "" {
				e := freelane.ErrNotAvailable
				if !validISRC {
					e = freelane.ErrNoISRC
				}
				fail(e, short(e))
				continue
			}
			key = s.Service + ":" + s.Quality + ":" + id
			svc, q, first := s.Service, s.Quality, true
			open = func(ctx context.Context, from int64) (*freelane.Stream, error) {
				st, err := openStream(ctx, c, svc, id, q, from)
				var le *freelane.LimitError
				if first && errors.As(err, &le) && le.Kind == "rate_limited" { // held slot: wait, once
					first = false
					if perr := pause(ctx, min(max(le.RetryAfter, time.Second), 30*time.Second)); perr != nil {
						return nil, perr
					}
					return openStream(ctx, c, svc, id, q, from)
				}
				first = false
				return st, err
			}
		} else {
			src := cfg.Direct[s.Service]
			if src == nil {
				fail(errors.New("not configured"), "not configured")
				continue
			}
			rs, err := src.Search(ctx, t, cfg.Format)
			if ctx.Err() != nil {
				return Result{Reasons: reasons, Debug: debug}, ctx.Err()
			}
			if err != nil {
				fail(err, "search failed")
				continue
			}
			cands := make([]match.Candidate, len(rs))
			for i, r := range rs {
				cands[i] = r.Candidate
			}
			i, ok := match.Pick(t, cands, match.Opts{PreferExplicit: cfg.PreferExplicit, Strict: cfg.Strict})
			if !ok {
				fail(errors.New("no match"), "no match")
				continue
			}
			r := rs[i]
			key = s.Service + "::" + r.ID
			if idf, ok := src.(direct.Identifier); ok { // the exact file, so a different one never resumes onto the part
				ident, err := idf.Identity(ctx, r)
				if ctx.Err() != nil {
					return Result{Reasons: reasons, Debug: debug}, ctx.Err()
				}
				if err != nil {
					fail(err, short(err))
					continue
				}
				key += "::" + ident
			}
			open = func(ctx context.Context, from int64) (*freelane.Stream, error) { return src.Open(ctx, r, from) }
		}
		claim(part, key)
		claimed = true
		if _, err := download.Fetch(ctx, open, part, accept, progress); err != nil {
			why := short(err)
			var wb *download.WrongBodyError
			if noFF && errors.As(err, &wb) && wb.Kind == media.MP4 {
				why = needsFF
			}
			if r := stop(err, why); r != nil {
				return Result{Reasons: reasons, Debug: debug}, r
			}
			continue
		}
		out, flabel, err := prepare(ctx, cfg, t, s.Service, part)
		if err != nil {
			if ctx.Err() != nil { // the finished part stays for the next run
				return Result{Reasons: reasons, Debug: debug}, ctx.Err()
			}
			why := "failed"
			var rf *refusal
			if errors.As(err, &rf) {
				why = rf.why
			}
			fail(err, why)
			continue
		}
		final, perr := p.Place(ctx, t, out, ext)
		if perr != nil && final == "" {
			if out != part {
				os.Remove(out)
			}
			if _, ok := p.Exists(t, ext); ok { // another run placed it meanwhile: the part is no use now
				rmPart(part)
			}
			return Result{Reasons: reasons, Debug: debug}, perr
		}
		if perr != nil { // published, only the leftover file could not be removed
			log.Printf("job: placed %s but could not remove %s: %v", final, out, perr)
		}
		if out != part {
			os.Remove(part)
		}
		os.Remove(part + ".src")
		return Result{Path: final, Source: s.Service, Format: flabel, DailyLimit: daily != nil, Reasons: reasons, Debug: debug}, nil
	}
	if daily != nil {
		return Result{Reasons: reasons, Debug: debug}, daily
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
