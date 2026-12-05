package main

import (
	"context"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestPreviewProgressEvents(t *testing.T) {
	r := newRig(t)
	if _, err := r.a.PreviewLinks("https://www.deezer.com/album/5"); err != nil {
		t.Fatal(err)
	}
	var last PreviewProgress
	n := 0
	r.mu.Lock()
	for _, e := range r.ev {
		if e.name == "preview:progress" {
			last, n = e.data.(PreviewProgress), n+1
		}
	}
	r.mu.Unlock()
	if n == 0 || last.Done != 3 || last.Total != 3 {
		t.Fatalf("%d events, last %+v", n, last)
	}
}

func TestCancelPreview(t *testing.T) {
	r := newRig(t)
	started := make(chan struct{})
	r.a.loaders[links.Deezer] = ctxLoader(func(ctx context.Context, l links.Link) (meta.Release, error) {
		if l.ID == "1" {
			return meta.Release{Service: links.Deezer, Kind: l.Kind, Title: "Fast", Tracks: []meta.Track{tr("One", "111")}}, nil
		}
		close(started)
		<-ctx.Done()
		return meta.Release{}, ctx.Err()
	})
	go func() { <-started; r.a.CancelPreview() }()
	done := make(chan PreviewResult)
	go func() {
		res, _ := r.a.PreviewLinks("https://www.deezer.com/album/1 https://www.deezer.com/album/2")
		done <- res
	}()
	select {
	case res := <-done:
		if !res.Cancelled || len(res.Releases) != 1 || res.Releases[0].Title != "Fast" || len(res.Errors) != 1 || res.Errors[0].Message != "cancelled" {
			t.Fatalf("%+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CancelPreview did not stop the preview")
	}
	// a new preview after a cancel runs normally
	if res, _ := r.a.PreviewLinks("https://www.deezer.com/album/1"); res.Cancelled || len(res.Releases) != 1 {
		t.Fatalf("%+v", res)
	}
}

type ctxLoader func(context.Context, links.Link) (meta.Release, error)

func (f ctxLoader) Load(ctx context.Context, l links.Link) (meta.Release, error) { return f(ctx, l) }
