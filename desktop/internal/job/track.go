// Package job downloads tracks: which source to use, and what to do when one fails.
package job

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/loudness"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/match"
	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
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

// Placer decides where a track goes and puts a finished .part there (the library package).
type Placer interface {
	Target(t meta.Track, out naming.Output) (path, existing string, skip bool, err error)
	Place(ctx context.Context, t meta.Track, partPath string, out naming.Output) (string, error)
	Tidy(t meta.Track)
}

// Library is a Placer that also keeps playlist folders (the library package).
type Library interface {
	Placer
	EnsurePlaylistCopy(t meta.Track, canonical string) string
	Renumber(name string, rows []library.Row) map[string]string
	Orphans(name string, keep []string) []string
	Prune(paths []string) error
	WriteManifest(name string, paths []string) error
	AppendManifest(name string, paths []string) error
	Leftovers(name string) []string
}

// Config is what the user asked for. FFmpeg "" means not found; Direct maps a direct source name to it.
type Config struct {
	Format                          format.Format
	PreferExplicit, Strict, Allow16 bool
	FFmpeg                          string
	DisabledSources                 []string // gateway and direct sources the user turned off (C7-R13)
	SourceOrder                     []string // custom mode: only these sources, in this order; empty = the format's ladder
	Direct                          map[string]direct.Source
	Files                           Files
	Lyrics                          *lyrics.Fetcher                         // nil = no lyrics lookups
	Enrich                          func(context.Context, *meta.Track) bool // fills missing album facts; nil = none
	ArtistPicture                   func(context.Context, string) string    // artist name -> picture URL when the track has none; nil = none
	HTTP                            *http.Client                            // covers and fingerprint previews; nil = meta.Client()
	Root                            string                                  // library root, for the post command
	Complete                        bool                                    // the run covers the whole release (playlist prune/renumber)
	Prior                           []Prior                                 // rows of this release saved by an earlier run (resume, retry)
	PriorFailed                     int                                     // rows of this release that failed in an earlier run
	NoAutoPrune                     bool                                    // the job lost rows (Dismiss): orphans are only reported
	memo                            *memo
}

const allOffNote = "every source for this format is turned off in Settings"

// formatNote is the reason for a chosen source that has no step for the format.
const formatNote = "format not offered"

// chain is the steps to try and, in custom mode, a reason for each chosen source that cannot
// give the format. Custom mode never adds a source the user did not choose.
func (c Config) chain() (steps []format.Step, reasons []string) {
	if len(c.SourceOrder) == 0 {
		return format.Ladder(c.Format, c.ladderOptions()), nil
	}
	steps, missing := format.Custom(c.Format, format.Options{Allow16: c.Allow16}, c.SourceOrder)
	for _, m := range missing {
		reasons = append(reasons, m+": "+formatNote)
	}
	return steps, reasons
}

// linkFirst puts the service a link came from first within each quality tier when the track carries that service's
// own id (a Qobuz or Amazon link): the exact edition the user pasted, as v2 pinned the link's adapter, without
// trading a 24-bit step for its 16-bit one. Auto mode only.
func linkFirst(steps []format.Step, t meta.Track) []format.Step {
	svc := map[bool]string{true: t.Source}[(t.Source == "qobuz" && t.QobuzID != "") || (t.Source == "amazon" && t.AmazonASIN != "") ||
		(t.Source == "tidal" && t.TidalID != "")]
	if svc == "" {
		return steps
	}
	own := func(s format.Step) bool { return s.Kind == format.Gateway && s.Service == svc }
	out, placed := make([]format.Step, 0, len(steps)), map[int]bool{}
	for i, s := range steps {
		if own(s) {
			if !placed[i] {
				out, placed[i] = append(out, s), true
			}
			continue
		}
		for k, o := range steps { // the link's step of this tier goes before it
			if own(o) && !placed[k] && o.Quality == s.Quality {
				out, placed[k] = append(out, o), true
			}
		}
		out = append(out, s)
	}
	return out
}

// bestMaster reorders the 24-bit gateway steps (in their own slots) by the master each source reported: more bits
// first, then the higher sample rate when both rates are known. A source with no report keeps its ladder place
// relative to the others, so the v2 order (Tidal, Qobuz, Amazon) still decides ties. Auto mode only.
func bestMaster(steps []format.Step, q map[string]freelane.Master) []format.Step {
	var at []int
	for i, s := range steps {
		if s.Kind == format.Gateway && s.Quality == "hires" {
			at = append(at, i)
		}
	}
	if len(at) < 2 || len(q) == 0 {
		return steps
	}
	better := func(a, b format.Step) bool {
		x, okx := q[a.Service]
		y, oky := q[b.Service]
		if !okx || !oky {
			return false
		}
		return x.Bits > y.Bits || (x.Bits == y.Bits && x.Rate > 0 && y.Rate > 0 && x.Rate > y.Rate)
	}
	hi := make([]format.Step, len(at))
	for k, i := range at {
		hi[k] = steps[i]
	}
	for i := 1; i < len(hi); i++ { // insertion sort: stable, and fine with "unknown" being neither better nor worse
		for j := i; j > 0 && better(hi[j], hi[j-1]); j-- {
			hi[j], hi[j-1] = hi[j-1], hi[j]
		}
	}
	out := append([]format.Step(nil), steps...)
	for k, i := range at {
		out[i] = hi[k]
	}
	return out
}

func (c Config) ladderOptions() format.Options {
	o := format.Options{Allow16: c.Allow16}
	if len(c.DisabledSources) > 0 {
		o.Disabled = map[string]bool{}
		for _, id := range c.DisabledSources {
			o.Disabled[id] = true
			if id == "netease_flac" { // the ladder's direct "netease" step is the FLAC site
				o.Disabled["netease"] = true
			}
		}
	}
	return o
}

// Prior is a row an earlier run already saved, so the playlist end sees the whole release.
type Prior struct {
	Track meta.Track
	Path  string
}

type Result struct {
	Path, Source string
	Format       string // e.g. "FLAC 24-bit/96kHz", "MP3 128kbps"
	Skipped      bool
	DailyLimit   bool     // the gateway answered daily_limit; the file came from a direct source
	Reasons      []string // short, user-facing, one per step: "<service>[:<quality>]: <why>"
	Notes        []string // what went wrong after saving (tags, cover, lyrics, ReplayGain, post command)
	Debug        []string // raw errors
	Part         string   // a failed track's partial download, kept so a retry resumes it; "" = none

	loud *loudness.Measure // for album gain
	gain *tag.Gain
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

// RemovePart deletes a kept partial download and its side files (the queue, when its row is given up).
func RemovePart(part string) {
	if strings.HasSuffix(part, ".part") {
		rmPart(part)
	}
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
	return map[string]string{"deezer": ids.Deezer, "tidal": ids.Tidal, "amazon": ids.ASIN, "apple": ids.Apple, "qobuz": ids.Qobuz}[service]
}

// DownloadTrack walks the format's source ladder until one step gives a file it can place.
func DownloadTrack(ctx context.Context, c *freelane.Client, p Placer, t meta.Track, cfg Config, progress func(done, total int64)) (res Result, err error) {
	ext := cfg.Format.Ext()
	target, existing, skip, err := p.Target(t, naming.Output{Ext: ext})
	if err != nil {
		return Result{}, err
	}
	if skip {
		res := Result{Path: existing, Skipped: true}
		if existing != "" { // leftovers of an earlier run under the same name would otherwise stay forever
			rmPart(stem(existing) + ext + ".part")
		}
		if target != "" { // tag_only: the file at our own name gets the tags again
			res.Notes, _, _ = finish(ctx, cfg, t, target, "", "", true)
		}
		return res, nil
	}
	// Fill album facts the loader left out before naming and tagging, as the old app did; a
	// track already in the library (above) costs no lookup. A changed name is checked again.
	if cfg.Enrich != nil && ctx.Err() == nil && cfg.Enrich(ctx, &t) {
		if nt, ne, ns, nerr := p.Target(t, naming.Output{Ext: ext}); nerr == nil {
			if ns {
				return Result{Path: ne, Skipped: true}, nil
			}
			target = nt
		}
	}
	if err := os.MkdirAll(fsutil.Long(filepath.Dir(target)), 0o755); err != nil {
		return Result{}, err
	}
	part := target + ".part"
	defer func() { // the Log window shows what each source answered (applog redacts secrets)
		name := t.Artist + " - " + t.Title
		for _, d := range res.Debug {
			log.Printf("%s: %s", name, d)
		}
		if err != nil {
			log.Printf("%s: failed: %v", name, err)
		} else if res.Path != "" {
			log.Printf("%s: saved from %s (%s)", name, res.Source, res.Format)
		}
	}()
	defer func() { // a failed track leaves no empty folders; a kept .part keeps its folder
		if err != nil {
			if _, serr := os.Stat(part); os.IsNotExist(serr) {
				p.Tidy(t)
			} else if serr == nil {
				res.Part = part // the queue deletes it when the row is dismissed or cleared
			}
		}
	}()
	steps, skipped := cfg.chain()
	if len(cfg.SourceOrder) == 0 {
		steps = linkFirst(steps, t)
	}
	if len(steps) == 0 {
		if len(skipped) == 0 {
			skipped = []string{allOffNote}
		}
		return Result{Reasons: skipped}, &NoSourceError{Reasons: skipped}
	}
	withApple := false
	for _, s := range steps {
		withApple = withApple || s.NeedsApple
	}
	validISRC := isrcRe.MatchString(strings.ToUpper(strings.TrimSpace(t.ISRC)))
	reasons, debug := skipped, []string(nil)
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
	if len(cfg.SourceOrder) == 0 && validISRC { // Auto: the best master across Tidal/Qobuz/Amazon, not the first 24-bit
		for _, s := range steps {
			if s.Kind == format.Gateway && s.Quality == "hires" {
				if lookup() == nil {
					steps = bestMaster(steps, ids.Quality)
				}
				break
			}
		}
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
			switch s.Service { // the link's own id is the exact recording: no lookup, no ISRC needed
			case "deezer":
				id = t.DeezerID
			case "amazon":
				id = t.AmazonASIN
			case "qobuz":
				id = t.QobuzID
			case "tidal":
				id = t.TidalID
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
		if _, err := fetchBody(ctx, open, part, accept, progress); err != nil {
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
		out, flabel, o, err := convert(ctx, cfg, t, s.Service, part)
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
		if cfg.Files.Verify {
			v, _ := checkAudio(ctx, t, out, cfg.Files.VerifyThreshold, cfg.HTTP)
			if ctx.Err() != nil {
				return Result{Reasons: reasons, Debug: debug}, ctx.Err()
			}
			if v.Ran && !v.Match { // the wrong recording: next source, as for a wrong body
				if out != part {
					os.Remove(out)
				}
				fail(fmt.Errorf("fingerprint score %.2f", v.Score), "wrong song (fingerprint)")
				continue
			}
		}
		final, perr := p.Place(ctx, t, out, o)
		if perr != nil && final == "" {
			if out != part {
				os.Remove(out)
			}
			if _, _, sk, _ := p.Target(t, naming.Output{Ext: ext}); sk { // another run placed it meanwhile: the part is no use now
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
		notes, m, g := finish(ctx, cfg, t, final, s.Service, flabel, false)
		return Result{Path: final, Source: s.Service, Format: flabel, DailyLimit: daily != nil, Reasons: reasons, Debug: debug,
			Notes: notes, loud: m, gain: g}, nil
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
