// Package history keeps the finished-download list (C7-R11): newest first, capped, saved atomically.
package history

import (
	"encoding/json"
	"errors"
	"os"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
)

// Cap is the most entries kept (Known Issue "History is unbounded").
const Cap = 500

// Entry is one finished job. The JSON names are the old app's HistoryItem names (plus origin),
// so an imported history.json reads without a key map.
type Entry struct {
	Date    string         `json:"date"`
	Link    string         `json:"url"`
	Title   string         `json:"title,omitempty"`
	ArtURL  string         `json:"artwork_url,omitempty"`
	Total   int            `json:"total"`
	Done    int            `json:"downloaded"`
	Failed  int            `json:"failed"`
	Skipped int            `json:"skipped"`
	Error   string         `json:"error,omitempty"`
	Sources map[string]int `json:"sources"`
	Origin  string         `json:"origin,omitempty"`
}

// Store is safe for concurrent use.
type Store struct {
	path string
	mu   sync.Mutex
	list []Entry
}

// Open reads path. A corrupt file is kept as path+".corrupt" and the list starts empty;
// an unreadable one (locked) is left alone and never overwritten until the next successful read.
func Open(path string) *Store {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	if err := json.Unmarshal(b, &s.list); err != nil {
		_ = os.Rename(path, path+".corrupt")
		s.list = nil
	}
	return s
}

func (s *Store) saveLocked() error {
	if len(s.list) > Cap {
		s.list = s.list[:Cap]
	}
	b, err := json.Marshal(s.list)
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(s.path, b)
}

// Add puts e first. If the write fails the list in memory is still updated.
func (s *Store) Add(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Sources == nil {
		e.Sources = map[string]int{}
	}
	s.list = append([]Entry{e}, s.list...)
	return s.saveLocked()
}

// List returns a copy, newest first.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry{}, s.list...)
}

// Clear empties the list and deletes the file.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = nil
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Import adds old entries (newest first, as the old app stored them) that are not here yet
// (same date and link) after the current ones, and returns how many were added.
func (s *Store) Import(old []Entry) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[[2]string]bool{}
	for _, e := range s.list {
		seen[[2]string{e.Date, e.Link}] = true
	}
	n := 0
	for _, e := range old {
		k := [2]string{e.Date, e.Link}
		if seen[k] {
			continue
		}
		seen[k] = true
		if e.Sources == nil {
			e.Sources = map[string]int{}
		}
		s.list = append(s.list, e)
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
