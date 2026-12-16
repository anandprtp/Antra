package main

import (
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
	if _, err := r.a.RequeueHistory(h[0].ID); err == nil { // jobs added the old way carry no link: refused, not a crash
		t.Fatal("empty link accepted")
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
}
