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
