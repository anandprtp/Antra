// Package secrets keeps the user's own service credentials (C7-R3): one file per
// allow-listed name, mode 0600, in the app data dir. Values are registered with
// applog so they never reach a log line, and HostGuard keeps them on their own hosts.
package secrets

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/applog"
)

// Names is the allow list: nothing else can be stored.
var Names = []string{"spotify_sp_dc", "apple_user_token", "apple_dev_token"}

var ErrHostNotAllowed = errors.New("secrets: host not allowed for a credential")

// Store is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
}

// Open uses dir (created on the first Set) and registers values already on disk for redaction.
func Open(dir string) *Store {
	s := &Store{dir: dir}
	for _, n := range Names {
		applog.RegisterSecret(s.Get(n))
	}
	return s
}

func known(name string) bool {
	for _, n := range Names {
		if n == name {
			return true
		}
	}
	return false
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name+".secret") }

// Get is "" for an unknown name, a missing file or an unreadable one.
func (s *Store) Get(name string) string {
	if !known(name) {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path(name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s *Store) Has(name string) bool { return s.Get(name) != "" }

// Set writes v atomically with mode 0600.
func (s *Store) Set(name, v string) error {
	if !known(name) {
		return fmt.Errorf("secrets: unknown name %q", name)
	}
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, "\r\n") {
		return errors.New("secrets: empty or multi-line value")
	}
	applog.RegisterSecret(v) // before any write error could be logged with it
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, name+".*.tmp") // CreateTemp makes the file 0600
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.WriteString(v)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		for attempt := 0; ; attempt++ { // Windows: a scanner may hold the target briefly
			err = os.Rename(tmp, s.path(name))
			if err == nil || runtime.GOOS != "windows" || attempt == 4 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// Clear deletes the value; a missing file is not an error.
func (s *Store) Clear(name string) error {
	if !known(name) {
		return fmt.Errorf("secrets: unknown name %q", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

type guard struct {
	next    http.RoundTripper
	hosts   map[string]bool // bare names: https, port 443 only
	origins map[string]bool // "scheme://host:port" entries, matched exactly (tests, dev overrides)
}

// HostGuard refuses, before dialling, any request that is not on the allow list
// (checked on every redirect hop, since the client calls RoundTrip per hop). A bare
// name allows https on the default port only; an entry with "://" is an exact origin.
func HostGuard(next http.RoundTripper, allowed ...string) http.RoundTripper {
	g := guard{next: next, hosts: map[string]bool{}, origins: map[string]bool{}}
	for _, h := range allowed {
		if strings.Contains(h, "://") {
			g.origins[strings.ToLower(h)] = true
		} else {
			g.hosts[strings.ToLower(h)] = true
		}
	}
	return g
}

func (g guard) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL
	port := u.Port()
	ok := g.origins[strings.ToLower(u.Scheme+"://"+u.Host)] ||
		(u.Scheme == "https" && (port == "" || port == "443") && g.hosts[strings.ToLower(u.Hostname())])
	if !ok {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, ErrHostNotAllowed
	}
	return g.next.RoundTrip(r)
}
