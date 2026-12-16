package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
)

const (
	cacheTTL  = 3 * 24 * time.Hour // Python CACHE_TTL_SECONDS
	cacheMax  = 2 << 20
	cacheFile = "discover_cache.json"
)

type cacheEntry struct {
	At       int64           `json:"at"`
	Discover *DiscoverResult `json:"discover,omitempty"`
	Genres   []Genre         `json:"genres,omitempty"`
}

var cacheMu sync.Mutex

// loadCache reads the cache; a corrupt file is kept as .corrupt and treated as empty.
func loadCache(dir string) map[string]cacheEntry {
	m := map[string]cacheEntry{}
	if dir == "" {
		return m
	}
	p := filepath.Join(dir, cacheFile)
	b, err := os.ReadFile(p)
	if err != nil {
		return m
	}
	if json.Unmarshal(b, &m) != nil || m == nil {
		os.Rename(p, p+".corrupt")
		return map[string]cacheEntry{}
	}
	return m
}

func cacheGet(dir, key string, now time.Time) (cacheEntry, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	e, ok := loadCache(dir)[key]
	if !ok || now.Sub(time.Unix(e.At, 0)) >= cacheTTL || e.At > now.Add(time.Hour).Unix() {
		return cacheEntry{}, false
	}
	return e, true
}

// cachePut stores one entry, dropping expired ones and then the oldest until the file fits 2 MiB.
func cachePut(dir, key string, e cacheEntry, now time.Time) {
	if dir == "" {
		return
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	m := loadCache(dir)
	m[key] = e
	for k, v := range m {
		if now.Sub(time.Unix(v.At, 0)) >= cacheTTL {
			delete(m, k)
		}
	}
	for {
		b, err := json.Marshal(m)
		if err != nil {
			return
		}
		if len(b) <= cacheMax || len(m) <= 1 {
			if len(b) <= cacheMax {
				fsutil.WriteAtomic(filepath.Join(dir, cacheFile), b)
			}
			return
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return m[keys[i]].At < m[keys[j]].At })
		delete(m, keys[0])
	}
}
