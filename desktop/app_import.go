package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/legacycfg"
	"github.com/anandprtp/Antra/desktop/internal/secrets"
)

// importMerge runs merge under the open tracked or history store's lock (the store re-reads the file
// after), or, when that store is not open, under c7Mu so it cannot open mid-merge with the old list.
// It never opens a store itself: opening renames an unreadable file, and the import leaves that alone.
func (a *App) importMerge(tracked bool, merge func() error) error {
	c7Mu.Lock()
	var s interface{ WithFile(func() error) error }
	if t := trackeds[a]; tracked && t != nil {
		s = t
	} else if h := histors[a]; !tracked && h != nil {
		s = h
	}
	if s == nil {
		defer c7Mu.Unlock()
		return merge()
	}
	c7Mu.Unlock()
	return s.WithFile(merge)
}

// legacyDir is where the old app's files live; tests point it at a temp dir.
var legacyDir = func() string { return legacycfg.Dir(runtime.GOOS, os.Getenv) }

// ImportOffer says what an import from the old Python app could bring over.
type ImportOffer struct {
	Available   bool // an old config.json or history.json exists
	HasSettings bool
	HasHistory  bool
	HasTracked  bool
	HasAccounts bool
	Already     bool // imported.json exists: do not offer it again by itself
}

// ImportReport counts what was imported. Err is set when any step failed; the counts say what was still written.
type ImportReport struct {
	Settings, History, Tracked int
	Accounts                   []string
	AppPrefs                   legacycfg.AppPrefs
	Err                        string
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// ImportAvailable reads the old files without changing anything.
func (a *App) ImportAvailable() ImportOffer {
	dir := legacyDir()
	var o ImportOffer
	if dir == "" {
		return o
	}
	o.Available = exists(filepath.Join(dir, "config.json")) || exists(filepath.Join(dir, "history.json"))
	if st, err := a.acct(); err == nil {
		o.Already = exists(filepath.Join(st.dir, "imported.json"))
	}
	if old, err := legacycfg.Read(dir); err == nil {
		o.HasSettings, o.HasHistory, o.HasTracked = len(old.Settings) > 0, len(old.History) > 0, len(old.Tracked) > 0
		o.HasAccounts = old.SpDC != "" || old.AppleUserToken != "" || old.AppleDevToken != ""
	}
	return o
}

// ImportOld copies the importable parts of the old app's files. The old files are never touched. An
// existing settings.json is kept unless overwriteSettings is true.
func (a *App) ImportOld(overwriteSettings bool) (rep ImportReport) {
	defer func() {
		if rep.Err != "" {
			log.Printf("[import] %s", rep.Err) // the UI shows fixed copy; the detail is here
		}
	}()
	st, err := a.acct()
	if err != nil {
		rep.Err = err.Error()
		return
	}
	dir := legacyDir()
	if dir == "" {
		rep.Err = "the old Antra folder was not found"
		return
	}
	old, err := legacycfg.Read(dir)
	if err != nil {
		rep.Err = err.Error()
		return
	}
	if !old.HasConfig && !old.HasHistory {
		rep.Err = "the old Antra folder was not found"
		return
	}
	var errs []error
	rep.AppPrefs = old.AppPrefs
	sp := filepath.Join(st.dir, "settings.json")
	if len(old.Settings) > 0 && (overwriteSettings || !exists(sp)) {
		if n, err := a.importSettings(sp, old.Settings); err != nil {
			errs = append(errs, err)
		} else {
			rep.Settings = n
		}
	}
	sec := secrets.Open(st.dir)
	for _, c := range []struct{ name, label, v string }{
		{"spotify_sp_dc", "spotify", old.SpDC}, {"apple_user_token", "apple", old.AppleUserToken}, {"apple_dev_token", "apple", old.AppleDevToken},
	} {
		if c.v == "" || sec.Has(c.name) { // a connection made in this app is never replaced, even by "Bring everything over"
			continue
		}
		if err := sec.Set(c.name, c.v); err != nil {
			errs = append(errs, err)
			continue
		}
		if len(rep.Accounts) == 0 || rep.Accounts[len(rep.Accounts)-1] != c.label {
			rep.Accounts = append(rep.Accounts, c.label)
		}
	}
	// The merges run under each store's own lock and the store re-reads the file after, so a history or
	// tracked write already running (recordHistory, auto-sync) cannot write its old list over the import.
	var err1, err2 error
	err1 = a.importMerge(true, func() (err error) {
		rep.Tracked, err = mergeFile(filepath.Join(st.dir, "tracked.json"), old.Tracked, []string{"url"}, 0)
		return err
	})
	for i := range old.History {
		if old.History[i].Origin == "" {
			old.History[i].Origin = "import"
		}
	}
	err2 = a.importMerge(false, func() (err error) {
		rep.History, err = mergeFile(filepath.Join(st.dir, historyFile), old.History, []string{"date", "url"}, 500)
		return err
	})
	errs = append(errs, err1, err2)
	if err := errors.Join(errs...); err != nil {
		rep.Err = err.Error()
		if rep.Settings == 0 && len(rep.Accounts) == 0 && rep.History == 0 && rep.Tracked == 0 {
			return
		}
	}
	// written also after a partial failure, so the app does not offer (and overwrite) it again by itself
	m, _ := json.Marshal(map[string]any{"at": time.Now().UTC().Format(time.RFC3339), "settings": rep.Settings, "history": rep.History, "tracked": rep.Tracked})
	if err := writeNew(filepath.Join(st.dir, "imported.json"), m); err != nil && rep.Err == "" {
		rep.Err = err.Error()
	}
	return
}

// importSettings overlays the mapped old keys on the current (or default) settings and writes the
// normalized result. It returns how many old keys were applied.
func (a *App) importSettings(path string, old map[string]any) (int, error) {
	base := defaultSettings()
	if exists(path) {
		base = a.Settings()
	}
	b, _ := json.Marshal(base)
	merged := map[string]any{}
	json.Unmarshal(b, &merged)
	n := 0
	for k, v := range old {
		if k == "library" {
			if s, _ := v.(string); !filepath.IsAbs(s) { // the old folder setting must be a full path to be useful
				continue
			}
		}
		merged[k] = v
		n++
	}
	mb, _ := json.Marshal(merged)
	var s Settings
	if err := json.Unmarshal(mb, &s); err != nil { // normalizes; wrongly typed values keep their defaults
		return 0, err
	}
	out, err := json.Marshal(s)
	if err != nil {
		return 0, err
	}
	return n, writeNew(path, out)
}

// historyFile must equal Task 5's history file name: the old app's history.json lives in the same
// folder on macOS and Linux-style layouts, so the free app keeps its own name.
const historyFile = "free-history.json"

// oldAppFiles are the names the old app writes in its data folder (antra-wails getAppDataDir users).
// The import never writes one of them, whichever folder it targets.
var oldAppFiles = []string{"config.json", "history.json", "queue.json", "endpoint_manifest_cache.json", "support_status.json", "support_status_cache.json"}

func writeNew(path string, b []byte) error {
	if slices.Contains(oldAppFiles, strings.ToLower(filepath.Base(path))) {
		return errors.New("refusing to write the old app's " + filepath.Base(path))
	}
	return fsutil.WriteAtomic(path, b)
}

// mergeFile appends the items whose key (the named JSON fields joined) is not already in the JSON
// array at path (existing first, kept as raw objects so unknown fields survive), capping at max
// (0 = no cap), and returns how many were added. An unreadable existing file is left alone.
func mergeFile[T any](path string, add []T, keyFields []string, max int) (int, error) {
	if len(add) == 0 {
		return 0, nil
	}
	var cur []map[string]json.RawMessage
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &cur); err != nil {
			return 0, errors.New(filepath.Base(path) + " exists but is unreadable; left alone")
		}
	}
	key := func(m map[string]json.RawMessage) string {
		var k []string
		for _, f := range keyFields {
			k = append(k, string(m[f]))
		}
		return strings.Join(k, "\x00")
	}
	seen := map[string]bool{}
	for _, c := range cur {
		seen[key(c)] = true
	}
	n := 0
	for _, x := range add {
		b, _ := json.Marshal(x)
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if k := key(m); !seen[k] && (max == 0 || len(cur) < max) {
			seen[k] = true
			cur = append(cur, m)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return 0, err
	}
	return n, writeNew(path, b)
}
