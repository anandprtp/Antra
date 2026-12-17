package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/autosync"
	"github.com/anandprtp/Antra/desktop/internal/enrich"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

type syncState struct {
	mu        sync.Mutex
	running   bool
	lastFire  time.Time
	last      autosync.Result
	lastSched autosync.Result // the last scheduled run, kept apart so a Sync now cannot hide it from the toast
}

var (
	trackeds = map[*App]*autosync.Store{}
	syncs    = map[*App]*syncState{}
)

func (a *App) trackedStore() (*autosync.Store, error) {
	c7Mu.Lock()
	defer c7Mu.Unlock()
	if s := trackeds[a]; s != nil {
		return s, nil
	}
	acc, err := a.acct()
	if err != nil {
		return nil, err
	}
	s := autosync.OpenStore(filepath.Join(acc.dir, "tracked.json"))
	trackeds[a] = s
	return s, nil
}

func (a *App) syncState() *syncState {
	c7Mu.Lock()
	defer c7Mu.Unlock()
	if syncs[a] == nil {
		syncs[a] = &syncState{}
	}
	return syncs[a]
}

type TrackedView struct {
	URL, Name   string
	Count       int
	LastSyncTS  int64
	SyncEnabled bool
}

func (a *App) TrackedPlaylists() []TrackedView {
	out := []TrackedView{}
	if s, err := a.trackedStore(); err == nil {
		for _, t := range s.List() {
			out = append(out, TrackedView{t.URL, t.Name, len(t.LastTrackIDs), t.LastSyncTS, t.SyncEnabled})
		}
	}
	return out
}

// loadPlaylist loads and enriches a link the way Preview does.
func (a *App) loadPlaylist(ctx context.Context, url string) (meta.Release, error) {
	ls, _ := links.Split(url)
	if len(ls) != 1 {
		return meta.Release{}, errors.New("that is not one playlist link")
	}
	r, err := a.loadLink(ctx, ls[0], enrich.NewBudget(), nil)
	if r.Link == "" {
		r.Link = ls[0].Raw
	}
	return r, err
}

// TrackPlaylist loads the playlist once to learn its name and current tracks (nothing is enqueued),
// so the first sync only picks up what is added afterwards.
func (a *App) TrackPlaylist(url string) error {
	s, err := a.trackedStore()
	if err != nil {
		return err
	}
	r, err := a.loadPlaylist(a.context(), url)
	if err != nil {
		return err
	}
	if len(r.Tracks) == 0 {
		return errors.New("the playlist came back empty")
	}
	t := autosync.Tracked{URL: r.Link, Name: r.Title, LastSyncTS: a.clock().Unix(), SyncEnabled: true}
	seen := map[string]bool{}
	for _, tr := range r.Tracks {
		if id := autosync.Identity(tr); !seen[id] {
			seen[id] = true
			t.LastTrackIDs = append(t.LastTrackIDs, id)
		}
	}
	return s.Upsert(t)
}

func (a *App) UntrackPlaylist(url string) error {
	s, err := a.trackedStore()
	if err != nil {
		return err
	}
	return s.Remove(url)
}

func (a *App) SetTrackedEnabled(url string, on bool) error {
	s, err := a.trackedStore()
	if err != nil {
		return err
	}
	if !s.SetEnabled(url, on) {
		return errors.New("that playlist is not tracked")
	}
	return nil
}

func (a *App) signedInNow() bool {
	acc, err := a.acct()
	if err != nil {
		return false
	}
	_, err = acc.store.Load()
	return err == nil
}

// RunAutoSync syncs now; a run already going answers with the last result.
func (a *App) RunAutoSync() autosync.Result { return a.runAutoSync(false) }

func (a *App) runAutoSync(scheduled bool) autosync.Result {
	ss := a.syncState()
	ss.mu.Lock()
	if ss.running {
		r := ss.last
		ss.mu.Unlock()
		return r
	}
	ss.running = true
	ss.mu.Unlock()
	res := autosync.Result{Playlists: []autosync.PlaylistResult{}}
	if s, err := a.trackedStore(); err == nil {
		res = autosync.Run(a.context(), autosync.Deps{Store: s, Now: a.clock, SignedIn: a.signedInNow,
			Load: a.loadPlaylist,
			Enqueue: func(n queue.NewJob) (string, error) {
				q, err := a.queue()
				if err != nil {
					return "", err
				}
				if n.Settings, err = json.Marshal(a.Settings()); err != nil {
					return "", err
				}
				return q.AddJob(n)
			}})
	}
	res.Scheduled = scheduled
	for _, p := range res.Playlists {
		if p.Err != "" {
			log.Printf("[autosync] %s: %s", p.Name, p.Err)
		}
	}
	ss.mu.Lock()
	ss.running, ss.last = false, res
	if scheduled {
		ss.lastSched = res
	}
	ss.mu.Unlock()
	return res
}

// AutoSyncStatus is the last run's result (zero before the first).
func (a *App) AutoSyncStatus() autosync.Result {
	ss := a.syncState()
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.last.Playlists == nil {
		return autosync.Result{Playlists: []autosync.PlaylistResult{}}
	}
	return ss.last
}

// AutoSyncScheduled is the last scheduled run's result (zero before the first); the shell toasts from it.
func (a *App) AutoSyncScheduled() autosync.Result {
	ss := a.syncState()
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.lastSched.Playlists == nil {
		return autosync.Result{Playlists: []autosync.PlaylistResult{}}
	}
	return ss.lastSched
}

// autoSyncTick fires a run when now is a scheduled minute not already fired.
func (a *App) autoSyncTick(now time.Time) bool {
	s := a.Settings()
	ss := a.syncState()
	ss.mu.Lock()
	due := autosync.Due(now, autosync.Schedule{Enabled: s.AutoSyncEnabled, Hour: s.AutoSyncHour, Minute: s.AutoSyncMinute, Days: s.AutoSyncDays}, ss.lastFire)
	if due {
		ss.lastFire = now
	}
	ss.mu.Unlock()
	if due {
		go a.runAutoSync(true)
	}
	return due
}

// startAutoSyncTicker wakes at the start of every minute until ctx ends (runs only while the app is open).
func (a *App) startAutoSyncTicker(ctx context.Context) {
	go func() {
		for {
			now := a.clock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(now.Truncate(time.Minute).Add(time.Minute).Sub(now) + 500*time.Millisecond):
				a.autoSyncTick(a.clock())
			}
		}
	}()
}
