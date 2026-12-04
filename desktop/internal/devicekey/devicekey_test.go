package devicekey

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const wantSig = "HJ906BUwESv3z-LB6lFZvbeT-Jpfqa0F5wTsVyYMWMXCm989MASTXWxkjkdWwzC87JlHAjkgp3wg4i_dcxnzCw"

func seedKey() *Key {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i)
	}
	return &Key{priv: ed25519.NewKeyFromSeed(seed)}
}

func TestCreateAndReload(t *testing.T) {
	dir := t.TempDir()
	k, created, err := LoadOrCreate(dir)
	if err != nil || !created {
		t.Fatalf("create: %v %v", created, err)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(filepath.Join(dir, "device.key"))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode())
		}
	}
	k2, created, err := LoadOrCreate(dir)
	if err != nil || created || k2.PublicB64() != k.PublicB64() {
		t.Fatalf("reload: %v %v", created, err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(k.PublicB64())
	if err != nil || len(raw) != 32 {
		t.Fatalf("public key %v len %d", err, len(raw))
	}
}

func TestCorruptFile(t *testing.T) {
	for _, bad := range []string{"not base64 !!", base64.RawURLEncoding.EncodeToString([]byte("short"))} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "device.key"), []byte(bad), 0o600)
		k, created, err := LoadOrCreate(dir)
		if err != nil || !created || k == nil {
			t.Fatalf("%q: %v %v", bad, created, err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "device.key.corrupt"))
		if err != nil || string(got) != bad {
			t.Fatalf("corrupt copy missing: %v", err)
		}
	}
}

func TestSignVector(t *testing.T) {
	k := seedKey()
	sig := k.Sign("get", "/go/v1/free/me", 1700000000)
	if sig != wantSig {
		t.Fatalf("sig %s", sig)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(sig)
	if !ed25519.Verify(k.priv.Public().(ed25519.PublicKey), []byte("GET\n/go/v1/free/me\n1700000000"), raw) {
		t.Fatal("verify")
	}
}

func TestSignQueryAsGiven(t *testing.T) {
	k := seedKey()
	p := "/go/v1/free/ids?isrc=X&with=apple"
	raw, _ := base64.RawURLEncoding.DecodeString(k.Sign("GET", p, 5))
	if !ed25519.Verify(k.priv.Public().(ed25519.PublicKey), []byte("GET\n"+p+"\n5"), raw) {
		t.Fatal("query not signed as given")
	}
}

func TestReset(t *testing.T) {
	dir := t.TempDir()
	k, _, _ := LoadOrCreate(dir)
	if err := Reset(dir); err != nil {
		t.Fatal(err)
	}
	k2, created, _ := LoadOrCreate(dir)
	if !created || k2.PublicB64() == k.PublicB64() {
		t.Fatal("reset did not give a new key")
	}
	if err := Reset(t.TempDir()); err != nil {
		t.Fatalf("reset of missing file: %v", err)
	}
}

func TestMismatchedPublicHalf(t *testing.T) {
	dir := t.TempDir()
	seed := make([]byte, 32)
	bad := make([]byte, 64)
	copy(bad, seed)
	copy(bad[32:], make([]byte, 32)) // wrong public half
	enc := base64.RawURLEncoding.EncodeToString(bad)
	os.WriteFile(filepath.Join(dir, "device.key"), []byte(enc), 0o600)
	k, created, err := LoadOrCreate(dir)
	if err != nil || !created || k == nil {
		t.Fatalf("%v %v", created, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "device.key.corrupt")); err != nil || string(got) != enc {
		t.Fatalf("corrupt copy missing: %v", err)
	}
}
