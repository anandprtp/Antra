package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/selfupdate"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestManifestSignsAndVerifies(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	seed := base64.StdEncoding.EncodeToString(priv.Seed())
	dir := t.TempDir()
	exe := filepath.Join(dir, "Antra.exe")
	os.WriteFile(exe, []byte("build"), 0o644)
	var out bytes.Buffer
	if err := run([]string{"manifest", "-any-key", "-version", "3.0.1", "-out", dir, "windows/amd64=" + exe}, &out, env(map[string]string{keyEnv: seed})); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), seed) {
		t.Fatal("private key printed")
	}
	body, _ := os.ReadFile(filepath.Join(dir, "latest.json"))
	sig, _ := os.ReadFile(filepath.Join(dir, "latest.json.sig"))
	m, err := selfupdate.Verify(priv.Public().(ed25519.PublicKey), body, sig)
	if err != nil || m.Version != "3.0.1" || m.Assets["windows/amd64"].Name != "Antra.exe" || m.Assets["windows/amd64"].Size != 5 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestManifestRefuses(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	seed := base64.StdEncoding.EncodeToString(priv.Seed())
	dir := t.TempDir()
	exe := filepath.Join(dir, "Antra.exe")
	os.WriteFile(exe, []byte("build"), 0o644)
	for name, c := range map[string]struct {
		args []string
		env  map[string]string
	}{
		"pre-release":       {[]string{"manifest", "-any-key", "-version", "3.1.0-rc.1", "-out", dir, "windows/amd64=" + exe}, map[string]string{keyEnv: seed}},
		"no key":            {[]string{"manifest", "-any-key", "-version", "3.0.1", "-out", dir, "windows/amd64=" + exe}, nil},
		"bad key":           {[]string{"manifest", "-any-key", "-version", "3.0.1", "-out", dir, "windows/amd64=" + exe}, map[string]string{keyEnv: "abc"}},
		"no assets":         {[]string{"manifest", "-any-key", "-version", "3.0.1", "-out", dir}, map[string]string{keyEnv: seed}},
		"missing file":      {[]string{"manifest", "-any-key", "-version", "3.0.1", "-out", dir, "windows/amd64=" + exe + ".nope"}, map[string]string{keyEnv: seed}},
		"key not the app's": {[]string{"manifest", "-version", "3.0.1", "-out", dir, "windows/amd64=" + exe}, map[string]string{keyEnv: seed}},
	} {
		if err := run(c.args, &bytes.Buffer{}, env(c.env)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestKeygen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.key")
	var out bytes.Buffer
	if err := keygen(path, &out); err != nil {
		t.Fatal(err)
	}
	line, _ := os.ReadFile(path)
	priv, err := loadKey(string(line))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), strings.TrimSpace(string(line))) {
		t.Fatal("private key printed")
	}
	if !strings.Contains(out.String(), base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))) {
		t.Fatal("public key not printed")
	}
	if keygen(path, &out) == nil {
		t.Fatal("overwrote an existing key")
	}
	wd, _ := os.Getwd() // inside this repository
	if keygen(filepath.Join(wd, "x.key"), &out) == nil {
		t.Fatal("wrote a key inside the repository")
	}
}
