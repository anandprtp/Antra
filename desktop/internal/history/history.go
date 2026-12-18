// Package history keeps the finished-download list (C7-R11): newest first, capped, saved atomically.
package history

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
)

var readFile = os.ReadFile // a seam for tests

// FileName is the free app's history file; the old app's history.json can share the folder on macOS, so it is never touched.
const FileName = "free-history.json"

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
	path    string
	mu      sync.Mutex
	list    []Entry
	readErr error
}

// Open reads path. A corrupt file is kept as path+".corrupt" and the list starts empty.
// A read error (a lock, a sharing violation) is remembered: writes retry the read and are refused
// until it works, so the real file is never replaced by an empty list.
func Open(path string) *Store {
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
	if err := json.Unmarshal(b, &s.list); err != nil {
		_ = os.Rename(s.path, s.path+".corrupt")
		s.list = nil
	}
}

// readyLocked retries a failed read and says whether the store may write.
func (s *Store) readyLocked() error {
	if s.readErr != nil {
		s.load()
	}
	if s.readErr != nil {
		return fmt.Errorf("the history file could not be read: %w", s.readErr)
	}
	return nil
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

// Add puts e first. If the write fails the list in memory is still updated.
func (s *Store) Add(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readyLocked(); err != nil {
		return err
	}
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
	s.readErr = nil // clearing is the user's wish; the old file goes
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
	if err := s.readyLocked(); err != nil {
		return 0, err
	}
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
