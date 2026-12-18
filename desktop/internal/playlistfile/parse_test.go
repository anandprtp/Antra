package playlistfile

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/enrich"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestMain(m *testing.M) {
	enrich.Limit = enrich.NewLimiter(0) // the shared Deezer rate limit would only slow these offline tests
	os.Exit(m.Run())
}

func parseOK(t *testing.T, name, data string) ([]Row, []Skipped) {
	t.Helper()
	rows, sk, err := Parse(name, []byte(data))
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return rows, sk
}

func TestExportifyCSVWithBOMAndQuotedCommas(t *testing.T) {
	csv := "\ufeffTrack URI,Track Name,Album Name,Artist Name(s),Album Artist Name(s),ISRC,Track Duration (ms)\n" +
		"spotify:track:4uLU6hMCjMI75M1A2tKUQC,\"Hello, World\",Alb,\"A;B\",A,us-abc-12-34567,215000\n"
	rows, sk := parseOK(t, "x.csv", csv)
	if len(sk) != 0 || len(rows) != 1 {
		t.Fatalf("rows=%v skipped=%v", rows, sk)
	}
	r := rows[0]
	if r.Title != "Hello, World" || r.Artist != "A;B" || r.Album != "Alb" || r.ISRC != "USABC1234567" ||
		r.DurationMs != 215000 || r.SpotifyID != "4uLU6hMCjMI75M1A2tKUQC" {
		t.Fatalf("row = %+v", r)
	}
}

func TestTuneMyMusicAndSoundiizCSV(t *testing.T) {
	rows, _ := parseOK(t, "t.csv", "Track name,Artist name,Album,ISRC\nSong,Band,LP,GBAYE0601498\n")
	if len(rows) != 1 || rows[0].Title != "Song" || rows[0].Artist != "Band" || rows[0].ISRC != "GBAYE0601498" {
		t.Fatalf("tmm %+v", rows)
	}
	rows, _ = parseOK(t, "s.csv", "title,artist,album,isrc,duration\nSong,Band,LP,,3:35\n")
	if len(rows) != 1 || rows[0].DurationMs != 215000 || rows[0].ISRC != "" {
		t.Fatalf("soundiiz %+v", rows)
	}
}

func TestCSVSkipsRowsWithReasons(t *testing.T) {
	_, sk := parseOK(t, "x.csv", "Track Name,Artist Name(s)\nSong,Band\n,Band\nLonely,\n")
	if len(sk) != 2 || sk[0].Line != 3 || !strings.Contains(sk[0].Reason, "title") || sk[1].Line != 4 || !strings.Contains(sk[1].Reason, "artist") {
		t.Fatalf("skipped = %+v", sk)
	}
}

func TestCSVWithoutTitleColumnIsAnError(t *testing.T) {
	if _, _, err := Parse("x.csv", []byte("foo,bar\n1,2\n")); err == nil {
		t.Fatal("no error")
	}
}

func TestM3U(t *testing.T) {
	rows, sk := parseOK(t, "p.m3u8", "\ufeff#EXTM3U\n#EXTINF:215,Band - Song - Live\nC:\a.mp3\nbare.mp3\n#EXTINF:100,NoArtist\nb.mp3\n")
	if len(rows) != 1 || rows[0].Artist != "Band" || rows[0].Title != "Song - Live" || rows[0].DurationMs != 215000 {
		t.Fatalf("rows %+v", rows)
	}
	if len(sk) != 2 || sk[0].Line != 4 || sk[1].Line != 6 {
		t.Fatalf("skipped %+v", sk)
	}
}

func TestJSPFAndOwnJSON(t *testing.T) {
	js := `{"playlist":{"title":"P","track":[{"title":"S","creator":"B","album":"A","duration":200000,"identifier":["https://isrc.example/isrc:USABC1234567"]},{"creator":"x"}]}}`
	rows, sk := parseOK(t, "p.jspf", js)
	if len(rows) != 1 || rows[0].Title != "S" || rows[0].Artist != "B" || rows[0].ISRC != "USABC1234567" || rows[0].DurationMs != 200000 {
		t.Fatalf("rows %+v", rows)
	}
	if len(sk) != 1 || sk[0].Line != 2 {
		t.Fatalf("sk %+v", sk)
	}
	own := `{"playlist":"Mine","tracks":[{"title":"S","artists":["A","B"],"isrc":"USABC1234567"}]}`
	rows, _ = parseOK(t, "own.json", own)
	if len(rows) != 1 || rows[0].Artist != "A; B" {
		t.Fatalf("own %+v", rows)
	}
}

func TestXSPF(t *testing.T) {
	x := `<?xml version="1.0"?><playlist version="1" xmlns="http://xspf.org/ns/0/"><title>P</title><trackList>
<track><title>S</title><creator>B</creator><album>A</album><duration>200000</duration><identifier>isrc:USABC1234567</identifier></track>
<track><creator>B</creator></track></trackList></playlist>`
	rows, sk := parseOK(t, "p.xspf", x)
	if len(rows) != 1 || rows[0].Title != "S" || rows[0].ISRC != "USABC1234567" || rows[0].DurationMs != 200000 || len(sk) != 1 {
		t.Fatalf("rows %+v sk %+v", rows, sk)
	}
}

func TestMalformedXMLIsAnError(t *testing.T) {
	if _, _, err := Parse("p.xspf", []byte("<playlist><trackList><track>")); err == nil {
		t.Fatal("no error")
	}
}

func TestTxtRefused(t *testing.T) {
	_, _, err := Parse("p.txt", []byte("a - b"))
	if err == nil || !strings.Contains(err.Error(), "CSV") {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := Parse("p.mp3", []byte("x")); err == nil {
		t.Fatal("unknown type accepted")
	}
}

func TestRowCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("Track Name,Artist Name(s)\n")
	for i := 0; i < 5001; i++ {
		fmt.Fprintf(&b, "S%d,B\n", i)
	}
	rows, sk := parseOK(t, "big.csv", b.String())
	if len(rows) != 5000 || len(sk) != 1 || !strings.Contains(sk[0].Reason, "5000") {
		t.Fatalf("rows=%d sk=%+v", len(rows), sk)
	}
}

func deezerFake(t *testing.T) *meta.Deezer {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/track/isrc:USABC1234567":
			fmt.Fprint(w, `{"id":7,"title":"Known","duration":200,"isrc":"USABC1234567","preview":"https://cdn.example/p.mp3","artist":{"name":"Band"}}`)
		case strings.HasPrefix(r.URL.Path, "/search"):
			fmt.Fprint(w, `{"data":[{"id":8,"title":"Guessable","duration":180,"artist":{"name":"Band"}}]}`)
		case r.URL.Path == "/track/8":
			fmt.Fprint(w, `{"id":8,"title":"Guessable","duration":180,"isrc":"GBAYE0601498","artist":{"name":"Band"}}`)
		default:
			fmt.Fprint(w, `{"error":{"message":"no data","code":800}}`)
		}
	}))
	t.Cleanup(s.Close)
	return &meta.Deezer{Base: s.URL}
}

func TestToRelease(t *testing.T) {
	rows := []Row{
		{Title: "Known", Artist: "Band", ISRC: "USABC1234567"},
		{Title: "Guessable", Artist: "Band", DurationMs: 180000},
		{Title: "Guessable", Artist: "Band"}, // same hit as above but no duration: guess refused
		{Title: "X", Artist: "Tyler, The Creator; Earth, Wind & Fire / B"},
	}
	r := ToRelease(context.Background(), deezerFake(t), "My List.csv", rows, nil)
	if r.Title != "My List" || r.Kind != links.Playlist || len(r.Tracks) != 4 {
		t.Fatalf("release %+v", r)
	}
	k, g, n := r.Tracks[0], r.Tracks[1], r.Tracks[2]
	if k.ISRC != "USABC1234567" || k.ISRCGuessed || k.PreviewURL == "" {
		t.Fatalf("known %+v", k)
	}
	if g.ISRC != "GBAYE0601498" || !g.ISRCGuessed {
		t.Fatalf("guessed %+v", g)
	}
	if n.ISRC != "" || n.ISRCGuessed {
		t.Fatalf("text-only %+v", n)
	}
	if a := r.Tracks[3].Artists; len(a) != 3 || a[0] != "Tyler, The Creator" || a[1] != "Earth, Wind & Fire" || a[2] != "B" {
		t.Fatalf("artists %q", a)
	}
	ids := map[string]bool{}
	for _, tr := range r.Tracks {
		if tr.RowID == "" || ids[tr.RowID] {
			t.Fatalf("row ids %+v", r.Tracks)
		}
		ids[tr.RowID] = true
	}
}

func TestToReleaseCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := ToRelease(ctx, deezerFake(t), "x.csv", []Row{{Title: "Known", Artist: "Band", DurationMs: 1000}}, nil)
	if len(r.Tracks) != 1 || r.Tracks[0].ISRC != "" || r.Tracks[0].RowID == "" {
		t.Fatalf("%+v", r.Tracks)
	}
}

func TestSkippedListIsCapped(t *testing.T) {
	var b strings.Builder
	b.WriteString("Track Name,Artist Name(s)\n")
	for i := 0; i < 250; i++ {
		b.WriteString(",B\n")
	}
	_, sk := parseOK(t, "bad.csv", b.String())
	if len(sk) != 101 || !strings.Contains(sk[100].Reason, "150 more") {
		t.Fatalf("len=%d last=%+v", len(sk), sk[len(sk)-1])
	}
}

// The playlist's own name (v2 used it for the folder); the file name is only the fallback (QA 2026-12-19).
func TestPlaylistTitleFromFile(t *testing.T) {
	for _, c := range []struct{ name, data, want string }{
		{"a.m3u8", "#EXTM3U\n#PLAYLIST: Road Trip \n#EXTINF:200,Band - Song\nx.mp3\n", "Road Trip"},
		{"a.jspf", `{"playlist":{"title":"Night Drive","track":[{"title":"Song","creator":"Band"}]}}`, "Night Drive"},
		{"a.json", `{"playlist":"Our Export","tracks":[{"title":"Song","artist":"Band"}]}`, "Our Export"},
		{"a.xspf", `<playlist xmlns="http://xspf.org/ns/0/"><title>Gym</title><trackList><track><title>Song</title><creator>Band</creator></track></trackList></playlist>`, "Gym"},
		{"a.csv", "Track Name,Artist Name(s)\nSong,Band\n", ""},
	} {
		rows, _, title, err := ParseTitled(c.name, []byte(c.data))
		if err != nil || len(rows) != 1 || title != c.want {
			t.Errorf("%s: rows=%d title=%q err=%v, want %q", c.name, len(rows), title, err, c.want)
		}
	}
}
