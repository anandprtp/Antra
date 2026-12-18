// Package autosync is the tracked-playlist sync (C7-R7): a schedule check and a run that
// enqueues only the tracks a playlist gained, matched by the Python identity.
package autosync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

var readFile = os.ReadFile // a seam for tests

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
	path    string
	mu      sync.Mutex
	list    []Tracked
	readErr error
}

// OpenStore reads path; a corrupt file is kept as path+".corrupt" and the list starts empty.
// A read error (a lock) is remembered: writes retry the read and are refused until it works,
// so tracked.json (the dedupe state) is never replaced by an empty list.
func OpenStore(path string) *Store {
	s := &Store{path: path}
	s.load()
	return s
}

func (s *Store) load() {
	b, err := readFile(s.path)
	s.readErr = nil
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.readErr = err
		}
		return
	}
	if json.Unmarshal(b, &s.list) != nil {
		_ = os.Rename(s.path, s.path+".corrupt")
		s.list = nil
	}
}

func (s *Store) readyLocked() error {
	if s.readErr != nil {
		s.load()
	}
	if s.readErr != nil {
		return fmt.Errorf("tracked.json could not be read: %w", s.readErr)
	}
	return nil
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

// WithFile runs fn (a write to this store's file from outside it, such as the old-app import) under the
// store's lock, then re-reads the file. A writer that already holds this store then waits for fn and
// writes the merged list, instead of writing its pre-import list back over the import.
func (s *Store) WithFile(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := fn()
	s.load()
	return err
}

// Upsert adds t or replaces the entry with the same URL.
func (s *Store) Upsert(t Tracked) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readyLocked(); err != nil {
		return err
	}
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
	if err := s.readyLocked(); err != nil {
		return err
	}
	for i := range s.list {
		if s.list[i].URL == url {
			s.list = append(s.list[:i], s.list[i+1:]...)
			return s.saveLocked()
		}
	}
	return nil
}

// Update applies fn to the entry now stored for url (read under the lock) and saves it; false when
// it is no longer tracked or the store cannot be written. Run uses it so a stale snapshot never
// overwrites a toggle or brings back a removed playlist.
func (s *Store) Update(url string, fn func(*Tracked)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readyLocked() != nil {
		return false
	}
	for i := range s.list {
		if s.list[i].URL == url {
			fn(&s.list[i])
			return s.saveLocked() == nil
		}
	}
	return false
}

// Get returns a copy of the stored entry.
func (s *Store) Get(url string) (Tracked, bool) {
	for _, t := range s.List() {
		if t.URL == url {
			return t, true
		}
	}
	return Tracked{}, false
}

// SetEnabled reports whether url is tracked.
func (s *Store) SetEnabled(url string, on bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readyLocked() != nil {
		return false
	}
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
	Scheduled bool   // fired by the schedule (the UI toasts these), not by Sync now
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
	// A partial load must not shrink the set (the next full load would re-queue the rest): keep
	// the old ids and add the ones just seen.
	merged := append([]string{}, t.LastTrackIDs...)
	var fresh []meta.Track
	for _, tr := range rel.Tracks {
		id := Identity(tr)
		if known[id] {
			continue
		}
		known[id] = true
		merged = append(merged, id)
		if !baseline {
			fresh = append(fresh, tr)
		}
	}
	// The playlist may have been untracked or switched off while it loaded: the stored entry decides.
	if cur, ok := d.Store.Get(t.URL); !ok || !cur.SyncEnabled {
		return 0, errors.New("no longer tracked, skipped")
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
	ts := now().Unix()
	if !d.Store.Update(t.URL, func(c *Tracked) {
		// only the sync state: the name and the enabled flag stay as the user left them
		c.LastTrackIDs, c.LastSyncTS = merged, ts
		if rel.Title != "" {
			c.Name = rel.Title
		}
	}) {
		return len(fresh), errors.New("synced, but could not save the list")
	}
	return len(fresh), nil
}
