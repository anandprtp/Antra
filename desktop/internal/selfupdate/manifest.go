// Package selfupdate keeps the free app current from the public repo's GitHub Releases.
//
// Trust does not come from GitHub. Every release carries latest.json (the version and, per platform, an asset
// name, its sha256 and its size) and latest.json.sig, a detached Ed25519 signature over the exact bytes of
// latest.json, made in CI with the release key (a GitHub Actions secret). The public half is compiled in (key.go).
// The app installs a file only when the manifest verifies, its version is a plain MAJOR.MINOR.PATCH strictly newer
// than the running one, and the downloaded bytes match the signed size and sha256. docs/UPDATES.md.
package selfupdate

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Manifest is latest.json.
type Manifest struct {
	Version string           `json:"version"` // plain MAJOR.MINOR.PATCH, no "v"
	Assets  map[string]Asset `json:"assets"`  // by GOOS/GOARCH: windows/amd64, darwin/arm64, darwin/amd64, linux/amd64
}

// Asset is one platform's file in the same release: a plain file name (the URL is built from the release's tag).
type Asset struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Every failure the updater can meet. The app maps each to plain copy; none of these texts reach the user.
var (
	ErrOff        = errors.New("selfupdate: off in this build")
	ErrOffline    = errors.New("selfupdate: release not reachable")
	ErrRateLimit  = errors.New("selfupdate: rate limited")
	ErrNoRelease  = errors.New("selfupdate: no signed release yet")
	ErrSignature  = errors.New("selfupdate: bad signature")
	ErrManifest   = errors.New("selfupdate: bad manifest")
	ErrNoAsset    = errors.New("selfupdate: no file for this platform")
	ErrHost       = errors.New("selfupdate: host not allowed")
	ErrSize       = errors.New("selfupdate: size mismatch")
	ErrChecksum   = errors.New("selfupdate: checksum mismatch")
	ErrCannotSwap = errors.New("selfupdate: cannot replace this install")
)

const (
	MaxManifest = 32 << 10
	MaxSig      = 512
	MaxAsset    = 300 << 20
)

var assetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ParseKey decodes the base64 public key; empty or malformed means the updater is off (fail closed).
func ParseKey(b64 string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, ErrOff
	}
	return ed25519.PublicKey(b), nil
}

// Sign is the release tool's half of Verify: base64 of the Ed25519 signature, one line.
func Sign(priv ed25519.PrivateKey, manifest []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, manifest)) + "\n")
}

// Verify checks sig over the exact manifest bytes first, then parses and validates what was signed.
func Verify(pub ed25519.PublicKey, manifest, sig []byte) (*Manifest, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, ErrOff
	}
	if len(manifest) > MaxManifest || len(sig) > MaxSig {
		return nil, ErrManifest
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(s) != ed25519.SignatureSize || !ed25519.Verify(pub, manifest, s) {
		return nil, ErrSignature
	}
	var m Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, ErrManifest
	}
	if _, ok := ParseVersion(m.Version); !ok || len(m.Assets) == 0 {
		return nil, ErrManifest
	}
	for _, a := range m.Assets {
		h, err := hex.DecodeString(a.SHA256)
		if !assetName.MatchString(a.Name) || err != nil || len(h) != sha256.Size || a.Size <= 0 || a.Size > MaxAsset {
			return nil, ErrManifest
		}
	}
	return &m, nil
}

// ParseVersion accepts only a stable release: MAJOR.MINOR.PATCH, digits only, an optional leading "v".
// A pre-release ("3.1.0-rc.1") or build suffix is refused, so the updater never offers one.
func ParseVersion(s string) ([3]int, bool) {
	var v [3]int
	p := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(p) != 3 {
		return v, false
	}
	for i, n := range p {
		if n == "" || len(n) > 5 || strings.Trim(n, "0123456789") != "" || (len(n) > 1 && n[0] == '0') {
			return v, false
		}
		v[i], _ = strconv.Atoi(n)
	}
	return v, true
}

// Current parses the running build's version. A release candidate ("3.0.0-rc.1") counts as just below its
// release; dev and CI builds ("-dev", "0.0.0-ci") never update themselves (ok=false).
func Current(s string) (v [3]int, pre bool, ok bool) {
	core, suffix, has := strings.Cut(s, "-")
	if v, ok = ParseVersion(core); !ok || v == [3]int{} {
		return v, false, false
	}
	if has && (suffix == "" || strings.Contains(suffix, "dev") || strings.Contains(suffix, "ci")) {
		return v, false, false
	}
	return v, has, true
}

// Newer: candidate (a stable version) is strictly newer than current. Never a downgrade, never the same version.
func Newer(candidate, current string) bool {
	c, ok := ParseVersion(candidate)
	if !ok {
		return false
	}
	r, pre, ok := Current(current)
	if !ok {
		return false
	}
	for i := range c {
		if c[i] != r[i] {
			return c[i] > r[i]
		}
	}
	return pre // 3.0.0 replaces 3.0.0-rc.2
}
