package lyrics

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	MaxEntries   = 20000
	syncedTTL    = 90 * 24 * time.Hour
	plainTTL     = 7 * 24 * time.Hour
	negativeTTL  = 3 * 24 * time.Hour
	cacheVersion = 1
)

type entry struct {
	Plain    string `json:"plain,omitempty"`
	Synced   string `json:"synced,omitempty"`
	Provider string `json:"provider,omitempty"`
	At       int64  `json:"at"`
}

// Cache is a small JSON file of finished lookups. A nil *Cache is a no-op.
type Cache struct {
	mu      sync.Mutex
	path    string
	entries map[string]entry
	now     func() time.Time
}

// OpenCache loads path; a missing or corrupt file gives an empty cache.
func OpenCache(path string) *Cache {
	c := &Cache{path: path, entries: map[string]entry{}, now: time.Now}
	var f struct {
		V       int              `json:"v"`
		Entries map[string]entry `json:"entries"`
	}
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &f) == nil && f.Entries != nil {
		c.entries = f.Entries
	}
	return c
}

// Key is isrc:<UPPER>, else ta:<title>|<artist>|<duration/5 s>.
func Key(t meta.Track) string {
	if isrc := strings.ToUpper(strings.TrimSpace(t.ISRC)); isrc != "" {
		return "isrc:" + isrc
	}
	return fmt.Sprintf("ta:%s|%s|%d", strings.ToLower(strings.TrimSpace(t.Title)),
		strings.ToLower(strings.TrimSpace(primaryArtist(t))), t.DurationMs/5000)
}

func primaryArtist(t meta.Track) string {
	if t.Artist != "" {
		return t.Artist
	}
	if len(t.Artists) > 0 {
		return t.Artists[0]
	}
	return ""
}

// Get returns a fresh entry; an expired one is a miss.
func (c *Cache) Get(t meta.Track) (plain, synced, provider string, ok bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, found := c.entries[Key(t)]
	if !found {
		return
	}
	ttl := negativeTTL
	if e.Synced != "" {
		ttl = syncedTTL
	} else if e.Plain != "" {
		ttl = plainTTL
	}
	if c.now().Sub(time.Unix(e.At, 0)) > ttl {
		return
	}
	return e.Plain, e.Synced, e.Provider, true
}

// set stores in memory and evicts the oldest entry above the cap.
func (c *Cache) set(key string, e entry) {
	c.entries[key] = e
	if len(c.entries) <= MaxEntries {
		return
	}
	oldest, at := "", int64(1<<62)
	for k, v := range c.entries {
		if v.At < at {
			oldest, at = k, v.At
		}
	}
	delete(c.entries, oldest)
}

// Put stores a result and rewrites the file (errors are ignored: a cache never fails a track).
// shortcut: the whole file is rewritten per Put; batch the writes if a 20k cache gets slow.
func (c *Cache) Put(t meta.Track, plain, synced, provider string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.set(Key(t), entry{plain, synced, provider, c.now().Unix()})
	if c.path == "" {
		return
	}
	b, err := json.Marshal(map[string]any{"v": cacheVersion, "entries": c.entries})
	if err == nil {
		_ = writeAtomic(c.path, b)
	}
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".lyrics-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
