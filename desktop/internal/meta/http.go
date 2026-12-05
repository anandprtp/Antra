package meta

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxBody    = 8 << 20
	reqTimeout = 20 * time.Second
)

// newClient is the one HTTP client every loader uses.
func newClient() *http.Client {
	clientOnce.Do(func() {
		shared = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   4,
		}}
	})
	return shared
}

var (
	clientOnce sync.Once
	shared     *http.Client
)

// getJSON GETs url and decodes the body into v. The body is capped at 8 MiB,
// the whole request at 20 s, and a non-2xx status is an error carrying it.
func getJSON(ctx context.Context, c *http.Client, url string, hdr http.Header, v any) error {
	status, b, err := fetch(ctx, c, http.MethodGet, url, hdr, nil)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("HTTP %d", status)
	}
	return json.Unmarshal(b, v)
}

// fetch sends one request and returns the status and the body, capped at
// 8 MiB, with the whole request held to 20 s.
func fetch(ctx context.Context, c *http.Client, method, url string, hdr http.Header, body []byte) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return 0, nil, err
	}
	for k, vs := range hdr {
		req.Header[k] = vs
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if len(b) > maxBody {
		return resp.StatusCode, nil, fmt.Errorf("answer larger than %d MiB", maxBody>>20)
	}
	return resp.StatusCode, b, nil
}

// httpsOnly returns s when it is an https URL, else "".
func httpsOnly(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "https://") {
		return s
	}
	return ""
}

// Client is the shared loader client, for callers outside meta (short-link resolve).
func Client() *http.Client { return newClient() }
