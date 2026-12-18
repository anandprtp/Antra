package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/selfupdate"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// In-app updates (docs/UPDATES.md): the newest stable release of the public repo, read from GitHub Releases,
// trusted only through the release key's signature and the signed sha256/size. Checked at start and every
// few hours while Settings > About "Check for updates" is on; downloaded only when the user presses Update;
// swapped in after verification; started by "Restart now". Any failure leaves the running copy as it was.

var updateFirstCheck = 15 * time.Second // updatetest shortens it

const (
	updateEvery     = 6 * time.Hour
	updateBackoff   = time.Hour // after a rate limit without Retry-After
	updateStartWait = 30 * time.Second
)

// UpdateInfo is what the UI shows. Problem is a code the UI turns into plain copy, never error text.
type UpdateInfo struct {
	State    string `json:"state"`    // off | idle | checking | current | available | downloading | ready | error
	Kind     string `json:"kind"`     // exe | app | appimage | flatpak | manual
	Problem  string `json:"problem"`  // "" | manual | offline | busy | rate_limited | untrusted | not_writable | no_file | start_failed | failed
	Current  string `json:"current"`  // this build
	Latest   string `json:"latest"`   // the release on offer
	NotesURL string `json:"notesUrl"` // its release page
	Done     int64  `json:"done"`     // bytes downloaded
	Total    int64  `json:"total"`
	Checked  int64  `json:"checked"` // unix ms of the last finished check, 0 = never
}

type updater struct {
	mu        sync.Mutex
	info      UpdateInfo
	rel       *selfupdate.Release
	notBefore time.Time // rate-limit backoff
	working   bool

	// fixed at first use; tests and the updatetest build replace them
	src      selfupdate.Source
	pub      ed25519.PublicKey
	httpc    *http.Client
	platform string
	kind     selfupdate.Kind
	target   string
	relaunch string
	wait     time.Duration
	markDir  string
	quit     func()
	busy     func() bool // a download job runs: no restart now
}

// updateTestHook is set only by app_update_testhook.go (build tag updatetest): release builds cannot reach it.
var updateTestHook func(u *updater)

func (a *App) updates() *updater {
	a.updOnce.Do(func() {
		u := &updater{src: selfupdate.GitHub(selfupdate.Repo), httpc: &http.Client{Timeout: 15 * time.Minute},
			platform: goruntime.GOOS + "/" + goruntime.GOARCH, wait: updateStartWait, markDir: os.TempDir(), kind: selfupdate.KindManual}
		u.pub, _ = selfupdate.ParseKey(selfupdate.PublicKey)
		if exe, err := os.Executable(); err == nil {
			if exe, err = filepath.EvalSymlinks(exe); err == nil {
				u.target, u.relaunch, u.kind = selfupdate.Install(goruntime.GOOS, exe, os.Getenv("APPIMAGE"), inFlatpak())
			}
		}
		u.quit = func() {
			if a.ctx != nil {
				runtime.Quit(a.ctx)
			}
		}
		u.busy = func() bool {
			queuesMu.Lock()
			q := queues[a]
			queuesMu.Unlock()
			return q != nil && q.Busy()
		}
		if updateTestHook != nil {
			updateTestHook(u)
		}
		u.info = UpdateInfo{State: "idle", Kind: string(u.kind), Current: version}
		if _, _, ok := selfupdate.Current(version); !ok || u.pub == nil || u.kind == selfupdate.KindFlatpak {
			u.info.State = "off"
		}
		a.upd = u
	})
	return a.upd
}

func inFlatpak() bool {
	if os.Getenv("FLATPAK_ID") != "" {
		return true
	}
	_, err := os.Stat("/.flatpak-info")
	return err == nil
}

// startUpdates runs at startup: report a relaunch that worked, clear what the last update left, then check
// soon and every few hours while the setting is on.
func (a *App) startUpdates(ctx context.Context) {
	u := a.updates()
	if selfupdate.Started(u.markDir) {
		log.Printf("update: started as %s", version)
	}
	go func() {
		time.Sleep(2 * time.Second) // the old copy quits once it sees the marker
		selfupdate.Cleanup(u.target)
		wait := updateFirstCheck
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = updateEvery
			if a.Settings().CheckUpdates {
				a.checkUpdate(ctx, false)
			}
		}
	}()
}

// UpdateStatus is polled by the UI.
func (a *App) UpdateStatus() UpdateInfo {
	u := a.updates()
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.info
}

// CheckForUpdate is Settings > About "Check now".
func (a *App) CheckForUpdate() UpdateInfo {
	a.checkUpdate(a.bg(), true)
	return a.UpdateStatus()
}

func (a *App) bg() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) checkUpdate(ctx context.Context, manual bool) {
	u := a.updates()
	u.mu.Lock()
	if u.info.State == "off" || u.working || u.info.State == "downloading" || u.info.State == "ready" {
		u.mu.Unlock()
		return
	}
	if time.Now().Before(u.notBefore) {
		if manual {
			u.info.State, u.info.Problem = "error", "rate_limited"
		}
		u.mu.Unlock()
		return
	}
	u.working = true
	prev := u.info
	u.info.State, u.info.Problem = "checking", ""
	u.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	rel, err := selfupdate.Check(cctx, u.httpc, u.src, u.pub, version, u.platform)
	cancel()

	u.mu.Lock()
	defer u.mu.Unlock()
	u.working = false
	u.info.Checked = time.Now().UnixMilli()
	var rl *selfupdate.RateLimited
	switch {
	case err == nil && rel == nil, errors.Is(err, selfupdate.ErrNoRelease): // no signed newer release published
		u.info.State, u.rel, u.info.Latest, u.info.NotesURL = "current", nil, "", ""
	case err == nil:
		u.rel, u.info.State, u.info.Latest, u.info.NotesURL = rel, "available", rel.Version, rel.NotesURL
		if u.kind == selfupdate.KindManual {
			u.info.Problem = "manual" // the UI offers the release page instead of Update
		}
	case errors.As(err, &rl):
		u.notBefore = time.Now().Add(max(rl.After, updateBackoff))
		u.info.State, u.info.Problem = "error", "rate_limited"
	default:
		log.Printf("update: check failed: %v", err)
		u.info.State, u.info.Problem = "error", problemOf(err)
	}
	if !manual && u.info.State == "error" && prev.State == "available" {
		checked := u.info.Checked
		u.info = prev // a background hiccup does not hide an update already on offer
		u.info.Checked = checked
	}
}

func problemOf(err error) string {
	switch {
	case errors.Is(err, selfupdate.ErrSignature), errors.Is(err, selfupdate.ErrManifest), errors.Is(err, selfupdate.ErrHost),
		errors.Is(err, selfupdate.ErrChecksum), errors.Is(err, selfupdate.ErrSize):
		return "untrusted"
	case errors.Is(err, selfupdate.ErrRateLimit):
		return "rate_limited"
	case errors.Is(err, selfupdate.ErrNoAsset):
		return "no_file"
	case errors.Is(err, selfupdate.ErrCannotSwap):
		return "not_writable"
	case errors.Is(err, selfupdate.ErrOffline), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "offline"
	}
	return "failed"
}

// InstallUpdate downloads the release on offer in the background, verifies it and swaps it in. The UI follows
// UpdateStatus; when the state is "ready", RestartToUpdate starts the new version.
func (a *App) InstallUpdate() UpdateInfo {
	u := a.updates()
	u.mu.Lock()
	if u.rel == nil || u.working || (u.info.State != "available" && u.info.State != "error") {
		u.mu.Unlock()
		return a.UpdateStatus()
	}
	if u.target == "" || u.kind == selfupdate.KindManual || !selfupdate.Writable(u.target) {
		u.info.State, u.info.Problem = "error", "not_writable"
		u.mu.Unlock()
		return a.UpdateStatus()
	}
	rel := u.rel
	u.working = true
	u.info.State, u.info.Problem, u.info.Done, u.info.Total = "downloading", "", 0, rel.Asset.Size
	u.mu.Unlock()
	go a.installUpdate(rel)
	return a.UpdateStatus()
}

func (a *App) installUpdate(rel *selfupdate.Release) {
	u := a.updates()
	err := func() error {
		part := u.target + ".part"
		err := selfupdate.Download(a.bg(), u.httpc, u.src, rel, part, func(done, total int64) {
			u.mu.Lock()
			u.info.Done, u.info.Total = done, total
			u.mu.Unlock()
		})
		if err != nil {
			return err
		}
		next, err := selfupdate.Stage(u.kind, part, u.target)
		if err != nil {
			return err
		}
		return selfupdate.Swap(u.target, next)
	}()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.working = false
	if err != nil {
		log.Printf("update: install of %s failed, current copy kept: %v", rel.Version, err)
		u.info.State, u.info.Problem = "error", problemOf(err)
		return
	}
	log.Printf("update: %s verified and in place; waiting for restart", rel.Version)
	u.info.State, u.info.Done = "ready", rel.Asset.Size
}

// RestartToUpdate starts the new version and quits once it is up. If it does not start, the previous copy is
// put back and this one keeps running. Refused while a download job runs.
func (a *App) RestartToUpdate() UpdateInfo {
	u := a.updates()
	u.mu.Lock()
	if u.info.State != "ready" || u.working {
		u.mu.Unlock()
		return a.UpdateStatus()
	}
	if u.busy != nil && u.busy() {
		u.info.Problem = "busy"
		u.mu.Unlock()
		return a.UpdateStatus()
	}
	u.working = true
	u.info.Problem = ""
	u.mu.Unlock()

	ok := selfupdate.Relaunch(u.relaunch, selfupdate.NewMarker(u.markDir), u.wait)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.working = false
	if ok {
		log.Print("update: new version is up; quitting")
		go u.quit()
		return u.info
	}
	if err := selfupdate.Restore(u.target); err != nil {
		log.Printf("update: new version did not start and the old copy could not be put back: %v", err)
	} else {
		log.Print("update: new version did not start; previous copy put back")
	}
	u.info.State, u.info.Problem = "error", "start_failed"
	u.rel = nil // do not offer the same file again this session
	return u.info
}
