package tag

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/bogem/id3v2/v2"
)

var fixtures = []string{"t.flac", "t.mp3", "t_alac.m4a", "t_aac.m4a", "t_frag.m4a"}

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func needFFmpeg(t *testing.T) string {
	t.Helper()
	p, err := ffmpeg.Find()
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	return p
}

func bp(b bool) *bool { return &b }

func testCover(t *testing.T) *Cover {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "big.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := ProcessCover(raw, 300, false, 90)
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

func fullFields(t *testing.T) Fields {
	return Fields{
		Title: "Mr. Brightside", Artists: []string{"The Killers", "Guest"}, AlbumArtists: []string{"The Killers"},
		Album: "Hot Fuss", Date: "2004-06-07", Year: "2004", Track: 2, TrackTotal: 11, Disc: 1,
		Genres: []string{"Rock", "Indie"}, Label: "Island", Composer: "Brandon Flowers",
		ISRC: "USIR20400274", UPC: "602498620801", ISWC: "T-070.237.188-1", SpotifyID: "003vvx7Niy0yvhvHt4a68B",
		AudioTraits: []string{"lossless"}, Explicit: bp(true),
		Lyrics: "Coming out of my cage", SyncedLyrics: "[00:01.50]Coming out\n[00:00.20]of my cage",
		Cover:      testCover(t),
		Provenance: map[string]string{"ANTRA_VERSION": "0.1.0", "ANTRA_SOURCE": "deezer"},
	}
}

func TestRoundTrip(t *testing.T) {
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			p := copyFixture(t, name)
			f := fullFields(t)
			if err := Write(p, f, Options{ID3v1: true}); err != nil {
				t.Fatal(err)
			}
			g, err := Read(p)
			if err != nil {
				t.Fatal(err)
			}
			if g.Title != f.Title || g.Album != f.Album || g.ISRC != f.ISRC || g.Track != 2 || g.Disc != 1 {
				t.Fatalf("read back %+v", g)
			}
			if strings.Join(g.Artists, ", ") != "The Killers, Guest" || strings.Join(g.AlbumArtists, ",") != "The Killers" {
				t.Fatalf("artists %q album artists %q", g.Artists, g.AlbumArtists)
			}
			if g.Composer != f.Composer || g.Label != f.Label || g.SpotifyID != f.SpotifyID || !strings.HasPrefix(g.Date, "2004") {
				t.Fatalf("read back %+v", g)
			}
			if g.TrackTotal != 11 || strings.Join(g.Genres, ", ") != "Rock, Indie" || g.Lyrics == "" {
				t.Fatalf("total/genre/lyrics %+v", g)
			}
			if g.Cover == nil || len(g.Cover.Data) == 0 || g.Cover.MIME != "image/jpeg" {
				t.Fatalf("cover missing")
			}
			if g.Provenance["ANTRA_SOURCE"] != "deezer" || g.Provenance["ANTRA_VERSION"] != "0.1.0" {
				t.Fatalf("provenance %v", g.Provenance)
			}
			if ext(p) == ".m4a" {
				if g.Explicit == nil || !*g.Explicit {
					t.Fatalf("advisory not explicit")
				}
			} else if g.UPC != f.UPC || g.ISWC != f.ISWC || len(g.AudioTraits) != 1 {
				t.Fatalf("barcode/iswc/traits %+v", g)
			}
			if ext(p) == ".flac" && (g.SyncedLyrics == "" || g.Cover.W != 300 || g.Cover.Depth != 24) {
				t.Fatalf("flac synced/picture %+v", g.Cover)
			}
			if ext(p) == ".mp3" {
				raw, _ := rawTags(p)
				if len(raw["SYLT"]) == 0 {
					t.Fatal("no SYLT")
				}
				b, _ := os.ReadFile(p)
				if !bytes.Equal(b[len(b)-128:len(b)-125], []byte("TAG")) {
					t.Fatal("no ID3v1 tag")
				}
				if b[3] != 3 {
					t.Fatalf("ID3 version %d, want 3", b[3])
				}
			}
			if ff, err := ffmpeg.Find(); err == nil {
				out, err := exec.Command(ff, "-v", "error", "-i", p, "-f", "ffmetadata", "-").Output()
				if err != nil {
					t.Fatalf("ffmetadata: %v", err)
				}
				low := strings.ToLower(string(out))
				for _, want := range []string{"title=mr. brightside", "album=hot fuss", "the killers", "2004"} {
					if !strings.Contains(low, want) {
						t.Fatalf("ffmpeg does not see %q in:\n%s", want, out)
					}
				}
			}
		})
	}
}

func TestAdvisory(t *testing.T) {
	for _, c := range []struct {
		e    *bool
		want string
	}{{nil, ""}, {bp(true), "1"}, {bp(false), "2"}} {
		p := copyFixture(t, "t_aac.m4a")
		if err := Write(p, Fields{Title: "x", Explicit: c.e}, Options{}); err != nil {
			t.Fatal(err)
		}
		raw, _ := rawTags(p)
		if got := strings.Join(raw["rtng"], ""); got != c.want {
			t.Fatalf("explicit %v: rtng %q want %q", c.e, got, c.want)
		}
	}
}

func TestDisabledAndEmptyLeaveExisting(t *testing.T) {
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			p := copyFixture(t, name)
			if err := Write(p, Fields{Album: "Old Album", Genres: []string{"Rock"}, Title: "A"}, Options{}); err != nil {
				t.Fatal(err)
			}
			if err := Write(p, Fields{Title: "B", Genres: []string{"Jazz"}}, Options{Disabled: map[string]bool{"genre": true}}); err != nil {
				t.Fatal(err)
			}
			g, err := Read(p)
			if err != nil {
				t.Fatal(err)
			}
			if g.Title != "B" || g.Album != "Old Album" || strings.Join(g.Genres, ",") != "Rock" {
				t.Fatalf("got title %q album %q genre %q", g.Title, g.Album, g.Genres)
			}
			if g.Cover != nil {
				t.Fatal("cover appeared")
			}
		})
	}
}

func TestCoverReplacedOnlyWhenGiven(t *testing.T) {
	for _, name := range []string{"t.flac", "t.mp3", "t_aac.m4a"} {
		p := copyFixture(t, name)
		c := testCover(t)
		if err := Write(p, Fields{Title: "A", Cover: c}, Options{}); err != nil {
			t.Fatal(err)
		}
		if err := Write(p, Fields{Title: "B"}, Options{}); err != nil {
			t.Fatal(err)
		}
		g, _ := Read(p)
		if g.Cover == nil || !bytes.Equal(g.Cover.Data, c.Data) {
			t.Fatalf("%s: cover lost", name)
		}
	}
}

func TestTagWriteIsAtomic(t *testing.T) {
	for _, name := range fixtures {
		p := copyFixture(t, name)
		before, _ := os.ReadFile(p)
		afterTempWrite = func(string) error { return errors.New("injected") }
		err := Write(p, fullFields(t), Options{})
		afterTempWrite = nil
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		after, _ := os.ReadFile(p)
		if !bytes.Equal(before, after) {
			t.Fatalf("%s: original changed", name)
		}
		ents, _ := os.ReadDir(filepath.Dir(p))
		if len(ents) != 1 {
			t.Fatalf("%s: leftover files %v", name, ents)
		}
	}
}

var durRe = regexp.MustCompile(`Duration: (\d+:\d+:\d+\.\d+)`)

func decodeCheck(t *testing.T, ff, p string) string {
	t.Helper()
	cmd := exec.Command(ff, "-hide_banner", "-v", "error", "-i", p, "-f", "null", "-")
	var se bytes.Buffer
	cmd.Stderr = &se
	if err := cmd.Run(); err != nil || se.Len() > 0 {
		t.Fatalf("decode %s: %v %s", filepath.Base(p), err, se.String())
	}
	info, _ := exec.Command(ff, "-hide_banner", "-i", p).CombinedOutput()
	m := durRe.FindSubmatch(info)
	if m == nil {
		t.Fatalf("no duration: %s", info)
	}
	return string(m[1])
}

func TestMP4OffsetsSurvive(t *testing.T) {
	ff := needFFmpeg(t)
	for _, name := range []string{"t_aac.m4a", "t_alac.m4a", "t_frag.m4a"} {
		p := copyFixture(t, name)
		d0 := decodeCheck(t, ff, p)
		sz0, _ := os.Stat(p)
		raw, _ := os.ReadFile(filepath.Join("testdata", "big.jpg"))
		big, err := ProcessCover(raw, 0, false, 95) // large cover: moov grows a lot
		if err != nil {
			t.Fatal(err)
		}
		f := fullFields(t)
		f.Cover = &big
		if err := Write(p, f, Options{}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sz1, _ := os.Stat(p)
		if sz1.Size() <= sz0.Size()+int64(len(big.Data)/2) {
			t.Fatalf("%s: moov did not grow", name)
		}
		if d1 := decodeCheck(t, ff, p); d1 != d0 {
			t.Fatalf("%s: duration %s -> %s", name, d0, d1)
		}
		// shrink again: offsets move the other way
		f.Cover = testCover(t)
		if err := Write(p, f, Options{}); err != nil {
			t.Fatal(err)
		}
		if d2 := decodeCheck(t, ff, p); d2 != d0 {
			t.Fatalf("%s: duration after shrink %s", name, d2)
		}
	}
}

func TestTagSurvivesBadArtwork(t *testing.T) {
	if _, err := ProcessCover([]byte("not an image at all"), 1000, false, 90); err == nil {
		t.Fatal("garbage accepted")
	}
	if _, err := ProcessCover(nil, 1000, false, 90); err == nil {
		t.Fatal("empty accepted")
	}
	for _, name := range fixtures {
		p := copyFixture(t, name)
		if err := Write(p, Fields{Title: "Only Text", Album: "Al"}, Options{}); err != nil {
			t.Fatal(err)
		}
		g, _ := Read(p)
		if g.Title != "Only Text" || g.Album != "Al" {
			t.Fatalf("%s: %+v", name, g)
		}
	}
}

func TestProcessCover(t *testing.T) {
	raw, _ := os.ReadFile(filepath.Join("testdata", "big.jpg"))
	c, err := ProcessCover(raw, 1000, false, 90)
	if err != nil {
		t.Fatal(err)
	}
	if c.W != 1000 || c.H != 667 || c.MIME != "image/jpeg" || c.Depth != 24 {
		t.Fatalf("capped cover %dx%d %s %d", c.W, c.H, c.MIME, c.Depth)
	}
	png, _ := os.ReadFile(filepath.Join("testdata", "alpha.png"))
	pc, err := ProcessCover(png, 1000, true, 90)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pc.Data, png) || pc.Depth != 32 || pc.W != 64 || pc.H != 48 || pc.MIME != "image/png" {
		t.Fatalf("png fast path %dx%d depth %d same=%v", pc.W, pc.H, pc.Depth, bytes.Equal(pc.Data, png))
	}
	// PNG resized keeps alpha
	pr, err := ProcessCover(png, 32, true, 90)
	if err != nil || pr.Depth != 32 || pr.W != 32 || bytes.Equal(pr.Data, png) {
		t.Fatalf("png resize %v %+v", err, pr.W)
	}
	// JPEG already small: fast path returns the same bytes
	small, _ := ProcessCover(raw, 300, false, 90)
	again, _ := ProcessCover(small.Data, 1000, false, 90)
	if !bytes.Equal(again.Data, small.Data) {
		t.Fatal("jpeg fast path re-encoded")
	}
	// a quality change re-encodes even when small
	if q, _ := ProcessCover(small.Data, 1000, false, 60); bytes.Equal(q.Data, small.Data) {
		t.Fatal("quality ignored")
	}
	// jpeg to png converts
	if p, _ := ProcessCover(small.Data, 0, true, 90); p.MIME != "image/png" || p.Depth != 24 {
		t.Fatalf("to png %s %d", p.MIME, p.Depth)
	}
}

func TestReplayGainTags(t *testing.T) {
	for _, name := range []string{"t.flac", "t.mp3", "t_aac.m4a"} {
		t.Run(name, func(t *testing.T) {
			p := copyFixture(t, name)
			if err := WriteReplayGain(p, &Gain{1, 0.5}, &Gain{2, 0.6}); err != nil {
				t.Fatal(err)
			}
			if err := seedLowerCaseRG(p); err != nil {
				t.Fatal(err)
			}
			if err := WriteReplayGain(p, &Gain{-6.5, 0.9876543}, nil); err != nil {
				t.Fatal(err)
			}
			raw, _ := rawTags(p)
			var gains, peaks, album []string
			for k, v := range raw {
				u := strings.ToUpper(k)
				switch {
				case strings.HasSuffix(u, "REPLAYGAIN_TRACK_GAIN"):
					gains = append(gains, v...)
				case strings.HasSuffix(u, "REPLAYGAIN_TRACK_PEAK"):
					peaks = append(peaks, v...)
				case strings.Contains(u, "REPLAYGAIN_ALBUM"):
					album = append(album, v...)
				}
			}
			if strings.Join(gains, "|") != "-6.50 dB" || strings.Join(peaks, "|") != "0.987654" || len(album) != 0 {
				t.Fatalf("gains %q peaks %q album %q (raw %v)", gains, peaks, album, raw)
			}
			if err := WriteReplayGain(p, &Gain{0.25, 1}, &Gain{-1, 1}); err != nil {
				t.Fatal(err)
			}
			raw, _ = rawTags(p)
			found := false
			for k, v := range raw {
				if strings.HasSuffix(strings.ToUpper(k), "REPLAYGAIN_ALBUM_GAIN") && strings.Join(v, "") == "-1.00 dB" {
					found = true
				}
				if strings.HasSuffix(strings.ToUpper(k), "REPLAYGAIN_TRACK_GAIN") && strings.Join(v, "") != "+0.25 dB" {
					t.Fatalf("track gain %q", v)
				}
			}
			if !found {
				t.Fatal("album gain missing")
			}
			if ff, err := ffmpeg.Find(); err == nil {
				_, err := ffmpeg.Probe(context.Background(), ff, p)
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestLRCToSYLT(t *testing.T) {
	got := lrcToSYLT("[ar:x]\n[00:02.5]b\n[00:01.05][00:03]a\nuntimed")
	want := []syltLine{{"a", 1050}, {"b", 2500}, {"a", 3000}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v", got)
		}
	}
}

func TestDateText(t *testing.T) {
	f := Fields{Date: "2024-04-12"}
	for _, c := range []struct{ fmt, want string }{{"iso", "2024-04-12"}, {"", "2024-04-12"}, {"year", "2024"}, {"dmy", "12/04/2024"}, {"mdy", "04/12/2024"}} {
		if g := dateText(f, c.fmt, false); g != c.want {
			t.Fatalf("%s: %s", c.fmt, g)
		}
	}
	if g := dateText(f, "dmy", true); g != "2024-04-12" {
		t.Fatal("id3 date not iso")
	}
	if g := dateText(Fields{Year: "1999"}, "dmy", false); g != "1999" {
		t.Fatal(g)
	}
}

func TestUnsupported(t *testing.T) {
	if err := Write("x.opus", Fields{}, Options{}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := Read("x.wav"); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}

// rawTags lists every text tag by its container key; for tests.
func rawTags(p string) (map[string][]string, error) {
	switch ext(p) {
	case ".mp3":
		return rawID3(p)
	case ".flac":
		out := map[string][]string{}
		err := editFLAC(p, func(m *flacMeta, _ *[]byte) error {
			for _, c := range m.vc.Comments {
				k, v, _ := strings.Cut(c, "=")
				out[k] = append(out[k], v)
			}
			return errors.New("read only")
		})
		if err != nil && err.Error() != "read only" {
			return nil, err
		}
		return out, nil
	}
	return rawMP4(p)
}

// seedLowerCaseRG adds case variants of ReplayGain tags that must be replaced.
func seedLowerCaseRG(p string) error {
	switch ext(p) {
	case ".flac":
		return editFLAC(p, func(m *flacMeta, _ *[]byte) error {
			m.vc.Comments = append(m.vc.Comments, "replaygain_track_gain=+9.00 dB", "Replaygain_Album_Gain=+1.00 dB")
			return nil
		})
	case ".mp3":
		return editMP3(p, false, func(tg *id3v2.Tag) {
			tg.AddUserDefinedTextFrame(id3v2.UserDefinedTextFrame{Encoding: u16, Description: "replaygain_track_gain", Value: "+9.00 dB"})
			tg.AddUserDefinedTextFrame(id3v2.UserDefinedTextFrame{Encoding: u16, Description: "replaygain_album_peak", Value: "1.0"})
		})
	}
	return editMP4(p, func(l *ilst) {
		*l = append(*l, item{"----:com.apple.iTunes:REPLAYGAIN_TRACK_GAIN", freeformItem(itunes, "REPLAYGAIN_TRACK_GAIN", "+9.00 dB")})
	})
}

func TestCoverDecodeBomb(t *testing.T) {
	png, _ := os.ReadFile(filepath.Join("testdata", "alpha.png"))
	b := bytes.Clone(png)
	// IHDR width/height at bytes 16..24; claim 40000x40000 and fix the CRC.
	binary.BigEndian.PutUint32(b[16:], 40000)
	binary.BigEndian.PutUint32(b[20:], 40000)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	if _, err := ProcessCover(b, 1000, false, 90); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("bomb accepted: %v", err)
	}
	runtime.ReadMemStats(&m1)
	if m1.TotalAlloc-m0.TotalAlloc > 64<<20 {
		t.Fatalf("allocated %d bytes", m1.TotalAlloc-m0.TotalAlloc)
	}
	binary.BigEndian.PutUint32(b[16:], 13000) // one side over 12000
	binary.BigEndian.PutUint32(b[20:], 10)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	if _, err := ProcessCover(b, 1000, false, 90); err == nil {
		t.Fatal("13000 px side accepted")
	}
}

func TestJPEGFlattensOnWhite(t *testing.T) {
	png, _ := os.ReadFile(filepath.Join("testdata", "alpha.png")) // red at 50% alpha
	c, err := ProcessCover(png, 0, false, 90)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(c.Data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := img.At(10, 10).RGBA()
	if r>>8 < 240 || g>>8 < 100 || bl>>8 < 100 { // red over white ≈ (255,128,128); over black would be (128,0,0)
		t.Fatalf("pixel %d,%d,%d", r>>8, g>>8, bl>>8)
	}
}

// QA (v3-sources): TXXX and USLT values started with junk in every reader but our own, because the
// id3 library wrote a stray 0 byte after a UTF-16 description. Checked on the raw bytes: after the
// description's 00 00 terminator the value's BOM must follow at once.
func TestMP3UserFramesSpecLayout(t *testing.T) {
	p := copyFixture(t, "t.mp3")
	if err := Write(p, Fields{Title: "x", ISRC: "GBDUW0000059", UPC: "724384960650", Lyrics: "Work it",
		Provenance: map[string]string{"ANTRA_SOURCE": "deezer"}}, Options{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := map[string]bool{"BARCODE": false, "ANTRA_SOURCE": false}
	for i := bytes.Index(b, []byte("TXXX")); i >= 0 && i+10 < len(b); {
		size := int(binary.BigEndian.Uint32(b[i+4 : i+8]))
		body := b[i+10 : i+10+size]
		d := bodyDesc(body)
		end := 3 + 2*len([]rune(d)) // enc + BOM + description units
		if body[0] != 1 || !bytes.Equal(body[end:end+4], []byte{0, 0, 0xFF, 0xFE}) {
			t.Fatalf("TXXX %q body % x", d, body)
		}
		want[d] = true
		n := bytes.Index(b[i+10+size:], []byte("TXXX"))
		if n < 0 {
			break
		}
		i += 10 + size + n
	}
	for d, seen := range want {
		if !seen {
			t.Fatalf("TXXX %s missing", d)
		}
	}
	u := bytes.Index(b, []byte("USLT"))
	if u < 0 || !bytes.Equal(b[u+10:u+10+8], []byte{1, 'e', 'n', 'g', 0xFF, 0xFE, 0, 0}) || !bytes.Equal(b[u+18:u+20], []byte{0xFF, 0xFE}) {
		t.Fatalf("USLT % x", b[u+10:u+24])
	}
	g, err := Read(p)
	if err != nil || g.UPC != "724384960650" || g.Lyrics != "Work it" || g.Provenance["ANTRA_SOURCE"] != "deezer" {
		t.Fatalf("read back %+v %v", g, err)
	}
}

func TestMP3BadHeaderSize(t *testing.T) {
	p := copyFixture(t, "t.mp3")
	b, _ := os.ReadFile(p)
	hdr := []byte{'I', 'D', '3', 3, 0, 0, 0x7f, 0x7f, 0x7f, 0x7f} // ~256 MB claimed
	bad := append(hdr, b...)
	os.WriteFile(p, bad, 0o644)
	if err := Write(p, Fields{Title: "x"}, Options{}); err == nil {
		t.Fatal("bad header accepted")
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(after, bad) {
		t.Fatal("file changed")
	}
}
