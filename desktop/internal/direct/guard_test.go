package direct

import (
	"context"
	"net/http"
	"testing"
)

func TestMediaURLGuard(t *testing.T) {
	allowAnyMedia = false
	defer func() { allowAnyMedia = true }()
	for _, u := range []string{"http://cdn.example.com/a.mp3", "https://127.0.0.1/a", "https://localhost/a", "https://10.0.0.5/a", "https://[::1]/a", "https://169.254.169.254/a", "https://0.0.0.0/a", "file:///etc/passwd"} {
		if _, err := getRange(context.Background(), http.DefaultClient, u, 0); err == nil {
			t.Errorf("%s: not refused", u)
		}
		r := &ytReader{ctx: context.Background(), y: &YouTube{HTTP: http.DefaultClient}, url: u, total: 10}
		if err := r.next(); err == nil {
			t.Errorf("yt %s: not refused", u)
		}
	}
	if err := checkMediaURL("https://cdn.example.com/a.mp3"); err != nil {
		t.Fatalf("public https refused: %v", err)
	}
}

func TestRedirectAndDialGuard(t *testing.T) {
	allowAnyMedia = false
	defer func() { allowAnyMedia = true }()
	c := newHTTP()
	for _, u := range []string{"http://169.254.169.254/latest", "https://10.1.2.3/x", "https://localhost/x"} {
		req, _ := http.NewRequest("GET", u, nil)
		if err := c.CheckRedirect(req, nil); err == nil {
			t.Errorf("redirect to %s not refused", u)
		}
	}
	ok, _ := http.NewRequest("GET", "https://cdn.example.com/a", nil)
	if err := c.CheckRedirect(ok, nil); err != nil {
		t.Errorf("public redirect refused: %v", err)
	}
	for _, a := range []string{"127.0.0.1:443", "192.168.1.1:443", "[::1]:443", "169.254.169.254:80"} {
		if err := dialGuard("tcp", a, nil); err == nil {
			t.Errorf("dial %s not refused", a)
		}
	}
	if err := dialGuard("tcp", "8.8.8.8:443", nil); err != nil {
		t.Errorf("public dial refused: %v", err)
	}
	if got := httpsURL("http://x/a?u=http://y"); got != "https://x/a?u=http://y" {
		t.Errorf("httpsURL = %s", got)
	}
	if got := httpsURL("https://x/a?u=http://y"); got != "https://x/a?u=http://y" {
		t.Errorf("httpsURL changed an https URL: %s", got)
	}
}
