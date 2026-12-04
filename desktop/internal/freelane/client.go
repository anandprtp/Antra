// Package freelane is the signed client for the Antra-GO gateway's free lane
// (/go/v1/free/*). It never calls any other gateway route.
package freelane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/devicekey"
)

const (
	freePrefix  = "/go/v1/free/"
	renewWithin = 6 * time.Hour
	skewSlack   = 30 * time.Second // server window is 120 s; Date has 1 s resolution
)

var (
	ErrSignedOut   = errors.New("free lane: signed out")
	ErrUnavailable = errors.New("free lane: gateway unavailable")
	ErrClock       = errors.New("free lane: request refused; check that your computer's clock and time zone are set correctly")
	ErrBadPath     = errors.New("free lane: refused a path outside /go/v1/free/")
)

// LimitError is a 429 from the gateway.
type LimitError struct {
	Kind       string // daily_limit, busy, rate_limited, too_many_devices
	RetryAfter time.Duration
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("free lane: %s (retry in %s)", e.Kind, e.RetryAfter)
}

type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastSeen int64  `json:"last_seen"`
}

type Usage struct {
	TracksToday  int `json:"tracks_today"`
	TracksPerDay int `json:"tracks_per_day"`
	Active       int `json:"active"`
}

type Me struct {
	Tier      string   `json:"tier"`
	ExpiresAt int64    `json:"expires_at"`
	Devices   []Device `json:"devices"`
	Usage     Usage    `json:"usage"`
}

type Client struct {
	base  string
	key   *devicekey.Key
	store *Store
	hc    *http.Client
	now   func() time.Time

	mu      sync.Mutex
	offset  time.Duration // server clock minus ours, learnt from the Date header
	renewMu sync.Mutex
}

func New(base string, key *devicekey.Key, store *Store) *Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   8,
	}
	return &Client{
		base: strings.TrimRight(base, "/"), key: key, store: store, now: time.Now,
		// No overall timeout: stream bodies may take minutes. Redirects are refused so the
		// signed X-Go-* headers never follow to another host.
		hc: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("unexpected redirect")
		}},
	}
}

func (c *Client) clock() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now().Add(c.offset)
}

// okPath: only /go/v1/free/..., with no path tricks that a server might normalise into another route.
func okPath(pathQS string) bool {
	if !strings.HasPrefix(pathQS, freePrefix) {
		return false
	}
	p, _, _ := strings.Cut(pathQS, "?")
	lp := strings.ToLower(p)
	for _, bad := range []string{"..", "//", "\\", "#", "%2e", "%2f", "%5c"} {
		if strings.Contains(lp, bad) {
			return false
		}
	}
	for _, r := range pathQS {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

func (c *Client) send(ctx context.Context, method, pathQS string, body []byte, hdr http.Header, token string) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+pathQS, rd)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		ts := c.clock().Unix()
		req.Header.Set("X-Go-Token", token)
		req.Header.Set("X-Go-Ts", strconv.FormatInt(ts, 10))
		req.Header.Set("X-Go-Sig", c.key.Sign(method, pathQS, ts))
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return resp, nil
}

// fixSkew learns the offset from the Date header; true when it changed enough to be worth a retry.
func (c *Client) fixSkew(resp *http.Response) (prev time.Duration, changed bool) {
	d, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	diff := d.Sub(c.now().Add(c.offset))
	if diff < skewSlack && diff > -skewSlack {
		return 0, false
	}
	prev = c.offset
	c.offset += diff
	return prev, true
}

// signed sends a signed request; on a 401 caused by our clock it corrects the offset and retries once.
// A second 401 after a correction is ErrClock (the offset is put back).
func (c *Client) signed(ctx context.Context, method, pathQS string, body []byte, hdr http.Header, token string) (*http.Response, error) {
	resp, err := c.send(ctx, method, pathQS, body, hdr, token)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		return resp, err
	}
	prev, changed := c.fixSkew(resp)
	if !changed {
		return resp, nil
	}
	resp.Body.Close()
	resp, err = c.send(ctx, method, pathQS, body, hdr, token)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		c.mu.Lock()
		c.offset = prev
		c.mu.Unlock()
		return nil, ErrClock
	}
	return resp, nil
}

func errKind(resp *http.Response) string {
	var v struct {
		Error string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v)
	return v.Error
}

// mapStatus turns 401/429/503 into errors (closing the body); anything else is returned as is.
func mapStatus(resp *http.Response) (*http.Response, error) {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		resp.Body.Close()
		return nil, ErrSignedOut
	case http.StatusTooManyRequests:
		defer resp.Body.Close()
		secs, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		return nil, &LimitError{Kind: errKind(resp), RetryAfter: time.Duration(secs) * time.Second}
	case http.StatusServiceUnavailable:
		resp.Body.Close()
		return nil, ErrUnavailable
	}
	return resp, nil
}

func statusErr(resp *http.Response) error {
	defer resp.Body.Close()
	return fmt.Errorf("free lane: HTTP %d %s", resp.StatusCode, errKind(resp))
}

// Activate exchanges the website token for a free-lane session bound to this device key.
func (c *Client) Activate(ctx context.Context, atToken, deviceName string) error {
	if r := []rune(deviceName); len(r) > 64 {
		deviceName = string(r[:64])
	}
	body, _ := json.Marshal(map[string]string{"at_token": atToken, "device_pubkey": c.key.PublicB64(), "device_name": deviceName})
	resp, err := c.send(ctx, http.MethodPost, freePrefix+"activate", body, nil, "")
	if err != nil {
		return err
	}
	if resp, err = mapStatus(resp); err != nil {
		return err
	}
	if err := c.saveIssued(resp); err != nil {
		return err
	}
	return c.store.SaveAT(atToken)
}

func (c *Client) saveIssued(resp *http.Response) error {
	if resp.StatusCode != http.StatusOK {
		return statusErr(resp)
	}
	defer resp.Body.Close()
	var s Session
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&s); err != nil || s.Token == "" {
		return fmt.Errorf("free lane: bad token reply")
	}
	return c.store.Save(s)
}

// Renew replaces the session token now.
func (c *Client) Renew(ctx context.Context) error {
	sess, err := c.store.Load()
	if err != nil {
		return err
	}
	return c.renew(ctx, sess.Token)
}

// renew is single-flight: if the stored token is no longer `stale`, another caller already renewed.
func (c *Client) renew(ctx context.Context, stale string) error {
	c.renewMu.Lock()
	defer c.renewMu.Unlock()
	sess, err := c.store.Load()
	if err != nil {
		return err
	}
	if sess.Token != stale {
		return nil
	}
	resp, err := c.signed(ctx, http.MethodPost, freePrefix+"renew", []byte("{}"), nil, sess.Token)
	if err != nil {
		return err
	}
	if resp, err = mapStatus(resp); err != nil {
		if errors.Is(err, ErrSignedOut) {
			c.store.Clear()
		}
		return err
	}
	return c.saveIssued(resp)
}

// Do signs and sends a free-lane request. It renews first when the token expires within 6 h,
// and maps 401/429/503 to ErrSignedOut/LimitError/ErrUnavailable. The caller closes the body.
func (c *Client) Do(ctx context.Context, method, pathQS string, body io.Reader, hdr http.Header) (*http.Response, error) {
	if !okPath(pathQS) {
		return nil, ErrBadPath
	}
	var b []byte
	if body != nil {
		var err error
		if b, err = io.ReadAll(body); err != nil { // buffered so a retry can resend it
			return nil, err
		}
	}
	sess, err := c.store.Load()
	if err != nil {
		return nil, err
	}
	if time.Unix(sess.ExpiresAt, 0).Sub(c.clock()) < renewWithin {
		if err := c.renew(ctx, sess.Token); err != nil {
			// A failed renew of a still-valid token is not fatal unless we were signed out.
			if errors.Is(err, ErrSignedOut) || errors.Is(err, ErrClock) || !time.Unix(sess.ExpiresAt, 0).After(c.clock()) {
				return nil, err
			}
		}
		if sess, err = c.store.Load(); err != nil {
			return nil, err
		}
	}
	resp, err := c.signed(ctx, method, pathQS, b, hdr, sess.Token)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized { // token refused: renew once and retry
		resp.Body.Close()
		if err := c.renew(ctx, sess.Token); err != nil {
			return nil, err
		}
		if sess, err = c.store.Load(); err != nil {
			return nil, err
		}
		if resp, err = c.signed(ctx, method, pathQS, b, hdr, sess.Token); err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized {
			c.store.Clear()
		}
	}
	return mapStatus(resp)
}

func (c *Client) Me(ctx context.Context) (Me, error) {
	var me Me
	resp, err := c.Do(ctx, http.MethodGet, freePrefix+"me", nil, nil)
	if err != nil {
		return me, err
	}
	if resp.StatusCode != http.StatusOK {
		return me, statusErr(resp)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&me); err != nil {
		return me, fmt.Errorf("free lane: bad /me reply")
	}
	return me, nil
}

// Deactivate removes a device from the account; removing this device also clears the session.
func (c *Client) Deactivate(ctx context.Context, deviceID string) error {
	body, _ := json.Marshal(map[string]string{"device_id": deviceID})
	resp, err := c.Do(ctx, http.MethodPost, freePrefix+"deactivate", bytes.NewReader(body), nil)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return statusErr(resp)
	}
	resp.Body.Close()
	if sess, err := c.store.Load(); err == nil && sess.DeviceID == deviceID {
		return c.store.Clear()
	}
	return nil
}
