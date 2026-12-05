// Package direct holds the sources the app reaches without our gateway.
package direct

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"context"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/match"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Result is one search hit. Kbps is 0 when the source only learns it on Open.
type Result struct {
	Source, ID string
	match.Candidate
	Kbps  int
	Extra map[string]string
}

// Source is a direct audio source. Open returns a stream from byte from, like the gateway client does.
type Source interface {
	Name() string
	Search(ctx context.Context, t meta.Track, f format.Format) ([]Result, error)
	Open(ctx context.Context, r Result, from int64) (*freelane.Stream, error)
}

// newHTTP is the client every direct source uses. No Client.Timeout: it would cut a slow
// body read; JSON calls bound themselves with a context and reads with the job's context.
func newHTTP() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}}
}

// allowAnyMedia lets tests point media URLs at http://127.0.0.1; production stays strict.
var allowAnyMedia = false

// checkMediaURL refuses a media URL from a third-party answer unless it is https to a public host.
func checkMediaURL(raw string) error {
	if allowAnyMedia {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("media: refused, not an https URL")
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return errors.New("media: refused, local host")
	}
	if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return errors.New("media: refused, private address")
	}
	return nil
}

// Identifier is an optional Source extra: the identity of the exact file Open will serve, so a
// .part is never resumed onto a different file of the same track.
type Identifier interface {
	Identity(ctx context.Context, r Result) (string, error)
}

// getRange GETs url from byte from. A 200 to a ranged request is the whole file (Start 0, like the
// gateway client); a 206 must start where asked; a 416 is a BadRangeError.
func getRange(ctx context.Context, c *http.Client, url string, from int64) (*freelane.Stream, error) {
	if err := checkMediaURL(url); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	st := &freelane.Stream{Body: resp.Body, Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Total: resp.ContentLength}
	switch resp.StatusCode {
	case 200:
	case 206:
		var a, b, total int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &total); err != nil || a != from {
			resp.Body.Close()
			return nil, fmt.Errorf("media: Content-Range %q does not start at %d", resp.Header.Get("Content-Range"), from)
		}
		st.Start, st.Total = a, total
	case 416:
		resp.Body.Close()
		var size int64
		fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes */%d", &size)
		return nil, &freelane.BadRangeError{Size: size}
	default:
		resp.Body.Close()
		return nil, fmt.Errorf("media: HTTP %d", resp.StatusCode)
	}
	return st, nil
}
