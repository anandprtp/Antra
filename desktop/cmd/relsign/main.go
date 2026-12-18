// relsign makes the release key and the signed update manifest (docs/UPDATES.md).
//
//	go run ./cmd/relsign keygen -out <file outside the repo>
//	    Writes a new private key (base64 seed, mode 0600) and prints only the PUBLIC key, for internal/selfupdate/key.go.
//	go run ./cmd/relsign manifest -version 3.0.1 -out dist windows/amd64=path/Antra.exe linux/amd64=path/Antra-Linux.AppImage ...
//	    Reads the private key from $ANTRA_RELEASE_SIGNING_KEY, writes dist/latest.json and dist/latest.json.sig, and
//	    checks the result verifies with the public key compiled into the app (-any-key: skip that, for local tests).
//	go run ./cmd/relsign pubkey   prints the public key of $ANTRA_RELEASE_SIGNING_KEY (to compare with key.go)
//
// The private key is never printed.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/selfupdate"
)

const keyEnv = "ANTRA_RELEASE_SIGNING_KEY"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "relsign:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New("usage: relsign keygen|manifest|pubkey ...")
	}
	switch args[0] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
		path := fs.String("out", "", "private key file to create (outside the repository)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return keygen(*path, out)
	case "pubkey":
		priv, err := loadKey(getenv(keyEnv))
		if err != nil {
			return err
		}
		fmt.Fprintln(out, base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
		return nil
	case "manifest":
		fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
		version := fs.String("version", "", "release version, MAJOR.MINOR.PATCH")
		dir := fs.String("out", ".", "folder for latest.json and latest.json.sig")
		anyKey := fs.Bool("any-key", false, "do not require the app's compiled-in public key (local tests only)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		priv, err := loadKey(getenv(keyEnv))
		if err != nil {
			return err
		}
		pub := priv.Public().(ed25519.PublicKey)
		if !*anyKey {
			app, err := selfupdate.ParseKey(selfupdate.PublicKey)
			if err != nil {
				return errors.New("internal/selfupdate/key.go has no public key: run keygen and paste it there")
			}
			if !bytes.Equal(app, pub) {
				return fmt.Errorf("$%s does not match the public key in internal/selfupdate/key.go", keyEnv)
			}
		}
		return manifest(priv, pub, *version, *dir, fs.Args(), out)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func keygen(path string, out io.Writer) error {
	if path == "" {
		return errors.New("keygen needs -out <file>")
	}
	if inRepo(path) {
		return errors.New("refusing to write the private key inside a git checkout; choose a path outside it")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cannot create %s (it must not exist yet): %w", path, err)
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintf(out, "Private key written to %s (keep it secret; it is not shown here).\n", path)
	fmt.Fprintf(out, "Public key (paste into desktop/internal/selfupdate/key.go, PublicKey):\n%s\n", base64.StdEncoding.EncodeToString(pub))
	fmt.Fprintf(out, "Then add the file's single line as the GitHub Actions secret %s.\n", keyEnv)
	return nil
}

// inRepo: path's folder, or one above it, holds a .git entry.
func inRepo(path string) bool {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return true
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

func loadKey(s string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("$%s is missing or not a base64 Ed25519 seed", keyEnv)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func manifest(priv ed25519.PrivateKey, pub ed25519.PublicKey, version, dir string, pairs []string, out io.Writer) error {
	if _, ok := selfupdate.ParseVersion(version); !ok {
		return fmt.Errorf("version %q is not a stable MAJOR.MINOR.PATCH (pre-releases get no manifest)", version)
	}
	m := selfupdate.Manifest{Version: strings.TrimPrefix(version, "v"), Assets: map[string]selfupdate.Asset{}}
	sort.Strings(pairs)
	for _, p := range pairs {
		platform, file, ok := strings.Cut(p, "=")
		if !ok || strings.Count(platform, "/") != 1 {
			return fmt.Errorf("want os/arch=file, got %q", p)
		}
		sum, size, err := hashFile(file)
		if err != nil {
			return err
		}
		m.Assets[platform] = selfupdate.Asset{Name: filepath.Base(file), SHA256: sum, Size: size}
	}
	if len(m.Assets) == 0 {
		return errors.New("no assets given")
	}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	sig := selfupdate.Sign(priv, body)
	if _, err := selfupdate.Verify(pub, body, sig); err != nil { // the app's own check, before anything is uploaded
		return fmt.Errorf("manifest does not verify: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "latest.json"), body, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "latest.json.sig"), sig, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "latest.json for %s: %d platform(s), signed\n", m.Version, len(m.Assets))
	return nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
