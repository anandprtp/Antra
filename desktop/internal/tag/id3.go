package tag

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/bogem/id3v2/v2"
)

var u16 = id3v2.EncodingUTF16 // ID3v2.3 has no UTF-8

// mp3Layout locates the ID3v2 tag, the audio and an ID3v1 tag in an MP3.
type mp3Layout struct {
	tagEnd, audioEnd, size int64
	hasV1                  bool
}

func scanMP3(f *os.File) (mp3Layout, error) {
	st, err := f.Stat()
	if err != nil {
		return mp3Layout{}, err
	}
	l := mp3Layout{size: st.Size(), audioEnd: st.Size()}
	h := make([]byte, 10)
	if n, _ := f.ReadAt(h, 0); n == 10 && string(h[:3]) == "ID3" {
		sz := int64(h[6]&0x7f)<<21 | int64(h[7]&0x7f)<<14 | int64(h[8]&0x7f)<<7 | int64(h[9]&0x7f)
		l.tagEnd = 10 + sz
		if h[5]&0x10 != 0 {
			l.tagEnd += 10
		}
		if l.tagEnd > l.size {
			return mp3Layout{}, errors.New("tag: ID3v2 header claims a size past the end of the file")
		}
	}
	if l.size-l.tagEnd >= 128 {
		t := make([]byte, 3)
		if _, err := f.ReadAt(t, l.size-128); err == nil && string(t) == "TAG" {
			l.hasV1, l.audioEnd = true, l.size-128
		}
	}
	return l, nil
}

func parseID3(f *os.File, l mp3Layout) (*id3v2.Tag, error) {
	tag, err := id3v2.ParseReader(io.NewSectionReader(f, 0, l.tagEnd), id3v2.Options{Parse: true})
	if err != nil {
		return nil, err
	}
	return tag, nil
}

// editMP3 rewrites path as ID3v2.3 + audio (+ ID3v1 when v1 is set; otherwise
// any existing ID3v1 is kept as it was).
func editMP3(path string, v1 bool, edit func(t *id3v2.Tag)) error {
	return replaceFile(path, func(w io.Writer) error {
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		l, err := scanMP3(src)
		if err != nil {
			return err
		}
		t, err := parseID3(src, l)
		if err != nil {
			return err
		}
		toV23(t)
		edit(t)
		specUserFrames(t)
		if _, err := t.WriteTo(w); err != nil {
			return err
		}
		if _, err := io.Copy(w, io.NewSectionReader(src, l.tagEnd, l.audioEnd-l.tagEnd)); err != nil {
			return err
		}
		switch {
		case v1:
			_, err = w.Write(id3v1(t))
		case l.hasV1:
			_, err = io.Copy(w, io.NewSectionReader(src, l.audioEnd, 128))
		}
		return err
	})
}

// toV23 makes a parsed tag valid ID3v2.3: UTF-16 text and TYER/TDAT dates.
func toV23(t *id3v2.Tag) {
	t.SetVersion(3)
	t.SetDefaultEncoding(u16)
	for id, frames := range t.AllFrames() {
		var fixed []id3v2.Framer
		changed := false
		for _, fr := range frames {
			switch v := fr.(type) {
			case id3v2.TextFrame:
				if v.Encoding.Equals(id3v2.EncodingUTF8) {
					v.Encoding, changed = u16, true
				}
				fr = v
			case id3v2.UserDefinedTextFrame:
				if v.Encoding.Equals(id3v2.EncodingUTF8) {
					v.Encoding, changed = u16, true
				}
				fr = v
			case id3v2.UnsynchronisedLyricsFrame:
				if v.Encoding.Equals(id3v2.EncodingUTF8) {
					v.Encoding, changed = u16, true
				}
				fr = v
			case id3v2.CommentFrame:
				if v.Encoding.Equals(id3v2.EncodingUTF8) {
					v.Encoding, changed = u16, true
				}
				fr = v
			case id3v2.PictureFrame:
				if v.Encoding.Equals(id3v2.EncodingUTF8) {
					v.Encoding, changed = u16, true
				}
				fr = v
			}
			fixed = append(fixed, fr)
		}
		if changed {
			t.DeleteFrames(id)
			for _, fr := range fixed {
				t.AddFrame(id, fr)
			}
		}
	}
	if d := t.GetTextFrame("TDRC").Text; d != "" {
		t.DeleteFrames("TDRC")
		if t.GetTextFrame("TYER").Text == "" {
			setID3Date(t, d, false)
		}
	}
}

func setID3Date(t *id3v2.Tag, d string, yearOnly bool) {
	t.DeleteFrames("TDRC")
	t.DeleteFrames("TYER")
	t.DeleteFrames("TDAT")
	t.DeleteFrames("TIME")
	if len(d) < 4 || !isDigits(d[:4]) {
		return
	}
	t.AddTextFrame("TYER", u16, d[:4])
	if m := fullDate.FindStringSubmatch(d); m != nil && !yearOnly {
		t.AddTextFrame("TDAT", u16, m[3]+m[2])
	}
}

// setTXXX replaces user text frames whose description matches desc in any case.
func setTXXX(t *id3v2.Tag, desc, val string) {
	delTXXX(t, map[string]bool{strings.ToUpper(desc): true})
	if val != "" {
		t.AddFrame("TXXX", id3v2.UnknownFrame{Body: txxxBody(desc, val)})
	}
}

func delTXXX(t *id3v2.Tag, upper map[string]bool) {
	frames := t.GetFrames("TXXX")
	t.DeleteFrames("TXXX")
	for _, fr := range frames {
		if u, ok := fr.(id3v2.UserDefinedTextFrame); ok && upper[strings.ToUpper(u.Description)] {
			continue
		}
		if u, ok := fr.(id3v2.UnknownFrame); ok && upper[strings.ToUpper(bodyDesc(u.Body))] {
			continue
		}
		t.AddFrame("TXXX", fr)
	}
}

// id3v2 v2.1.4 appends a stray 0 byte to big-endian UTF-16 text that does not end in 0, which in
// TXXX and USLT lands between the description and the value: every other reader then sees junk at
// the start of the value (QA: "\ufe00\xffGBDUW0000059"). These two frames are written by hand.

// txxxBody: UTF-16 with BOM, description, terminator, value.
func txxxBody(desc, val string) []byte {
	b := append([]byte{1}, utf16BOM(desc)...)
	v := utf16BOM(val)
	return append(b, v[:len(v)-2]...)
}

// specUserFrames re-writes every TXXX and USLT the library would write (kept from the file or added
// elsewhere) in the correct layout, so re-tagging also heals files written before the fix.
func specUserFrames(t *id3v2.Tag) {
	tx := t.GetFrames("TXXX")
	t.DeleteFrames("TXXX")
	for _, fr := range tx {
		if u, ok := fr.(id3v2.UserDefinedTextFrame); ok {
			fr = id3v2.UnknownFrame{Body: txxxBody(u.Description, u.Value)}
		}
		t.AddFrame("TXXX", fr)
	}
	ly := t.GetFrames("USLT")
	t.DeleteFrames("USLT")
	for _, fr := range ly {
		if u, ok := fr.(id3v2.UnsynchronisedLyricsFrame); ok {
			fr = id3v2.UnknownFrame{Body: usltBody(u.Lyrics)}
		}
		t.AddFrame("USLT", fr)
	}
}

// usltBody: UTF-16 with BOM, "eng", empty description, lyrics.
func usltBody(text string) []byte {
	b := append([]byte{1, 'e', 'n', 'g'}, utf16BOM("")...)
	v := utf16BOM(text)
	return append(b, v[:len(v)-2]...)
}

// bodyDesc reads the description of a TXXX body written by txxxBody.
func bodyDesc(b []byte) string {
	if len(b) < 3 || b[0] != 1 {
		return ""
	}
	var u []uint16
	for i := 3; i+1 < len(b); i += 2 {
		c := uint16(b[i]) | uint16(b[i+1])<<8
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func getTXXX(t *id3v2.Tag, desc string) string {
	for _, fr := range t.GetFrames("TXXX") {
		if u, ok := fr.(id3v2.UserDefinedTextFrame); ok && strings.EqualFold(u.Description, desc) {
			return u.Value
		}
	}
	return ""
}

func writeMP3(path string, f Fields, o Options) error {
	return editMP3(path, o.ID3v1, func(t *id3v2.Tag) {
		text := func(id, tag, v string) {
			if v != "" && o.want(tag) {
				t.DeleteFrames(id)
				t.AddTextFrame(id, u16, v)
			}
		}
		text("TIT2", "title", f.Title)
		text("TPE1", "artist", joined(f.Artists, f.Separator))
		text("TPE2", "album_artist", joined(f.AlbumArtists, f.Separator))
		text("TALB", "album", f.Album)
		if d := dateText(f, o.DateFormat, true); d != "" && o.want("date") {
			setID3Date(t, d, o.DateFormat == "year")
		}
		if f.Track > 0 {
			text("TRCK", "track_number", trackText(f, o))
		}
		if f.Disc > 0 {
			text("TPOS", "disc_number", strconv.Itoa(f.Disc))
		}
		text("TCON", "genre", strings.Join(nonEmpty(f.Genres), ", "))
		text("TSRC", "isrc", f.ISRC)
		text("TCOM", "composer", f.Composer)
		text("TPUB", "label", f.Label)
		txxx := func(desc, tag, v string) {
			if v != "" && o.want(tag) {
				setTXXX(t, desc, v)
			}
		}
		txxx("BARCODE", "barcode", f.UPC)
		txxx("ISWC", "iswc", f.ISWC)
		txxx("AUDIO_TRAITS", "audio_traits", strings.Join(nonEmpty(f.AudioTraits), ", "))
		txxx("SPOTIFYID", "spotify_id", f.SpotifyID)
		for _, k := range sortedKeys(f.Provenance) {
			if v := f.Provenance[k]; v != "" {
				setTXXX(t, k, v)
			}
		}
		plain, synced := lyricTexts(f, o)
		if plain != "" {
			t.DeleteFrames("USLT")
			t.AddFrame("USLT", id3v2.UnknownFrame{Body: usltBody(plain)})
		}
		if lines := lrcToSYLT(synced); len(lines) > 0 {
			t.DeleteFrames("SYLT")
			t.AddFrame("SYLT", id3v2.UnknownFrame{Body: syltBody(lines)})
		}
		if f.Cover != nil && len(f.Cover.Data) > 0 && o.want("cover") {
			t.DeleteFrames("APIC")
			t.AddAttachedPicture(id3v2.PictureFrame{Encoding: u16, MimeType: f.Cover.MIME, PictureType: id3v2.PTFrontCover, Description: "Cover", Picture: f.Cover.Data})
		}
	})
}

func utf16BOM(s string) []byte {
	b := []byte{0xFF, 0xFE}
	for _, r := range utf16.Encode([]rune(s)) {
		b = append(b, byte(r), byte(r>>8))
	}
	return append(b, 0, 0)
}

// syltBody: UTF-16, "eng", millisecond stamps, content type lyrics, empty descriptor.
func syltBody(lines []syltLine) []byte {
	b := []byte{1, 'e', 'n', 'g', 2, 1}
	b = append(b, utf16BOM("")...)
	for _, l := range lines {
		b = append(b, utf16BOM(l.text)...)
		b = binary.BigEndian.AppendUint32(b, l.ms)
	}
	return b
}

// id3v1 builds the legacy 128-byte tag from the final v2 values.
func id3v1(t *id3v2.Tag) []byte {
	b := make([]byte, 128)
	copy(b, "TAG")
	put := func(off, n int, s string) {
		var out []byte
		for _, r := range s {
			if r > 0xff {
				r = '?'
			}
			out = append(out, byte(r))
		}
		if len(out) > n {
			out = out[:n]
		}
		copy(b[off:], out)
	}
	put(3, 30, t.GetTextFrame("TIT2").Text)
	put(33, 30, t.GetTextFrame("TPE1").Text)
	put(63, 30, t.GetTextFrame("TALB").Text)
	put(93, 4, t.GetTextFrame("TYER").Text)
	if n, _ := parseNum(t.GetTextFrame("TRCK").Text); n > 0 && n < 256 {
		b[126] = byte(n) // ID3v1.1: byte 125 stays 0
	}
	b[127] = 255
	return b
}

func readMP3(path string) (Fields, error) {
	src, err := os.Open(path)
	if err != nil {
		return Fields{}, err
	}
	defer src.Close()
	l, err := scanMP3(src)
	if err != nil {
		return Fields{}, err
	}
	t, err := parseID3(src, l)
	if err != nil {
		return Fields{}, err
	}
	tx := func(id string) string { return t.GetTextFrame(id).Text }
	split := func(s string) []string { return nonEmpty(strings.Split(s, ", ")) }
	f := Fields{
		Title: tx("TIT2"), Album: tx("TALB"), Genres: split(tx("TCON")), ISRC: tx("TSRC"),
		Composer: tx("TCOM"), Label: tx("TPUB"), UPC: getTXXX(t, "BARCODE"), ISWC: getTXXX(t, "ISWC"),
		AudioTraits: split(getTXXX(t, "AUDIO_TRAITS")), SpotifyID: getTXXX(t, "SPOTIFYID"),
	}
	if a := tx("TPE1"); a != "" {
		f.Artists = []string{a}
	}
	if a := tx("TPE2"); a != "" {
		f.AlbumArtists = []string{a}
	}
	f.Year = tx("TYER")
	f.Date = f.Year
	if d := tx("TDAT"); len(d) == 4 && f.Year != "" {
		f.Date = f.Year + "-" + d[2:] + "-" + d[:2]
	}
	if d := tx("TDRC"); d != "" {
		f.Date = d
	}
	f.Track, f.TrackTotal = parseNum(tx("TRCK"))
	f.Disc, _ = parseNum(tx("TPOS"))
	if fr, ok := t.GetLastFrame("USLT").(id3v2.UnsynchronisedLyricsFrame); ok {
		f.Lyrics = fr.Lyrics
	}
	for _, fr := range t.GetFrames("APIC") {
		if p, ok := fr.(id3v2.PictureFrame); ok && (f.Cover == nil || p.PictureType == id3v2.PTFrontCover) {
			f.Cover = &Cover{Data: p.Picture, MIME: p.MimeType}
		}
	}
	f.Provenance = provenanceFrom(func(k string) string { return getTXXX(t, k) })
	return f, nil
}

func rgMP3(path string, vals map[string]string, remove map[string]bool) error {
	return editMP3(path, false, func(t *id3v2.Tag) {
		delTXXX(t, remove)
		for _, k := range sortedKeys(vals) {
			setTXXX(t, k, vals[k])
		}
	})
}

// rawID3 lists frame texts by id ("TXXX:<desc>" for user frames); for tests.
func rawID3(path string) (map[string][]string, error) {
	src, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	l, err := scanMP3(src)
	if err != nil {
		return nil, err
	}
	t, err := parseID3(src, l)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for id, frames := range t.AllFrames() {
		for _, fr := range frames {
			switch v := fr.(type) {
			case id3v2.TextFrame:
				out[id] = append(out[id], v.Text)
			case id3v2.UserDefinedTextFrame:
				out["TXXX:"+v.Description] = append(out["TXXX:"+v.Description], v.Value)
			case id3v2.UnknownFrame:
				out[id] = append(out[id], string(bytes.Clone(v.Body)))
			}
		}
	}
	return out, nil
}
