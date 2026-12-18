package job

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/loudness"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/sidecar"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

// RowEvent reports one row of a release. State: waiting, downloading, done, skipped, failed.
// Kind says why a row failed: daily_limit, signed_out, no_ffmpeg, no_source, cancelled or other.
// Rows are addressed by RowID, never by position or title (BUG-ROW-1).
type RowEvent struct {
	RowID, State, Kind string
	Result             *Result
	Err                string
	Done, Total        int64
	Notes              []string // problems after saving; the row still counts as done
	Tried              []string // a failed row: what each source answered, "<service>[:<quality>]: <why>"
}

// Summary counts rows. DailyLimit counts every track the gateway refused for the daily cap,
// whether a direct source then served it (counted in Done) or not (counted in Failed).
type Summary struct {
	Done, Skipped, Failed, DailyLimit int
	Cancelled, SignedOut              bool
	NoLibrary                         bool              // the music folder is not there: nothing ran, the rows are untouched
	Reset                             *time.Time        // when the daily limit resets, if a row failed on it
	Notes                             []string          // release-level problems (album gain, extra files, playlist, post command)
	OrphanPaths                       []string          `json:"-"` // full paths of Orphans; never leave Go
	Orphans                           []string          // basenames of playlist files no longer in the playlist (prune "ask")
	Pruned                            []string          // basenames of those files deleted (prune "auto")
	Moved                             map[string]string `json:"-"` // old -> new path of files Renumber moved
}

// downloadTrack is DownloadTrack; a var so tests can stub it.
var downloadTrack = DownloadTrack

// DownloadRelease downloads tracks one at a time (the free lane allows one stream slot).
// A failed track never stops the run; signed-out and cancel do.
func DownloadRelease(ctx context.Context, c *freelane.Client, p Library, tracks []meta.Track, cfg Config, ev func(RowEvent)) (s Summary) {
	if cfg.memo == nil {
		cfg.memo = &memo{}
	}
	if steps, _ := cfg.chain(); len(tracks) > 0 && len(steps) == 0 {
		if len(cfg.SourceOrder) > 0 {
			s.Notes = append(s.Notes, "None of the sources you chose can give this format")
		} else {
			s.Notes = append(s.Notes, "Every source for this format is turned off in Settings")
		}
	}
	var pl Placer
	if p != nil {
		pl = p
	}
	results := make([]*Result, len(tracks))
	defer func() {
		if !s.Cancelled && !s.SignedOut {
			releaseEnd(ctx, p, tracks, results, cfg, &s)
		}
	}()
	for _, t := range tracks {
		ev(RowEvent{RowID: t.RowID, State: "waiting"})
	}
	for i, t := range tracks {
		if ctx.Err() != nil {
			s.Cancelled = true
			return s
		}
		ev(RowEvent{RowID: t.RowID, State: "downloading"})
		res, err := downloadTrack(ctx, c, pl, t, cfg, func(d, tot int64) {
			ev(RowEvent{RowID: t.RowID, State: "downloading", Done: d, Total: tot})
		})
		var dl *ErrDailyLimit
		switch {
		case err == nil:
			if res.DailyLimit {
				s.DailyLimit++
			}
			if t.PlaylistName != "" && p != nil && res.Path != "" {
				res.Path = p.EnsurePlaylistCopy(t, res.Path)
			}
			results[i] = &res
			if res.Skipped {
				s.Skipped++
				ev(RowEvent{RowID: t.RowID, State: "skipped", Result: &res, Notes: res.Notes})
			} else {
				s.Done++
				ev(RowEvent{RowID: t.RowID, State: "done", Result: &res, Notes: res.Notes})
			}
		case ctx.Err() != nil:
			s.Cancelled = true
			ev(RowEvent{RowID: t.RowID, State: "failed", Kind: "cancelled", Err: "cancelled", Result: &Result{Part: res.Part}})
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
			tried := res.Reasons
			if ns != nil {
				tried = ns.Reasons
			}
			ev(RowEvent{RowID: t.RowID, State: "failed", Kind: kind, Err: err.Error(), Tried: tried})
		}
	}
	return s
}

// albumKey groups rows of one release (engine.py _rg_album_key).
func albumKey(t meta.Track) string {
	if t.AlbumID != "" {
		return "id\x00" + t.AlbumID
	}
	aa := t.AlbumArtist
	if aa == "" && len(t.Artists) > 0 {
		aa = t.Artists[0]
	}
	if aa == "" {
		aa = t.Artist
	}
	return "name\x00" + strings.ToLower(strings.TrimSpace(t.Album)) + "\x00" + strings.ToLower(strings.TrimSpace(aa))
}

// releaseEnd runs once after the rows: album gain, extra files, playlist upkeep, batch command.
func releaseEnd(ctx context.Context, p Library, tracks []meta.Track, results []*Result, cfg Config, s *Summary) {
	f := cfg.Files
	if f.ReplayGain {
		albumGain(tracks, results, s)
	}
	if f.CUE || f.NFO || f.JSON {
		var entries []sidecar.Entry
		for i, r := range results {
			if r != nil && r.Path != "" {
				entries = append(entries, sidecar.Entry{Track: tracks[i], Path: r.Path})
			}
		}
		if errs := writeExtra(planExtra(entries, f.CUE, f.NFO, f.JSON, string(cfg.Format), time.Now())); len(errs) > 0 {
			s.Notes = append(s.Notes, "Some extra files (CUE/NFO/JSON) could not be written")
		}
	}
	name := ""
	for _, t := range tracks {
		if t.PlaylistName != "" {
			name = t.PlaylistName
			break
		}
	}
	if name != "" && p != nil {
		if cfg.Complete {
			mode := f.Prune
			if mode == "auto" && (s.Failed+cfg.PriorFailed > 0 || cfg.NoAutoPrune) { // a failed row's old copy is not an orphan: report, never delete
				mode = "ask"
			}
			playlistEnd(p, name, tracks, results, cfg.Prior, mode, s)
		} else { // an auto-sync run of the tracks a playlist gained: add them to its .m3u (GH #103)
			var paths []string
			for _, r := range results {
				if r != nil && r.Path != "" {
					paths = append(paths, r.Path)
				}
			}
			if err := p.AppendManifest(name, paths); err != nil {
				s.Notes = append(s.Notes, "The playlist file (.m3u) could not be updated")
			}
		}
		for _, l := range p.Leftovers(name) {
			s.Notes = append(s.Notes, "Left over from an interrupted renumber, check it: "+filepath.Base(l))
		}
	}
	folder := ""
	for _, r := range results {
		if r != nil && r.Path != "" {
			folder = filepath.Dir(r.Path)
			break
		}
	}
	vals := map[string]string{"library": cfg.Root, "release_folder": folder, "playlist": name,
		"count": strconv.Itoa(s.Done), "failed": strconv.Itoa(s.Failed), "total": strconv.Itoa(len(tracks))}
	if n := runBatchCmd(ctx, f.Post, vals, cfg.Root); n != "" {
		s.Notes = append(s.Notes, n)
	}
}

// albumGain writes album ReplayGain for a release only when every row of it in
// this run was downloaded and measured and the run covers the whole release
// (rows >= TrackTotal, or an album request when no total is known). Playlist
// rows are never grouped.
func albumGain(tracks []meta.Track, results []*Result, s *Summary) {
	groups := map[string][]int{}
	var order []string
	for i, t := range tracks {
		if t.PlaylistName != "" {
			continue
		}
		k := albumKey(t)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], i)
	}
	for _, k := range order {
		rows := groups[k]
		total, isAlbum, ok := 0, false, true
		var ms []loudness.Measure
		for _, i := range rows {
			r := results[i]
			if r == nil || r.Skipped || r.loud == nil {
				ok = false
				break
			}
			ms = append(ms, *r.loud)
			total = max(total, tracks[i].TrackTotal)
			isAlbum = isAlbum || tracks[i].Kind == "album"
		}
		if !ok || (total > 0 && len(rows) < total) || (total == 0 && !isAlbum) {
			continue
		}
		lufs, good := loudness.Integrated(ms...)
		if !good {
			continue
		}
		peak := 0.0
		for _, m := range ms {
			peak = max(peak, m.Peak)
		}
		album := &tag.Gain{DB: loudness.Gain(lufs), Peak: peak}
		failed := false
		for _, i := range rows {
			if err := writeRG(results[i].Path, results[i].gain, album); err != nil && !errors.Is(err, tag.ErrUnsupported) {
				failed = true
			}
		}
		if failed {
			s.Notes = append(s.Notes, "Album ReplayGain could not be written to every file")
		}
	}
}

// playlistEnd runs only for a complete playlist run: orphans by the prune mode,
// then renumber, then the .m3u.
func playlistEnd(p Library, name string, tracks []meta.Track, results []*Result, prior []Prior, mode string, s *Summary) {
	var keep []string
	var rows []library.Row
	for _, r := range prior {
		if r.Path == "" {
			continue
		}
		if _, err := os.Lstat(fsutil.Long(r.Path)); err != nil {
			// a file saved earlier is not where we last saw it (renamed or removed since): the keep list is no
			// longer the truth, so this run never offers or deletes anything as an orphan
			if mode != "off" {
				s.Notes = append(s.Notes, "Some playlist files changed since the first run, so the folder was not checked for leftovers")
			}
			mode = "off"
			continue
		}
		rows = append(rows, library.Row{Track: r.Track, Path: r.Path})
	}
	for i, r := range results {
		if r != nil && r.Path != "" {
			rows = append(rows, library.Row{Track: tracks[i], Path: r.Path})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Track.PlaylistPosition < rows[j].Track.PlaylistPosition })
	for _, r := range rows {
		keep = append(keep, r.Path)
	}
	if mode != "off" {
		orph := p.Orphans(name, keep)
		switch {
		case len(orph) > 0 && mode == "auto":
			if err := p.Prune(orph); err != nil {
				s.Notes = append(s.Notes, "Some files no longer in the playlist could not be removed")
			}
			for _, o := range orph {
				if _, err := os.Lstat(fsutil.Long(o)); os.IsNotExist(err) {
					s.Pruned = append(s.Pruned, filepath.Base(o))
				}
			}
		case mode == "ask":
			for _, o := range orph {
				s.Orphans = append(s.Orphans, filepath.Base(o))
				s.OrphanPaths = append(s.OrphanPaths, o)
			}
		}
	}
	moved := p.Renumber(name, rows)
	s.Moved = moved
	paths := make([]string, len(rows))
	for i, r := range rows {
		paths[i] = r.Path
		if n, ok := moved[r.Path]; ok {
			paths[i] = n
		}
	}
	if err := p.WriteManifest(name, paths); err != nil {
		s.Notes = append(s.Notes, "The playlist file (.m3u) could not be written")
	}
}
