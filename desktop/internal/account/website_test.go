package account

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// setup points the package at a TLS test server and trusts its host.
func setup(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	u, _ := url.Parse(srv.URL)
	oldBase, oldHost, oldPort, oldClient := baseURL, trustedHost, trustedPort, httpClient
	c := srv.Client()
	c.CheckRedirect = noRedirect
	baseURL, trustedHost, trustedPort, httpClient = srv.URL, u.Hostname(), u.Port(), c
	t.Cleanup(func() {
		srv.Close()
		baseURL, trustedHost, trustedPort, httpClient = oldBase, oldHost, oldPort, oldClient
	})
	return srv
}

func TestStartLoginOK(t *testing.T) {
	var srv *httptest.Server
	srv = setup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/device/code" {
			t.Errorf("bad request %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{"device_code":"dc","user_code":"ABCD-EFGH","verification_url":"` + srv.URL + `/activate?code=ABCD-EFGH","expires_in":600,"interval":5}`))
	})
	c, err := StartLogin(context.Background())
	if err != nil || c.DeviceCode != "dc" || c.UserCode != "ABCD-EFGH" || c.Interval != 5 || c.ExpiresIn != 600 || !strings.HasSuffix(c.VerifyURL, "/activate?code=ABCD-EFGH") {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestStartLoginUntrustedURL(t *testing.T) {
	setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"device_code":"dc","user_code":"X","verification_url":"https://evil.example/activate","expires_in":1,"interval":1}`))
	})
	c, err := StartLogin(context.Background())
	if err == nil || c.VerifyURL != "" {
		t.Fatalf("untrusted url accepted: %+v %v", c, err)
	}
	for _, bad := range []string{"https://x@" + trustedHost + ":" + trustedPort + "/a", "https://" + trustedHost + ":8443/a", "http://" + trustedHost + "/a", "javascript:alert(1)", ""} {
		if trustedVerifyURL(bad) {
			t.Errorf("trusted %q", bad)
		}
	}
}

func TestStartLogin500(t *testing.T) {
	setup(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	if _, err := StartLogin(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

func TestPoll(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
		token  string
	}{
		{"approved", 200, `{"status":"approved","token":"at_x"}`, nil, "at_x"},
		{"pending", 200, `{"status":"pending"}`, ErrPending, ""},
		{"rfc pending", 400, `{"error":"authorization_pending"}`, ErrPending, ""},
		{"slow down", 429, `{"detail":"slow_down"}`, ErrSlowDown, ""},
		{"403 html", 403, `<html>Cloudflare</html>`, nil, ""},
		{"404 html", 404, `<html>Not found</html>`, nil, ""},
		{"bad token prefix", 200, `{"status":"approved","token":"xyz"}`, nil, ""},
		{"denied", 400, `{"error":"access_denied"}`, ErrDenied, ""},
		{"inactive", 403, `{"detail":"Account is not active."}`, ErrDenied, ""},
		{"expired", 400, `{"error":"expired_token"}`, ErrExpired, ""},
		{"404", 404, `{"detail":"gone"}`, ErrExpired, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/device/token" {
					t.Errorf("path %s", r.URL.Path)
				}
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			})
			tok, err := Poll(context.Background(), "dc")
			generic := c.want == nil && c.token == "" // must be a plain error, not a known state
			if generic {
				if err == nil || errors.Is(err, ErrDenied) || errors.Is(err, ErrExpired) || errors.Is(err, ErrPending) || errors.Is(err, ErrSlowDown) {
					t.Fatalf("want generic error, got %v", err)
				}
				return
			}
			if !errors.Is(err, c.want) || tok != c.token {
				t.Fatalf("got %q %v", tok, err)
			}
		})
	}
}

func TestPoll500NotDenial(t *testing.T) {
	setup(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	_, err := Poll(context.Background(), "dc")
	if err == nil || errors.Is(err, ErrDenied) || errors.Is(err, ErrExpired) || errors.Is(err, ErrPending) {
		t.Fatalf("got %v", err)
	}
}

func TestVerifyURLTrimmedAndTrustedPortDefault(t *testing.T) {
	var srv *httptest.Server
	srv = setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"device_code":"dc","user_code":"X","verification_url":"  ` + srv.URL + `/activate  ","expires_in":1,"interval":1}`))
	})
	c, err := StartLogin(context.Background())
	if err != nil || c.VerifyURL != srv.URL+"/activate" {
		t.Fatalf("%q %v", c.VerifyURL, err)
	}
	trustedHost, trustedPort = "antra.hoshi.cfd", "443"
	if !trustedVerifyURL("https://antra.hoshi.cfd/activate") || !trustedVerifyURL("https://antra.hoshi.cfd:443/a") {
		t.Fatal("default port should be trusted")
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	setup(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/", http.StatusFound)
	})
	if _, err := StartLogin(context.Background()); err == nil {
		t.Fatal("redirect followed")
	}
}

func TestUseLocalSite(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"device_code":"d","user_code":"U","verification_url":"` + srv.URL + `/verify","expires_in":600,"interval":1}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	ob, oh, op, os := baseURL, trustedHost, trustedPort, trustedScheme
	t.Cleanup(func() { baseURL, trustedHost, trustedPort, trustedScheme = ob, oh, op, os })
	if trustedVerifyURL(srv.URL + "/verify") { // control: before the switch a local http URL is not trusted
		t.Fatal("local URL trusted before UseLocalSite")
	}
	UseLocalSite(u.Hostname(), u.Port())
	c, err := StartLogin(context.Background())
	if err != nil || c.VerifyURL != srv.URL+"/verify" {
		t.Fatalf("local site: %v %+v", err, c)
	}
	if trustedVerifyURL("https://antra.hoshi.cfd/verify") || trustedVerifyURL("http://"+u.Hostname()+":1/verify") {
		t.Fatal("local site still trusts other origins")
	}
}
