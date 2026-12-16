// Package autosync is the tracked-playlist sync (C7-R7): a schedule check and a run that
// enqueues only the tracks a playlist gained, matched by the Python identity.
package autosync

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

// Tracked is one tracked playlist (the old config.json names, so an import is a copy).
type Tracked struct {
	URL          string   `json:"url"`
	Name         string   `json:"name"`
	LastTrackIDs []string `json:"last_track_ids"`
	LastSyncTS   int64    `json:"last_sync_ts"`
	SyncEnabled  bool     `json:"sync_enabled"`
}

// Identity is antra/json_cli.py _run_auto_sync's _track_id: the ISRC, else "artists:title" lower-cased.
// A guessed ISRC is ignored (the Python fetch never had one), so imported ids keep matching.
func Identity(t meta.Track) string {
	if t.ISRC != "" && !t.ISRCGuessed {
		return t.ISRC
	}
	a := strings.Join(t.Artists, ", ")
	if len(t.Artists) == 0 {
		a = t.Artist
	}
	return strings.ToLower(a + ":" + t.Title)
}

// Schedule is the settings the ticker reads (Days: Monday = bit 0).
type Schedule struct {
	Enabled            bool
	Hour, Minute, Days int
}

// Due says whether now is a minute the schedule fires in and last (the previous fire) is not
// already that same wall-clock minute, so two ticks, or a clock moved back and forward, fire once.
func Due(now time.Time, st Schedule, last time.Time) bool {
	if !st.Enabled || st.Days&(1<<((int(now.Weekday())+6)%7)) == 0 || now.Hour() != st.Hour || now.Minute() != st.Minute {
		return false
	}
	return last.IsZero() || !(last.Year() == now.Year() && last.YearDay() == now.YearDay() &&
		last.Hour() == now.Hour() && last.Minute() == now.Minute())
}

// Store is tracked.json.
type Store struct {
	path string
	mu   sync.Mutex
	list []Tracked
}

// OpenStore reads path; a corrupt file is kept as path+".corrupt" and the list starts empty.
func OpenStore(path string) *Store {
	s := &Store{path: path}
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &s.list) != nil {
		_ = os.Rename(path, path+".corrupt")
		s.list = nil
	}
	return s
}

func (s *Store) saveLocked() error {
	b, err := json.Marshal(s.list)
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(s.path, b)
}

func (s *Store) List() []Tracked {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Tracked, len(s.list))
	for i, t := range s.list {
		t.LastTrackIDs = append([]string{}, t.LastTrackIDs...)
		out[i] = t
	}
	return out
}

// Upsert adds t or replaces the entry with the same URL.
func (s *Store) Upsert(t Tracked) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].URL == t.URL {
			s.list[i] = t
			return s.saveLocked()
		}
	}
	s.list = append(s.list, t)
	return s.saveLocked()
}

func (s *Store) Remove(url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].URL == url {
			s.list = append(s.list[:i], s.list[i+1:]...)
			return s.saveLocked()
		}
	}
	return nil
}

// SetEnabled reports whether url is tracked.
func (s *Store) SetEnabled(url string, on bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].URL == url {
			s.list[i].SyncEnabled = on
			return s.saveLocked() == nil
		}
	}
	return false
}

// Deps is what Run needs from the app.
type Deps struct {
	Store    *Store
	Load     func(ctx context.Context, url string) (meta.Release, error)
	Enqueue  func(queue.NewJob) (string, error)
	SignedIn func() bool
	Now      func() time.Time // nil = time.Now
}

type PlaylistResult struct {
	Name string
	New  int
	Err  string
}

type Result struct {
	At        string
	Playlists []PlaylistResult
	Skipped   string // "sign_in" when signed out
}

// Run syncs every enabled tracked playlist. Ids advance only after the job is enqueued; a failed
// or empty load, or a failed enqueue, leaves them alone. A playlist never synced before (no ids,
// no time) is only recorded as the baseline, never downloaded whole.
func Run(ctx context.Context, d Deps) Result {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	res := Result{At: now().UTC().Format(time.RFC3339), Playlists: []PlaylistResult{}}
	if !d.SignedIn() {
		res.Skipped = "sign_in"
		return res
	}
	for _, t := range d.Store.List() {
		if !t.SyncEnabled || strings.TrimSpace(t.URL) == "" || ctx.Err() != nil {
			continue
		}
		name := t.Name
		if name == "" {
			name = t.URL
		}
		pr := PlaylistResult{Name: name}
		rel, err := d.Load(ctx, t.URL)
		switch {
		case err != nil:
			pr.Err = err.Error()
		case len(rel.Tracks) == 0:
			pr.Err = "the playlist came back empty"
		default:
			pr.New, err = syncOne(d, now, &t, rel)
			if err != nil {
				pr.Err = err.Error()
			}
		}
		res.Playlists = append(res.Playlists, pr)
	}
	return res
}

func syncOne(d Deps, now func() time.Time, t *Tracked, rel meta.Release) (int, error) {
	known := map[string]bool{}
	for _, id := range t.LastTrackIDs {
		known[id] = true
	}
	baseline := len(t.LastTrackIDs) == 0 && t.LastSyncTS == 0
	var current []string
	seen := map[string]bool{}
	var fresh []meta.Track
	for _, tr := range rel.Tracks {
		id := Identity(tr)
		if seen[id] {
			continue
		}
		seen[id] = true
		current = append(current, id)
		if !known[id] && !baseline {
			fresh = append(fresh, tr)
		}
	}
	if len(fresh) > 0 {
		n := rel.Title
		if n == "" {
			n = t.Name
		}
		if _, err := d.Enqueue(queue.NewJob{Name: n, Art: rel.ArtURL, Kind: "playlist", Link: t.URL,
			Origin: "autosync", Tracks: fresh, Complete: false}); err != nil {
			return 0, err
		}
	}
	t.LastTrackIDs, t.LastSyncTS = current, now().Unix()
	if rel.Title != "" {
		t.Name = rel.Title
	}
	if err := d.Store.Upsert(*t); err != nil {
		return len(fresh), errors.New("synced, but could not save the list: " + err.Error())
	}
	return len(fresh), nil
}
