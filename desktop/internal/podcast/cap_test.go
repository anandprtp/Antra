package podcast

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// noLength hides Content-Length, so only the running count can catch an oversized body.
type noLength struct{ rt http.RoundTripper }

func (n noLength) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := n.rt.RoundTrip(r)
	if err == nil {
		resp.ContentLength = -1
	}
	return resp, err
}

func TestEpisodeOverCapRefusedAndPartRemoved(t *testing.T) {
	old := MaxBytes
	t.Cleanup(func() { MaxBytes = old })
	for _, hide := range []bool{false, true} {
		f := newFake(t)
		MaxBytes = int64(len(f.audio)) - 1
		l, _ := links.Parse("https://podcasts.apple.com/us/podcast/the-show/id123?i=1000000002")
		d := f.deps(false)
		if hide {
			c := *d.media()
			tr := c.Transport
			if tr == nil {
				tr = http.DefaultTransport
			}
			c.Transport = noLength{tr}
			d.Media = &c
		}
		r, err := Load(context.Background(), l, d)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		_, err = Download(context.Background(), "", r.Tracks[0], root, naming.Defaults(), d)
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("hide=%v: want ErrTooLarge, got %v", hide, err)
		}
		left, _ := filepath.Glob(filepath.Join(root, "Podcasts", "*", "*"))
		if len(left) != 0 {
			t.Fatalf("hide=%v: files left: %v", hide, left)
		}
		MaxBytes = int64(len(f.audio)) // exactly at the cap is fine
		if p, err := Download(context.Background(), "", r.Tracks[0], root, naming.Defaults(), d); err != nil {
			t.Fatalf("hide=%v at cap: %v", hide, err)
		} else if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultCapIs2GiB(t *testing.T) {
	if MaxBytes != 2<<30 {
		t.Fatalf("cap %d", MaxBytes)
	}
}
