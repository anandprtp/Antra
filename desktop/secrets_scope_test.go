package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestSecretReadsConfined (Task 13 sweep): only the My Library code reads a stored credential.
// Allowed: internal/secrets, internal/mylib, internal/podcast, internal/legacycfg and app_mylibrary.go.
// app_import.go may open the store to write what it imports (Set/Has), never to read a value back.
func TestSecretReadsConfined(t *testing.T) {
	allowed := []string{"internal/secrets/", "internal/mylib/", "internal/podcast/", "internal/legacycfg/", "app_mylibrary.go"}
	open := regexp.MustCompile(`secrets\.Open\(`)
	read := regexp.MustCompile(`\.Get\(\s*(sec[A-Z]\w*|"(spotify_sp_dc|apple_user_token|apple_dev_token)")\s*\)`)
	n := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() {
			if p == "frontend" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		n++
		for _, a := range allowed {
			if strings.HasPrefix(p, a) {
				return nil
			}
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if read.Match(b) {
			t.Errorf("%s reads a stored credential", p)
		}
		if open.Match(b) && p != "app_import.go" {
			t.Errorf("%s opens the secrets store", p)
		}
		return nil
	})
	if err != nil || n < 50 {
		t.Fatalf("walk: %v (%d files)", err, n)
	}
}
