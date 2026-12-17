package main

import (
	"os"
	"path/filepath"

	"github.com/anandprtp/Antra/desktop/internal/history"
	"testing"
	"time"
)

func TestFinishedJobRecordsHistory(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	rv := r.run(t, 0, 1)
	waitQueue(t, r)
	h := r.a.History()
	if len(h) != 1 || h[0].Title != rv.Title || h[0].Done != 2 || h[0].Total != 2 || h[0].ID == "" {
		t.Fatalf("%+v", h)
	}
	// every download comes from a preview, so its entry keeps the pasted link and Open again works (Task 13 seam)
	if l, err := r.a.RequeueHistory(h[0].ID); err != nil || l != "https://www.deezer.com/album/5" {
		t.Fatalf("requeue: %q %v", l, err)
	}
	if _, err := r.a.RequeueHistory("nope"); err == nil {
		t.Fatal("unknown id accepted")
	}
	if err := r.a.ClearHistory(); err != nil || len(r.a.History()) != 0 {
		t.Fatal("clear")
	}
}

func TestAutoSyncTickFiresOnce(t *testing.T) {
	r := newRig(t)
	r.setLib(t)
	s := r.a.Settings()
	s.AutoSyncEnabled, s.AutoSyncHour, s.AutoSyncMinute, s.AutoSyncDays = true, 3, 0, 127
	if err := r.a.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 14, 3, 0, 5, 0, time.UTC)
	if !r.a.autoSyncTick(at) || r.a.autoSyncTick(at.Add(30*time.Second)) {
		t.Fatal("want one fire in the minute")
	}
	if res := r.a.AutoSyncStatus(); res.Playlists == nil {
		t.Fatal("status needs a non-nil list")
	}
	// the UI toasts only scheduled runs (a Sync now shows its own result)
	for end := time.Now().Add(5 * time.Second); r.a.AutoSyncStatus().At == ""; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the scheduled run never finished")
		}
	}
	if !r.a.AutoSyncStatus().Scheduled {
		t.Fatal("scheduled run not marked")
	}
	sched := r.a.AutoSyncStatus()
	if r.a.RunAutoSync().Scheduled || r.a.AutoSyncStatus().Scheduled {
		t.Fatal("a manual run marked scheduled")
	}
	// a Sync now before the UI's next poll must not hide the scheduled run from the toast (fix round 1)
	if got := r.a.AutoSyncScheduled(); !got.Scheduled || got.At != sched.At {
		t.Fatalf("scheduled result lost after Sync now: %+v (want At %s)", got, sched.At)
	}
}

func TestHistoryUsesFreeFileAndLeavesOldOne(t *testing.T) {
	r := newRig(t)
	s, err := r.a.historyStore()
	if err != nil {
		t.Fatal(err)
	}
	dir := r.a.acc.dir
	old := filepath.Join(dir, "history.json")
	os.WriteFile(old, []byte("OLD APP"), 0o600)
	if err := s.Add(history.Entry{Date: "d", Link: "l"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, history.FileName)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(old); string(b) != "OLD APP" {
		t.Fatalf("old app's history.json touched: %q", b)
	}
	r.a.ClearHistory()
	if b, _ := os.ReadFile(old); string(b) != "OLD APP" {
		t.Fatal("clear touched the old file")
	}
}
