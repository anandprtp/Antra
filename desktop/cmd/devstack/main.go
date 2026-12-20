// Command devstack is a local stand-in for the Antra website sign-in and the free-lane gateway, for checking the
// built app without touching production. Run from desktop/:
//
//	go run ./cmd/devstack -addr 127.0.0.1:8790
//
// then start the app with ANTRA_FREE_SITE=http://127.0.0.1:8790 and ANTRA_FREE_GATEWAY=http://127.0.0.1:8790.
// Sign-in approves itself on the second poll. Every stream answers with testdata/tone.flac (a 4 s generated sine).
// State lives in memory: restarting devstack signs the app out.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
)

//go:embed testdata/tone.flac
var tone []byte

// devTB lets freelanetest.New run outside a test: devstack never stops the fake, so Cleanup is dropped.
type devTB struct{ testing.TB }

func (devTB) Cleanup(func()) {}
func (devTB) Helper()        {}

// handler serves both: the website device-code endpoints and the fake gateway behind one origin.
func handler(site string) (http.Handler, *freelanetest.Server) {
	fake := freelanetest.New(devTB{})
	fake.Lock()
	fake.IDsBody = map[string]any{"deezer": "3135556", "tidal": nil, "asin": nil} // any track without its own id plays this
	// a Qobuz album Qobuz's public API does not have, so the app loads it through the gateway's lane (QZ-M1):
	// paste https://open.qobuz.com/album/devqobuz1
	fake.QobuzBody = map[string]any{"album/devqobuz1": map[string]any{"kind": "album", "id": "devqobuz1",
		"title": "Dev Qobuz Album", "artist": "Dev Artist", "artwork_url": "", "date": "2024-03-01", "total_tracks": 2,
		"tracks": []any{
			map[string]any{"id": "900001", "title": "Lane One", "artists": []string{"Dev Artist"}, "album": "Dev Qobuz Album",
				"album_id": "devqobuz1", "album_artist": "Dev Artist", "date": "2024-03-01", "isrc": "USAAA0000001",
				"track_number": 1, "disc_number": 1, "duration_ms": 4000},
			map[string]any{"id": "900002", "title": "Lane Two", "artists": []string{"Dev Artist"}, "album": "Dev Qobuz Album",
				"album_id": "devqobuz1", "album_artist": "Dev Artist", "date": "2024-03-01", "isrc": "USAAA0000002",
				"track_number": 2, "disc_number": 1, "duration_ms": 4000}}}}
	fake.Unlock()
	target, _ := url.Parse(fake.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)

	var mu sync.Mutex
	polls := map[string]int{}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("POST /api/device/code", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		code := fmt.Sprintf("dev%d", len(polls)+1)
		polls[code] = 0
		mu.Unlock()
		reply(w, map[string]any{"device_code": code, "user_code": "DEV-1234", "verification_url": site + "/verify", "expires_in": 600, "interval": 1})
	})
	mux.HandleFunc("POST /api/device/token", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			DeviceCode string `json:"device_code"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b)
		mu.Lock()
		n, ok := polls[b.DeviceCode]
		polls[b.DeviceCode] = n + 1
		mu.Unlock()
		switch {
		case !ok:
			w.WriteHeader(404)
			reply(w, map[string]string{"detail": "expired_token"})
		case n == 0:
			reply(w, map[string]string{"status": "pending"})
		default:
			reply(w, map[string]string{"status": "approved", "token": freelanetest.GoodAT})
		}
	})
	mux.HandleFunc("GET /verify", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("Antra dev stack: this sign-in approves itself. You can close this tab.\n"))
	})
	mux.HandleFunc("/go/v1/", func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/go/v1/free/stream/"); ok {
			if svc, id, ok := strings.Cut(rest, "/"); ok {
				fake.Stream(svc, id, tone, "audio/flac") // every id plays the tone
			}
		}
		proxy.ServeHTTP(w, r)
	})
	return mux, fake
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8790", "listen address (keep it on 127.0.0.1)")
	perDay := flag.Int("per-day", 0, "free tracks per day before daily_limit (0 = the fake's default)")
	flag.Parse()
	h, fake := handler("http://" + *addr)
	if *perDay > 0 {
		fake.Lock()
		fake.PerDay = *perDay
		fake.Unlock()
	}
	log.Printf("devstack on http://%s (gateway fake at %s)", *addr, fake.URL)
	log.Printf("start the app with ANTRA_FREE_SITE=http://%s ANTRA_FREE_GATEWAY=http://%s", *addr, *addr)
	log.Fatal(http.ListenAndServe(*addr, h))
}
