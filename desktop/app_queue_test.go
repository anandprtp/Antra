package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/job"
)

func waitQueue(t *testing.T, r *rig) {
	t.Helper()
	q, err := r.a.queue()
	if err != nil {
		t.Fatal(err)
	}
	q.Wait()
}

func TestStatusShowsFinishedJob(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	rv := r.run(t, 0, 1)
	waitQueue(t, r)
	sn := r.a.DownloadStatus()
	if len(sn.Jobs) != 1 {
		t.Fatalf("%+v", sn)
	}
	j := sn.Jobs[0]
	if j.Name != rv.Title || j.State != "done" || j.Counts.Done != 2 || j.Summary == nil || j.Summary.Done != 2 {
		t.Fatalf("%+v", j)
	}
	if f := j.Rows[0].File; f == "" || filepath.Base(f) != f {
		t.Fatalf("file must be a basename: %q", f)
	}
}

// TestJobKeepsItsSettings: a setting saved while a job waits applies to the next job only (Review Focus 5).
func TestJobKeepsItsSettings(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	started, unblock := make(chan struct{}), make(chan struct{})
	var once sync.Once
	inner := r.a.emit
	r.a.emit = func(n string, d any) {
		inner(n, d)
		if e, ok := d.(job.RowEvent); ok && e.State == "downloading" {
			once.Do(func() { close(started); <-unblock })
		}
	}
	rv := r.run(t, 0) // FLAC job
	<-started
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[1].RowID}); err != nil { // queued with FLAC too
		t.Fatal(err)
	}
	r.a.SetSettings(Settings{Library: lib, Format: "mp3", PreferExplicit: true, Allow16: true})
	close(unblock)
	waitQueue(t, r)
	for _, j := range r.a.DownloadStatus().Jobs {
		if j.Counts.Done != 1 || j.Rows[0].Quality == "" || j.Rows[0].Quality[:4] != "FLAC" {
			t.Fatalf("job ran with later settings: %+v", j)
		}
	}
}

func TestShowInFolderMapsRowID(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	r.run(t, 0)
	waitQueue(t, r)
	var opened string
	old := openFolder
	openFolder = func(dir string) error { opened = dir; return nil }
	defer func() { openFolder = old }()
	id := r.a.DownloadStatus().Jobs[0].Rows[0].ID
	if err := r.a.ShowInFolder(id); err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(lib, opened); err != nil || rel == ".." || filepath.IsAbs(rel) {
		t.Fatalf("opened %q", opened)
	}
	if err := r.a.ShowInFolder(lib); err == nil {
		t.Fatal("a path was accepted as a row id")
	}
}

func TestPauseHoldsNextJob(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	r.a.DownloadPause()
	rv := r.run(t, 0)
	time.Sleep(50 * time.Millisecond)
	if sn := r.a.DownloadStatus(); !sn.Paused || sn.Reason != "user" || sn.Jobs[0].State != "queued" {
		t.Fatalf("%+v", sn)
	}
	r.a.DownloadResume()
	waitQueue(t, r)
	if j := r.a.DownloadStatus().Jobs[0]; j.State != "done" || j.Rows[0].ID == rv.Tracks[0].RowID {
		t.Fatalf("%+v", j)
	}
}

func TestShowInFolderOnlyInsideLibrary(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	r.run(t, 0)
	waitQueue(t, r)
	opened := false
	old := openFolder
	openFolder = func(string) error { opened = true; return nil }
	defer func() { openFolder = old }()
	r.setLib(t) // another library: the row's file is now outside it
	if err := r.a.ShowInFolder(r.a.DownloadStatus().Jobs[0].Rows[0].ID); err == nil || opened {
		t.Fatal("opened a folder outside the current library")
	}
}

// TestMissingLibraryPausesQueue: an unplugged music folder pauses the queue with a reason instead of failing every
// row of every job (I3).
func TestMissingLibraryPausesQueue(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	r.a.DownloadPause()
	r.run(t, 0)
	r.run(t, 1)
	if err := os.RemoveAll(lib); err != nil {
		t.Fatal(err)
	}
	r.a.DownloadResume()
	waitQueue(t, r)
	sn := r.a.DownloadStatus()
	if !sn.Paused || sn.Reason != "no_library" || len(sn.Jobs) != 2 {
		t.Fatalf("%+v", sn)
	}
	for _, j := range sn.Jobs {
		if j.State != "queued" || j.Counts.Failed != 0 {
			t.Fatalf("%+v", j)
		}
	}
}

// TestNoLibraryFixedByChoosingAnother (R1): after a no_library pause, choosing another folder and resuming runs the
// waiting job into the new folder.
func TestNoLibraryFixedByChoosingAnother(t *testing.T) {
	r := newRig(t)
	old := r.setLib(t)
	r.a.DownloadPause()
	r.run(t, 0)
	os.RemoveAll(old)
	r.a.DownloadResume()
	waitQueue(t, r)
	if sn := r.a.DownloadStatus(); sn.Reason != "no_library" {
		t.Fatalf("%+v", sn)
	}
	lib := r.setLib(t)
	r.a.DownloadResume()
	waitQueue(t, r)
	sn := r.a.DownloadStatus()
	if sn.Paused || sn.Jobs[0].State != "done" || sn.Jobs[0].Counts.Done != 1 {
		t.Fatalf("%+v", sn)
	}
	q, _ := r.a.queue()
	if p := q.Path(sn.Jobs[0].Rows[0].ID); p == "" || !strings.HasPrefix(p, lib) {
		t.Fatalf("saved to %q, want under %q", p, lib)
	}
}

// TestOldQueueFileNeverTouched (ruling T8-B): on macOS the old app shares the data folder and its queue.json
// has another format. The free queue lives in free-queue.json and never reads or writes queue.json.
func TestOldQueueFileNeverTouched(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	old := filepath.Join(r.a.acc.dir, "queue.json")
	body := []byte(`{"queue":[{"url":"https://open.spotify.com/album/x","status":"pending"}]}`)
	if err := os.WriteFile(old, body, 0o600); err != nil {
		t.Fatal(err)
	}
	r.run(t, 0)
	waitQueue(t, r)
	if sn := r.a.DownloadStatus(); sn.Paused || len(sn.Jobs) != 1 {
		t.Fatalf("the old file was read: %+v", sn)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != string(body) {
		t.Fatalf("queue.json changed: %v %q", err, b)
	}
	if _, err := os.Stat(filepath.Join(r.a.acc.dir, "free-queue.json")); err != nil {
		t.Fatalf("free-queue.json not written: %v", err)
	}
}
