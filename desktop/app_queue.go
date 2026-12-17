package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/orphans"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

// The queue hangs off the App without a field: app.go belongs to another task.
// shortcut: package-level map keyed by *App; move it into App when app.go is next edited.
var (
	queuesMu sync.Mutex
	queues   = map[*App]*queue.Queue{}
)

// queueFile is not queue.json: on macOS the old app shares this folder and its queue.json has another format (T8-B).
const queueFile = "free-queue.json"

// queue opens (once) the persisted queue in the app data dir.
func (a *App) queue() (*queue.Queue, error) {
	queuesMu.Lock()
	defer queuesMu.Unlock()
	if q := queues[a]; q != nil {
		return q, nil
	}
	s, err := a.acct()
	if err != nil {
		return nil, err
	}
	q := queue.Open(filepath.Join(s.dir, queueFile), a.runJob)
	q.Finished = func(f queue.Finished) { a.testEvent("download:summary", f.Summary); a.recordHistory(f) }
	q.RegisterOrphans = orphans.Register
	q.NewSettings = func() json.RawMessage { b, _ := json.Marshal(a.Settings()); return b }
	queues[a] = q
	return q, nil
}

// runJob downloads one queued job with the Settings value it was enqueued with (Review Focus 5).
func (a *App) runJob(qctx context.Context, w queue.Work, qev func(job.RowEvent)) job.Summary {
	st := defaultSettings()
	if len(w.Settings) > 0 {
		json.Unmarshal(w.Settings, &st)
	}
	fail := func(msg string) job.Summary {
		for _, t := range w.Tracks {
			qev(job.RowEvent{RowID: t.RowID, State: "failed", Kind: "other", Err: msg})
		}
		return job.Summary{Failed: len(w.Tracks)}
	}
	isDir := func(p string) bool { fi, err := os.Stat(p); return p != "" && err == nil && fi.IsDir() }
	if !isDir(st.Library) { // the job's folder is gone: the folder chosen since (Settings, banner) takes over (R1)
		if cur := a.Library(); isDir(cur) {
			st.Library = cur
		} else {
			return job.Summary{NoLibrary: true} // the queue pauses with a reason; no row is touched (I3)
		}
	}
	if len(w.Tracks) > 0 && w.Tracks[0].Podcast != nil { // kind "podcast": outside the gateway ladder
		return a.runPodcasts(qctx, w, st, qev)
	}
	acc, err := a.acct()
	if err != nil {
		return fail("the app data folder could not be opened")
	}
	ctx, release, err := a.claim(qctx)
	if err != nil {
		return fail(err.Error())
	}
	defer release()
	lb, err := library.Open(a.libraryOptions(st))
	if err != nil {
		release()
		return job.Summary{NoLibrary: true}
	}
	cfg, _ := a.jobConfigFor(st)
	cfg.Complete, cfg.Prior, cfg.PriorFailed, cfg.NoAutoPrune = w.Complete, w.Prior, w.PriorFailed, w.NoAutoPrune
	var last time.Time
	sum := job.DownloadRelease(ctx, acc.lane, lb, w.Tracks, cfg, func(e job.RowEvent) {
		qev(e)
		if e.Total > 0 && e.Done < e.Total { // progress tick: at most one per 100 ms; state changes always go out
			if time.Since(last) < 100*time.Millisecond {
				return
			}
			last = time.Now()
		}
		a.testEvent("download:row", e)
	})
	release()
	return sum
}

// DownloadStatus is polled by the UI (C6-R1).
func (a *App) DownloadStatus() queue.Snapshot {
	q, err := a.queue()
	if err != nil {
		return queue.Snapshot{Jobs: []queue.JobView{}}
	}
	return q.Snapshot()
}

func (a *App) withQueue(f func(*queue.Queue) error) error {
	q, err := a.queue()
	if err != nil {
		return err
	}
	return f(q)
}

func (a *App) DownloadPause()  { a.withQueue(func(q *queue.Queue) error { q.Pause(); return nil }) }
func (a *App) DownloadResume() { a.withQueue(func(q *queue.Queue) error { q.Resume(); return nil }) }
func (a *App) DownloadCancel(jobID string) {
	a.withQueue(func(q *queue.Queue) error { q.Cancel(jobID); return nil })
}
func (a *App) DownloadCancelAll() {
	a.withQueue(func(q *queue.Queue) error { q.CancelAll(); return nil })
}
func (a *App) DownloadClearFinished() {
	a.withQueue(func(q *queue.Queue) error { q.ClearFinished(); return nil })
}
func (a *App) DownloadRetry(rowID string) error {
	return a.withQueue(func(q *queue.Queue) error { return q.Retry(rowID) })
}
func (a *App) DownloadDismiss(rowID string) error {
	return a.withQueue(func(q *queue.Queue) error { return q.Dismiss(rowID) })
}
func (a *App) DownloadRetryFailed(jobID string) error {
	return a.withQueue(func(q *queue.Queue) error { return q.RetryFailed(jobID) })
}

// closeQueue saves anything pending; main.go calls it from OnShutdown.
func (a *App) closeQueue() {
	queuesMu.Lock()
	q := queues[a]
	queuesMu.Unlock()
	if q != nil {
		q.Close()
	}
}

// CancelDownload stops every job (sign-out uses it).
func (a *App) CancelDownload() { a.DownloadCancelAll() }

// openFolder is swapped by tests.
var openFolder = func(dir string) error {
	var c *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		c = exec.Command("explorer", dir)
	case "darwin":
		c = exec.Command("open", dir)
	default:
		c = exec.Command("xdg-open", dir)
	}
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait() // explorer exits non-zero even on success
	return nil
}

// ShowInFolder opens the folder of a row's file. The UI sends only the row id (never a path).
func (a *App) ShowInFolder(rowID string) error {
	return a.withQueue(func(q *queue.Queue) error {
		p := q.Path(rowID)
		if p == "" {
			return errors.New("that download has no file")
		}
		lib := a.Library()
		if rel, err := filepath.Rel(lib, p); lib == "" || err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return errors.New("that file is not in your music folder")
		}
		dir := filepath.Dir(p)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return errors.New("that folder is gone")
		}
		return openFolder(dir)
	})
}
