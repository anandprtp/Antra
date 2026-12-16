package main

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/history"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

// shortcut: package-level state keyed by *App (as app_queue.go does) because app.go belongs to
// another task; move it into App when app.go is next edited.
var (
	c7Mu    sync.Mutex
	histors = map[*App]*history.Store{}
)

func (a *App) historyStore() (*history.Store, error) {
	c7Mu.Lock()
	defer c7Mu.Unlock()
	if s := histors[a]; s != nil {
		return s, nil
	}
	acc, err := a.acct()
	if err != nil {
		return nil, err
	}
	s := history.Open(filepath.Join(acc.dir, history.FileName))
	histors[a] = s
	return s, nil
}

// HistoryView is an Entry plus the id the UI sends back.
type HistoryView struct {
	history.Entry
	ID string `json:"id"`
}

func entryID(e history.Entry) string {
	h := sha1.Sum([]byte(e.Date + "\x00" + e.Link + "\x00" + e.Title))
	return hex.EncodeToString(h[:8])
}

// recordHistory is the queue's Finished hook (C7-R11). Never fails the job.
func (a *App) recordHistory(f queue.Finished) {
	s, err := a.historyStore()
	if err != nil {
		return
	}
	// Total counts the rows that ended; rows left by a cancel are not counted.
	_ = s.Add(history.Entry{Date: a.clock().UTC().Format("2006-01-02T15:04:05Z"), Link: f.Link, Title: f.Name, ArtURL: f.Art,
		Total: f.Summary.Done + f.Summary.Skipped + f.Summary.Failed, Done: f.Summary.Done, Failed: f.Summary.Failed,
		Skipped: f.Summary.Skipped, Error: f.FirstErr, Sources: f.Sources, Origin: f.Origin})
}

// History lists finished jobs, newest first.
func (a *App) History() []HistoryView {
	out := []HistoryView{}
	s, err := a.historyStore()
	if err != nil {
		return out
	}
	for _, e := range s.List() {
		out = append(out, HistoryView{Entry: e, ID: entryID(e)})
	}
	return out
}

func (a *App) ClearHistory() error {
	s, err := a.historyStore()
	if err != nil {
		return err
	}
	return s.Clear()
}

// RequeueHistory returns the link of an entry; the UI opens it in Preview (C7-R11), nothing downloads here.
func (a *App) RequeueHistory(id string) (string, error) {
	for _, v := range a.History() {
		if v.ID == id {
			if v.Link == "" {
				return "", errors.New("that entry has no link to open")
			}
			return v.Link, nil
		}
	}
	return "", errors.New("that entry is gone")
}
