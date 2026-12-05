package direct

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// toServer sends every request (the placeholder media.invalid URLs included) to the test server.
type toServer struct{ u *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = t.u.Scheme, t.u.Host
	return http.DefaultTransport.RoundTrip(r)
}

func client(srv *httptest.Server) *http.Client {
	u, _ := url.Parse(srv.URL)
	return &http.Client{Transport: toServer{u}}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var tumHiHo = meta.Track{Title: "Tum Hi Ho", Artist: "Arijit Singh", Artists: []string{"Arijit Singh"}, DurationMs: 262000}

// js_enc.txt: DES-ECB key 38346591, PKCS#5, made once with the Python app's _decrypt_url inverse (pycryptodome).
func TestSaavnDecrypt(t *testing.T) {
	got, err := decryptSaavn(strings.TrimSpace(string(read(t, "js_enc.txt"))))
	if err != nil || got != "http://aac.saavncdn.com/123/abc_96.mp4" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := decryptSaavn("not base64!"); err == nil {
		t.Fatal("garbage must fail")
	}
}

func TestSaavnQuality(t *testing.T) {
	if g := saavnMediaURL("http://aac.saavncdn.com/x/y_96.mp4"); g != "https://aac.saavncdn.com/x/y_320.mp4" {
		t.Fatal(g)
	}
	if g := saavnMediaURL("http://a/b_160.m4a"); g != "https://a/b_320.m4a" {
		t.Fatal(g)
	}
}

type saavnFake struct {
	srv    *httptest.Server
	mu     sync.Mutex
	query  []string
	paths  []string
	ranges []string
}

func newSaavn(t *testing.T) (*JioSaavn, *saavnFake) {
	f := &saavnFake{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/api.php" {
			f.query = append(f.query, r.URL.RawQuery)
			w.Write(read(t, "js_search.json"))
			return
		}
		f.paths = append(f.paths, r.URL.Path)
		f.ranges = append(f.ranges, r.Header.Get("Range"))
		body := []byte(strings.Repeat("x", 1000))
		if rg := r.Header.Get("Range"); rg != "" {
			w.Header().Set("Content-Range", "bytes 500-999/1000")
			w.WriteHeader(206)
			w.Write(body[500:])
			return
		}
		w.Write(body)
	}))
	t.Cleanup(f.srv.Close)
	s := NewJioSaavn()
	s.SearchURL, s.HTTP = f.srv.URL+"/api.php", client(f.srv)
	return s, f
}

func TestSaavnSearchMapsResults(t *testing.T) {
	s, f := newSaavn(t)
	rs, err := s.Search(context.Background(), tumHiHo, format.MP3)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 3 { // the 4th item has no media url and is dropped
		t.Fatalf("%d results", len(rs))
	}
	r := rs[0]
	if r.Source != "jiosaavn" || r.ID != "aRZbUYD7" || r.Title != "Tum Hi Ho" || r.DurationMs != 262000 || r.Kbps != 320 {
		t.Fatalf("%+v", r)
	}
	if len(r.Artists) != 2 || r.Artists[0] != "Mithoon" || r.Artists[1] != "Arijit Singh" {
		t.Fatalf("artists %v", r.Artists)
	}
	if rs[1].Title != `Tum Hi Ho (From "Aashiqui 2")` { // &quot; unescaped
		t.Fatalf("title %q", rs[1].Title)
	}
	if !strings.Contains(f.query[0], "q=Tum+Hi+Ho+Arijit+Singh") || !strings.Contains(f.query[0], "search.getResults") {
		t.Fatal(f.query[0])
	}
}

func TestSaavnMP3Only(t *testing.T) {
	s, _ := newSaavn(t)
	for _, f := range []format.Format{format.FLAC, format.AAC, format.Opus, format.ALAC} {
		if _, err := s.Search(context.Background(), tumHiHo, f); err == nil {
			t.Fatalf("%s must be refused", f)
		}
	}
}

func TestSaavnOpenDecryptsAndSwapsQuality(t *testing.T) {
	s, f := newSaavn(t)
	rs, _ := s.Search(context.Background(), tumHiHo, format.MP3)
	st, err := s.Open(context.Background(), rs[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(st.Body)
	st.Body.Close()
	if len(b) != 1000 || st.Total != 1000 || f.paths[0] != "/aRZbUYD7_320.mp4" {
		t.Fatalf("len %d total %d paths %v", len(b), st.Total, f.paths)
	}
	st, err = s.Open(context.Background(), rs[0], 500)
	if err != nil || st.Status != 206 || st.Start != 500 || st.Total != 1000 {
		t.Fatalf("%+v %v", st, err)
	}
	st.Body.Close()
	if f.ranges[1] != "bytes=500-" {
		t.Fatal(f.ranges)
	}
}

type neFake struct {
	srv                       *httptest.Server
	mu                        sync.Mutex
	searches, geturls         int
	forms                     []url.Values
	expireFirst, alwaysExpire bool
	flacBody                  []byte
	searchBody                string // overrides the fixture
}

func newNE(t *testing.T) (*NetEase, *neFake) {
	f := &neFake{flacBody: append([]byte("fLaC"), make([]byte, 300000)...)}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/ajax.php" {
			r.ParseForm()
			f.forms = append(f.forms, r.PostForm)
			switch r.URL.Query().Get("act") {
			case "search":
				f.searches++
				if f.searchBody != "" {
					w.Write([]byte(f.searchBody))
					return
				}
				b := string(read(t, "ne_search.json"))
				if f.expireFirst && f.searches > 1 { // the refresh search carries a fresh sign
					b = strings.Replace(b, `"s1"`, `"fresh"`, 1)
				}
				w.Write([]byte(b))
			case "getUrl":
				f.geturls++
				if f.alwaysExpire || f.expireFirst && f.geturls == 1 {
					w.Write([]byte(`{"code":-3,"msg":"expired"}`))
					return
				}
				w.Write(read(t, "ne_geturl.json"))
			}
			return
		}
		w.Write(f.flacBody)
	}))
	t.Cleanup(f.srv.Close)
	n := NewNetEase()
	n.APIURL, n.HTTP = f.srv.URL+"/ajax.php", client(f.srv)
	return n, f
}

func TestNetEaseSearchMapsAndDropsFarDurations(t *testing.T) {
	n, f := newNE(t)
	rs, err := n.Search(context.Background(), tumHiHo, format.FLAC)
	if err != nil {
		t.Fatal(err)
	}
	// 58 s fan clip dropped, items without a flac dropped (the unknown-duration mp3 item is kept in the mp3 test)
	if len(rs) != 1 || rs[0].ID != "347230" {
		t.Fatalf("%+v", rs)
	}
	r := rs[0]
	if r.Source != "netease" || r.Title != "Tum Hi Ho" || r.DurationMs != 262000 || len(r.Artists) != 2 || r.Artists[1] != "Mithoon" {
		t.Fatalf("%+v", r)
	}
	if r.Extra["format"] != "flac" || r.Extra["time"] != "1700000000" || r.Extra["sign"] != "s1" || r.Extra["query"] == "" {
		t.Fatalf("%v", r.Extra)
	}
	fm := f.forms[0]
	if fm.Get("platform") != "wyy" || fm.Get("page") != "1" || fm.Get("size") != "20" || fm.Get("keyword") == "" {
		t.Fatal(fm)
	}
}

func TestNetEaseAskedFormat(t *testing.T) {
	n, _ := newNE(t)
	// item 347230 has both; item 2 only mp3 (128): an mp3 job takes both, picking mp3
	rs, _ := n.Search(context.Background(), tumHiHo, format.MP3)
	if len(rs) != 2 || rs[0].Extra["format"] != "mp3" || rs[0].Kbps != 320 || rs[1].Kbps != 128 {
		t.Fatalf("%+v", rs)
	}
	for _, f := range []format.Format{format.FLAC24, format.FLAC16, format.ALAC, format.AAC, format.Opus} {
		rs, _ := n.Search(context.Background(), tumHiHo, f)
		if len(rs) != 1 || rs[0].Extra["format"] != "flac" {
			t.Fatalf("%s: %+v", f, rs)
		}
	}
}

func TestNetEaseAtMostThreeQueries(t *testing.T) {
	n, f := newNE(t)
	f.searchBody = `{"code":0,"data":{"list":[]}}`
	rs, err := n.Search(context.Background(), meta.Track{Title: "A (feat. B)", Artist: "C", Artists: []string{"C", "D"}}, format.FLAC)
	if err != nil || len(rs) != 0 {
		t.Fatal(rs, err)
	}
	if f.searches < 2 || f.searches > 3 {
		t.Fatalf("%d searches", f.searches)
	}
}

func TestNetEaseBadAnswersAreEmptyNotErrors(t *testing.T) {
	for _, body := range []string{`{"code":-1,"msg":"接口请求失败"}`, `<html>blocked</html>`, "\n"} {
		n, f := newNE(t)
		f.searchBody = body
		rs, err := n.Search(context.Background(), tumHiHo, format.FLAC)
		if err != nil || len(rs) != 0 {
			t.Fatalf("%q: %v %v", body, rs, err)
		}
	}
}

func TestNetEaseOpenSignRefresh(t *testing.T) {
	n, f := newNE(t)
	f.expireFirst = true
	rs, _ := n.Search(context.Background(), tumHiHo, format.FLAC)
	st, err := n.Open(context.Background(), rs[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(st.Body)
	st.Body.Close()
	if len(b) != 300004 || string(b[:4]) != "fLaC" {
		t.Fatalf("%d", len(b))
	}
	var signs []string
	for _, v := range f.forms {
		if v.Get("songid") != "" {
			signs = append(signs, v.Get("sign"))
		}
	}
	if len(signs) != 2 || signs[0] != "s1" || signs[1] != "fresh" {
		t.Fatalf("signs %v", signs)
	}
}

func TestNetEaseOpenGetURLFailsTwice(t *testing.T) {
	n, f := newNE(t)
	rs, _ := n.Search(context.Background(), tumHiHo, format.FLAC)
	f.mu.Lock()
	f.searchBody = `{"code":0,"data":{"list":[]}}` // refresh finds nothing
	f.alwaysExpire = true
	f.mu.Unlock()
	if _, err := n.Open(context.Background(), rs[0], 0); err == nil {
		t.Fatal("must fail")
	}
}

func TestMinFLACBytes(t *testing.T) {
	if MinFLACBytes != 200000 {
		t.Fatal(MinFLACBytes)
	}
}
