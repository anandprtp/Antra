// Package account handles the Antra website sign-in (RFC 8628 device code):
// the app never sees a password, only a revocable device token.
package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Package vars so tests can point at a local server.
var (
	baseURL     = "https://antra.hoshi.cfd"
	trustedHost = "antra.hoshi.cfd"
	httpClient  = &http.Client{Timeout: 20 * time.Second}
)

var (
	ErrPending = errors.New("authorization pending")
	ErrDenied  = errors.New("sign-in denied")
	ErrExpired = errors.New("sign-in code expired")
)

type Code struct {
	DeviceCode, UserCode, VerifyURL string
	Interval, ExpiresIn             int
}

// trustedVerifyURL: the URL is handed to the OS browser, so only https on our host.
func trustedVerifyURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Hostname(), trustedHost)
}

func post(ctx context.Context, path string, body any) (int, []byte, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, data, err
}

func StartLogin(ctx context.Context) (Code, error) {
	status, data, err := post(ctx, "/api/device/code", map[string]string{})
	if err != nil {
		return Code{}, err
	}
	if status != 200 {
		return Code{}, fmt.Errorf("server returned %d", status)
	}
	var r struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URL        string `json:"verification_url"`
		ExpiresIn  int    `json:"expires_in"`
		Interval   int    `json:"interval"`
	}
	if json.Unmarshal(data, &r) != nil || r.DeviceCode == "" {
		return Code{}, errors.New("unexpected response from server")
	}
	if !trustedVerifyURL(r.URL) {
		return Code{}, errors.New("refusing untrusted verification URL")
	}
	return Code{r.DeviceCode, r.UserCode, r.URL, r.Interval, r.ExpiresIn}, nil
}

// Poll checks once. The website answers 200 {"status":"pending"|"approved"},
// 429 slow_down (still pending), 404 (expired), 403 (account inactive); the
// RFC 8628 error strings are accepted too.
func Poll(ctx context.Context, deviceCode string) (string, error) {
	status, data, err := post(ctx, "/api/device/token", map[string]string{
		"device_code": deviceCode, "device_name": "Antra Desktop",
	})
	if err != nil {
		return "", err
	}
	var r struct {
		Status string `json:"status"`
		Token  string `json:"token"`
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}
	json.Unmarshal(data, &r)
	msg := r.Error + " " + r.Detail
	switch {
	case strings.Contains(msg, "access_denied"), status == 403:
		return "", ErrDenied
	case strings.Contains(msg, "expired_token"), status == 404:
		return "", ErrExpired
	case strings.Contains(msg, "authorization_pending"), strings.Contains(msg, "slow_down"), status == 429:
		return "", ErrPending
	case status != 200:
		return "", fmt.Errorf("server returned %d", status)
	case r.Status == "approved" && r.Token != "":
		return r.Token, nil
	case r.Status == "pending":
		return "", ErrPending
	}
	return "", errors.New("unexpected response from server")
}
