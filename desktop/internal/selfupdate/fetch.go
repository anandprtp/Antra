package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Source is where releases are read. Base is the repo's releases URL; allow says which URLs a request or a
// redirect may reach. The release build only ever uses GitHub (below); tests and the updatetest build use Local.
type Source struct {
	Base  string
	allow func(*url.URL) bool
}

// GitHub hosts a release download may touch: github.com answers, then redirects to the asset CDN.
var githubHosts = map[string]bool{"github.com": true, "objects.githubusercontent.com": true, "release-assets.githubusercontent.com": true}

// GitHub reads the public repo's releases: https only, GitHub's own hosts, no credentials, no port.
func GitHub(repo string) Source {
	return Source{Base: "https://github.com/" + repo + "/releases", allow: func(u *url.URL) bool {
		return u.Scheme == "https" && u.User == nil && u.Port() == "" && githubHosts[u.Hostname()]
	}}
}

// Local is a fake release server on this machine (tests, the updatetest build): http on a loopback host only.
func Local(base string) (Source, bool) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") || u.Port() == "" {
		return Source{}, false
	}
	host := u.Host
	return Source{Base: strings.TrimSuffix(base, "/"), allow: func(v *url.URL) bool {
		return v.Scheme == "http" && v.User == nil && v.Host == host
	}}, true
}

// Allowed reports whether s may fetch raw.
func (s Source) Allowed(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && s.allow != nil && s.allow(u)
}

// client is c with redirects held to the source's hosts.
func (s Source) client(c *http.Client) *http.Client {
	cc := *c
	cc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || !s.Allowed(req.URL.String()) {
			return ErrHost
		}
		return nil
	}
	return &cc
}

// RateLimited carries how long to wait when the server said so (Retry-After); 0 when it did not.
type RateLimited struct{ After time.Duration }

func (e *RateLimited) Error() string { return ErrRateLimit.Error() }
func (e *RateLimited) Unwrap() error { return ErrRateLimit }

// get fetches raw (at most limit bytes) through s's hosts.
func (s Source) get(ctx context.Context, c *http.Client, raw, ua string, limit int64) ([]byte, error) {
	if !s.Allowed(raw) {
		return nil, ErrHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, ErrOffline
	}
	req.Header.Set("User-Agent", ua)
	resp, err := s.client(c).Do(req)
	if err != nil {
		if errors.Is(err, ErrHost) {
			return nil, ErrHost
		}
		return nil, ErrOffline
	}
	defer resp.Body.Close()
	if err := status(resp); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, ErrOffline
	}
	if int64(len(b)) > limit {
		return nil, ErrManifest
	}
	return b, nil
}

func status(resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusNotFound:
		return ErrNoRelease
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		secs, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		if secs < 0 || secs > 86400 {
			secs = 0
		}
		return &RateLimited{After: time.Duration(secs) * time.Second}
	default:
		return ErrOffline
	}
}

// Release is a verified update for this platform.
type Release struct {
	Version  string
	NotesURL string // the release page (https on GitHub in the release build)
	URL      string // this platform's file
	Asset    Asset
}

// Check reads the newest stable release's signed manifest. (nil, nil): no newer release (never a downgrade).
// The signature is read from the release the manifest names, so a release published between the two reads
// cannot pair one release's manifest with another's signature.
func Check(ctx context.Context, c *http.Client, s Source, pub ed25519.PublicKey, current, platform string) (*Release, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, ErrOff
	}
	if _, _, ok := Current(current); !ok {
		return nil, ErrOff
	}
	ua := "Antra/" + current
	manifest, err := s.get(ctx, c, s.Base+"/latest/download/latest.json", ua, MaxManifest)
	if err != nil {
		return nil, err
	}
	var peek struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(manifest, &peek) != nil {
		return nil, ErrManifest
	}
	if _, ok := ParseVersion(peek.Version); !ok {
		return nil, ErrManifest // also what a pre-release manifest gets
	}
	tag := "v" + strings.TrimPrefix(peek.Version, "v")
	sig, err := s.get(ctx, c, s.Base+"/download/"+tag+"/latest.json.sig", ua, MaxSig)
	if errors.Is(err, ErrNoRelease) {
		return nil, ErrSignature // a manifest without its signature is not an update
	}
	if err != nil {
		return nil, err
	}
	m, err := Verify(pub, manifest, sig)
	if err != nil {
		return nil, err
	}
	if !Newer(m.Version, current) {
		return nil, nil
	}
	a, ok := m.Assets[platform]
	if !ok {
		return nil, ErrNoAsset
	}
	tag = "v" + strings.TrimPrefix(m.Version, "v")
	return &Release{Version: strings.TrimPrefix(m.Version, "v"), NotesURL: s.Base + "/tag/" + tag,
		URL: s.Base + "/download/" + tag + "/" + a.Name, Asset: a}, nil
}

// Download writes r's file to part, reporting progress, and checks its size and sha256 against the signed
// manifest. part is removed on any failure.
func Download(ctx context.Context, c *http.Client, s Source, r *Release, part string, progress func(done, total int64)) (err error) {
	if !s.Allowed(r.URL) {
		return ErrHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return ErrOffline
	}
	req.Header.Set("User-Agent", "Antra-updater")
	resp, err := s.client(c).Do(req)
	if err != nil {
		if errors.Is(err, ErrHost) {
			return ErrHost
		}
		return ErrOffline
	}
	defer resp.Body.Close()
	if err := status(resp); err != nil {
		if errors.Is(err, ErrNoRelease) {
			return ErrOffline
		}
		return err
	}
	if resp.ContentLength > 0 && resp.ContentLength != r.Asset.Size {
		return ErrSize
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrCannotSwap, err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("%w: %v", ErrCannotSwap, cerr)
		}
		if err != nil {
			os.Remove(part)
		}
	}()
	h := sha256.New()
	w := &counter{w: io.MultiWriter(f, h), total: r.Asset.Size, progress: progress}
	n, err := io.Copy(w, io.LimitReader(resp.Body, r.Asset.Size+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrOffline // the connection dropped part way
	}
	if n != r.Asset.Size {
		return ErrSize
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(r.Asset.SHA256) {
		return ErrChecksum
	}
	return nil
}

type counter struct {
	w        io.Writer
	done     int64
	total    int64
	progress func(done, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.done += int64(n)
	if c.progress != nil {
		c.progress(c.done, c.total)
	}
	return n, err
}
