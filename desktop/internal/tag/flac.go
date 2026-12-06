package tag

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
)

// flacMeta is the editable view of a FLAC file's metadata.
type flacMeta struct {
	file *flac.File
	vc   *flacvorbis.MetaDataBlockVorbisComment
}

func (m *flacMeta) set(key string, vals ...string) {
	m.del(key)
	for _, v := range vals {
		m.vc.Comments = append(m.vc.Comments, key+"="+v)
	}
}

// del removes every comment named key, in any letter case.
func (m *flacMeta) del(key string) {
	out := m.vc.Comments[:0]
	for _, c := range m.vc.Comments {
		k, _, _ := strings.Cut(c, "=")
		if !strings.EqualFold(k, key) {
			out = append(out, c)
		}
	}
	m.vc.Comments = out
}

func (m *flacMeta) get(key string) []string {
	var out []string
	for _, c := range m.vc.Comments {
		if k, v, ok := strings.Cut(c, "="); ok && strings.EqualFold(k, key) {
			out = append(out, v)
		}
	}
	return out
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// openFLAC parses metadata only; the reader is left at the first audio frame.
func openFLAC(r io.Reader) (*flacMeta, error) {
	f, err := flac.ParseMetadata(r)
	if err != nil {
		return nil, err
	}
	m := &flacMeta{file: f}
	for _, b := range f.Meta {
		if b.Type == flac.VorbisComment {
			if m.vc, err = flacvorbis.ParseFromMetaDataBlock(*b); err != nil {
				return nil, err
			}
			break
		}
	}
	if m.vc == nil {
		m.vc = flacvorbis.New()
	}
	return m, nil
}

// editFLAC rewrites path with edit applied to its metadata.
func editFLAC(path string, edit func(m *flacMeta, pic *[]byte) error) error {
	return replaceFile(path, func(w io.Writer) error {
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		m, err := openFLAC(src)
		if err != nil {
			return err
		}
		var pic []byte // nil = keep pictures; set = replace all with this block
		if err := edit(m, &pic); err != nil {
			return err
		}
		vcBlock := m.vc.Marshal()
		if len(vcBlock.Data) >= 1<<24 || len(pic) >= 1<<24 {
			return errors.New("tag: FLAC metadata block too large")
		}
		var blocks []*flac.MetaDataBlock
		vcDone := false
		for _, b := range m.file.Meta {
			switch {
			case b.Type == flac.VorbisComment:
				if !vcDone {
					blocks = append(blocks, &vcBlock)
					vcDone = true
				}
			case b.Type == flac.Picture && pic != nil:
			case b.Type == flac.Padding:
			default:
				blocks = append(blocks, b)
			}
		}
		if !vcDone {
			blocks = append(blocks, &vcBlock)
		}
		if pic != nil {
			blocks = append(blocks, &flac.MetaDataBlock{Type: flac.Picture, Data: pic})
		}
		blocks = append(blocks, &flac.MetaDataBlock{Type: flac.Padding, Data: make([]byte, 1024)})
		if _, err := w.Write([]byte("fLaC")); err != nil {
			return err
		}
		for i, b := range blocks {
			if _, err := w.Write(b.Marshal(i == len(blocks)-1)); err != nil {
				return err
			}
		}
		_, err = io.Copy(w, src)
		return err
	})
}

func writeFLAC(path string, f Fields, o Options) error {
	return editFLAC(path, func(m *flacMeta, pic *[]byte) error {
		if f.Title != "" && o.want("title") {
			m.set("TITLE", f.Title)
		}
		if a := artistValues(f.Artists, f.Separator); len(a) > 0 && o.want("artist") {
			m.set("ARTIST", a...)
		}
		if a := joined(f.AlbumArtists, f.Separator); a != "" && o.want("album_artist") {
			m.set("ALBUMARTIST", a)
		}
		if f.Album != "" && o.want("album") {
			m.set("ALBUM", f.Album)
		}
		if d := dateText(f, o.DateFormat, false); d != "" && o.want("date") {
			m.set("DATE", d)
		}
		if y := yearText(f); y != "" && o.want("year") {
			m.set("YEAR", y)
		}
		if f.Track > 0 && o.want("track_number") {
			m.set("TRACKNUMBER", trackText(f, o))
		}
		if f.Disc > 0 && o.want("disc_number") {
			m.set("DISCNUMBER", strconv.Itoa(f.Disc))
		}
		setList := func(key, id string, v []string) {
			if v = nonEmpty(v); len(v) > 0 && o.want(id) {
				m.set(key, v...)
			}
		}
		setOne := func(key, id, v string) {
			if v != "" && o.want(id) {
				m.set(key, v)
			}
		}
		setList("GENRE", "genre", f.Genres)
		setOne("ISRC", "isrc", f.ISRC)
		setOne("BARCODE", "barcode", f.UPC)
		setOne("ISWC", "iswc", f.ISWC)
		setList("AUDIO_TRAITS", "audio_traits", f.AudioTraits)
		setOne("SPOTIFY_ID", "spotify_id", f.SpotifyID)
		setOne("COMPOSER", "composer", f.Composer)
		setOne("ORGANIZATION", "label", f.Label)
		plain, synced := lyricTexts(f, o)
		setOne("SYNCEDLYRICS", "synced_lyrics", synced)
		setOne("LYRICS", "lyrics", plain)
		for _, k := range sortedKeys(f.Provenance) {
			if v := f.Provenance[k]; v != "" {
				m.set(k, v)
			}
		}
		if f.Cover != nil && len(f.Cover.Data) > 0 && o.want("cover") {
			*pic = flacPicture(*f.Cover)
		}
		return nil
	})
}

// flacPicture builds a front-cover METADATA_BLOCK_PICTURE.
func flacPicture(c Cover) []byte {
	var b bytes.Buffer
	u := func(v int) { binary.Write(&b, binary.BigEndian, uint32(v)) }
	u(3)
	u(len(c.MIME))
	b.WriteString(c.MIME)
	u(len("Cover"))
	b.WriteString("Cover")
	u(c.W)
	u(c.H)
	u(c.Depth)
	u(0)
	u(len(c.Data))
	b.Write(c.Data)
	return b.Bytes()
}

func parseFLACPicture(d []byte) (Cover, int, bool) {
	r := bytes.NewReader(d)
	var n uint32
	u := func() int { binary.Read(r, binary.BigEndian, &n); return int(n) }
	str := func() string {
		l := u()
		if l > r.Len() {
			return ""
		}
		s := make([]byte, l)
		r.Read(s)
		return string(s)
	}
	typ := u()
	mime := str()
	str()
	c := Cover{MIME: mime, W: u(), H: u(), Depth: u()}
	u()
	l := u()
	if l > r.Len() {
		return Cover{}, 0, false
	}
	c.Data = make([]byte, l)
	r.Read(c.Data)
	return c, typ, true
}

func readFLAC(path string) (Fields, error) {
	src, err := os.Open(path)
	if err != nil {
		return Fields{}, err
	}
	defer src.Close()
	m, err := openFLAC(src)
	if err != nil {
		return Fields{}, err
	}
	g := func(k string) string { return first(m.get(k)) }
	f := Fields{
		Title: g("TITLE"), Artists: m.get("ARTIST"), Album: g("ALBUM"), Date: g("DATE"), Year: g("YEAR"),
		Genres: m.get("GENRE"), Label: g("ORGANIZATION"), Composer: g("COMPOSER"), ISRC: g("ISRC"),
		UPC: g("BARCODE"), ISWC: g("ISWC"), SpotifyID: g("SPOTIFY_ID"), AudioTraits: m.get("AUDIO_TRAITS"),
		Lyrics: g("LYRICS"), SyncedLyrics: g("SYNCEDLYRICS"),
	}
	if a := g("ALBUMARTIST"); a != "" {
		f.AlbumArtists = []string{a}
	}
	f.Track, f.TrackTotal = parseNum(g("TRACKNUMBER"))
	f.Disc, _ = parseNum(g("DISCNUMBER"))
	f.Provenance = provenanceFrom(func(k string) string { return g(k) })
	for _, b := range m.file.Meta {
		if b.Type == flac.Picture {
			if c, typ, ok := parseFLACPicture(b.Data); ok && (f.Cover == nil || typ == 3) {
				cc := c
				f.Cover = &cc
			}
		}
	}
	return f, nil
}

var provenanceKeys = []string{"ANTRA_VERSION", "ANTRA_DOWNLOADED", "ANTRA_SOURCE"}

func provenanceFrom(get func(string) string) map[string]string {
	var p map[string]string
	for _, k := range provenanceKeys {
		if v := get(k); v != "" {
			if p == nil {
				p = map[string]string{}
			}
			p[k] = v
		}
	}
	return p
}

func rgFLAC(path string, vals map[string]string, remove map[string]bool) error {
	return editFLAC(path, func(m *flacMeta, _ *[]byte) error {
		for k := range remove {
			m.del(k)
		}
		for _, k := range sortedKeys(vals) {
			m.set(k, vals[k])
		}
		return nil
	})
}
