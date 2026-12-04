// Package devicekey holds the Ed25519 key that signs every gateway request.
package devicekey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const fileName = "device.key"

var b64 = base64.RawURLEncoding

// Key is the device signing key.
type Key struct{ priv ed25519.PrivateKey }

// LoadOrCreate reads dir/device.key; a missing or corrupt file gives a fresh key
// (a corrupt one is kept as device.key.corrupt).
func LoadOrCreate(dir string) (*Key, bool, error) {
	path := filepath.Join(dir, fileName)
	data, err := os.ReadFile(path)
	if err == nil {
		if raw, derr := b64.DecodeString(strings.TrimSpace(string(data))); derr == nil && len(raw) == ed25519.PrivateKeySize {
			// the stored public half must match the seed, else signatures never verify
			priv := ed25519.PrivateKey(raw)
			if bytes.Equal(ed25519.NewKeyFromSeed(priv.Seed()), raw) {
				return &Key{priv: priv}, false, nil
			}
		}
		if err := os.WriteFile(path+".corrupt", data, 0o600); err != nil {
			return nil, false, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b64.EncodeToString(priv)), 0o600); err != nil {
		return nil, false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return nil, false, err
	}
	return &Key{priv: priv}, true, nil
}

// PublicB64 is the raw 32-byte public key, base64url without padding.
func (k *Key) PublicB64() string { return b64.EncodeToString(k.priv.Public().(ed25519.PublicKey)) }

// Sign signs METHOD\npathQS\nts and returns base64url without padding.
func (k *Key) Sign(method, pathQS string, ts int64) string {
	msg := strings.ToUpper(method) + "\n" + pathQS + "\n" + strconv.FormatInt(ts, 10)
	return b64.EncodeToString(ed25519.Sign(k.priv, []byte(msg)))
}

// Reset deletes the key file; a missing file is fine.
func Reset(dir string) error {
	if err := os.Remove(filepath.Join(dir, fileName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
