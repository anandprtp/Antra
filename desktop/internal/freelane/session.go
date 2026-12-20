package freelane

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Session is the free-lane access token, kept in session.json (0600).
type Session struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	DeviceID  string `json:"device_id"`
}

// Store keeps session.json and at.json (the website token) in one directory.
type Store struct{ dir string }

func NewStore(dir string) *Store { return &Store{dir: dir} }

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

// Load returns ErrSignedOut when there is no usable session (missing or corrupt file).
func (s *Store) Load() (Session, error) {
	var sess Session
	b, err := os.ReadFile(s.path("session.json"))
	if errors.Is(err, os.ErrNotExist) {
		return sess, ErrSignedOut
	}
	if err != nil {
		return sess, err
	}
	if json.Unmarshal(b, &sess) != nil || sess.Token == "" {
		return Session{}, ErrSignedOut
	}
	return sess, nil
}

func (s *Store) Save(sess Session) error { return s.write("session.json", sess) }

// Clear removes session.json only; the device key and at.json stay.
func (s *Store) Clear() error {
	if err := os.Remove(s.path("session.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) SaveAT(token string) error {
	return s.write("at.json", map[string]string{"at_token": token})
}

func (s *Store) LoadAT() (string, error) {
	var v struct {
		AT string `json:"at_token"`
	}
	b, err := os.ReadFile(s.path("at.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrSignedOut
	}
	if err != nil {
		return "", err
	}
	if json.Unmarshal(b, &v) != nil || v.AT == "" {
		return "", ErrSignedOut
	}
	return v.AT, nil
}

// Username is the website account name carried in at.json's token ("at_" + base64url(JSON payload) + "." + sig),
// for display only: the payload is not verified here (the server does that). "" when unknown.
func (s *Store) Username() string {
	at, err := s.LoadAT()
	if err != nil {
		return ""
	}
	body, _, ok := strings.Cut(strings.TrimPrefix(at, "at_"), ".")
	if !ok || len(body) > 4096 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(body, "="))
	var p struct {
		Usr string `json:"usr"`
	}
	if err != nil || json.Unmarshal(raw, &p) != nil {
		return ""
	}
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, p.Usr))
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	return name
}

// write is atomic (temp file + rename) and 0600: these files hold secrets.
func (s *Store) write(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp := s.path(name + ".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path(name)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
