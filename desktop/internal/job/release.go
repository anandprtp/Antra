package job

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// RowEvent reports one row of a release. State: waiting, downloading, done, skipped, failed.
// Kind says why a row failed: daily_limit, signed_out, no_ffmpeg, no_source, cancelled or other.
// Rows are addressed by RowID, never by position or title (BUG-ROW-1).
type RowEvent struct {
	RowID, State, Kind string
	Result             *Result
	Err                string
	Done, Total        int64
}

// Summary counts rows. DailyLimit counts every track the gateway refused for the daily cap,
// whether a direct source then served it (counted in Done) or not (counted in Failed).
type Summary struct {
	Done, Skipped, Failed, DailyLimit int
	Cancelled, SignedOut              bool
	Reset                             *time.Time // when the daily limit resets, if a row failed on it
}

// downloadTrack is DownloadTrack; a var so tests can stub it.
var downloadTrack = DownloadTrack

// DownloadRelease downloads tracks one at a time (the free lane allows one stream slot).
// A failed track never stops the run; signed-out and cancel do.
func DownloadRelease(ctx context.Context, c *freelane.Client, p Placer, tracks []meta.Track, cfg Config, ev func(RowEvent)) Summary {
	var s Summary
	for _, t := range tracks {
		ev(RowEvent{RowID: t.RowID, State: "waiting"})
	}
	for i, t := range tracks {
		if ctx.Err() != nil {
			s.Cancelled = true
			return s
		}
		ev(RowEvent{RowID: t.RowID, State: "downloading"})
		res, err := downloadTrack(ctx, c, p, t, cfg, func(d, tot int64) {
			ev(RowEvent{RowID: t.RowID, State: "downloading", Done: d, Total: tot})
		})
		var dl *ErrDailyLimit
		switch {
		case err == nil:
			if res.DailyLimit {
				s.DailyLimit++
			}
			if res.Skipped {
				s.Skipped++
				ev(RowEvent{RowID: t.RowID, State: "skipped", Result: &res})
			} else {
				s.Done++
				ev(RowEvent{RowID: t.RowID, State: "done", Result: &res})
			}
		case ctx.Err() != nil:
			s.Cancelled = true
			ev(RowEvent{RowID: t.RowID, State: "failed", Kind: "cancelled", Err: "cancelled"})
			return s
		case errors.Is(err, ErrSignedOut):
			s.SignedOut = true
			for _, r := range tracks[i:] {
				s.Failed++
				ev(RowEvent{RowID: r.RowID, State: "failed", Kind: "signed_out", Err: "signed out"})
			}
			return s
		default:
			kind := "other"
			var ns *NoSourceError
			if errors.As(err, &dl) {
				s.DailyLimit++
				kind, s.Reset = "daily_limit", &dl.Reset
			} else if errors.As(err, &ns) {
				kind = "no_source"
				if cfg.FFmpeg == "" && strings.Contains(strings.Join(ns.Reasons, ";"), "needs FFmpeg") {
					kind = "no_ffmpeg"
				}
			}
			s.Failed++
			ev(RowEvent{RowID: t.RowID, State: "failed", Kind: kind, Err: err.Error()})
		}
	}
	return s
}
