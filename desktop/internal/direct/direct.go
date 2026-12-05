// Package direct holds the sources the app reaches without our gateway.
package direct

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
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
	d := &net.Dialer{Timeout: 10 * time.Second, Control: dialGuard}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           d.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
		// Third-party answers may redirect; every hop must pass the same check as the first URL.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("media: too many redirects")
			}
			return checkMediaURL(req.URL.String())
		},
	}
}

// dialGuard refuses to connect to a non-public address, so a public name that resolves to a
// LAN or loopback IP is caught too. A configured proxy is allowed, since the user chose it.
func dialGuard(network, address string, _ syscall.RawConn) error {
	if allowAnyMedia || address == proxyAddr() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !publicIP(ip) {
		return errors.New("media: refused, private address")
	}
	return nil
}

// proxyAddr is the host:port of the env proxy for https, or "".
func proxyAddr() string {
	u, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}})
	if err != nil || u == nil {
		return ""
	}
	if ips, err := net.LookupIP(u.Hostname()); err == nil && len(ips) > 0 {
		p := u.Port()
		if p == "" {
			p = map[string]string{"https": "443", "socks5": "1080"}[u.Scheme]
			if p == "" {
				p = "80"
			}
		}
		return net.JoinHostPort(ips[0].String(), p)
	}
	return ""
}

// httpsURL upgrades a leading http:// scheme only.
func httpsURL(u string) string {
	if strings.HasPrefix(u, "http://") {
		return "https://" + u[len("http://"):]
	}
	return u
}

func publicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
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
	if ip := net.ParseIP(h); ip != nil && !publicIP(ip) {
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
