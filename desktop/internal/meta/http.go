package meta

import (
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
	ctx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	for k, vs := range hdr {
		req.Header[k] = vs
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(b) > maxBody {
		return fmt.Errorf("answer larger than %d MiB", maxBody>>20)
	}
	return json.Unmarshal(b, v)
}

// httpsOnly returns s when it is an https URL, else "".
func httpsOnly(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "https://") {
		return s
	}
	return ""
}
