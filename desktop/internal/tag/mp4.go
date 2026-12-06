package tag

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// MP4 layout: tags live in moov/udta/meta/ilst. When moov sits before the
// audio and changes size, every absolute offset that points past it is moved
// by the same amount: stco/co64 chunk offsets, and for fragmented files the
// tfhd base data offsets and the mfra/tfra moof offsets.

var errBadMP4 = errors.New("tag: malformed MP4")

type topBox struct {
	typ             string
	off, hdr, total int64
}

func scanTop(f io.ReaderAt, size int64) ([]topBox, error) {
	var out []topBox
	h := make([]byte, 16)
	for off := int64(0); off < size; {
		if size-off < 8 {
			break // trailing junk
		}
		if _, err := f.ReadAt(h[:8], off); err != nil {
			return nil, err
		}
		total, hdr := int64(binary.BigEndian.Uint32(h)), int64(8)
		switch total {
		case 1:
			if _, err := f.ReadAt(h[8:16], off+8); err != nil {
				return nil, err
			}
			total, hdr = int64(binary.BigEndian.Uint64(h[8:16])), 16
		case 0:
			total = size - off
		}
		if total < hdr || off+total > size {
			return nil, errBadMP4
		}
		out = append(out, topBox{string(h[4:8]), off, hdr, total})
		off += total
	}
	return out, nil
}

type child struct {
	typ             string
	start, hdr, end int // indexes into the parent's content slice
}

func children(b []byte) ([]child, error) {
	var out []child
	for i := 0; i < len(b); {
		if len(b)-i < 8 {
			return nil, errBadMP4
		}
		n, hdr := int(binary.BigEndian.Uint32(b[i:])), 8
		switch n {
		case 1:
			if len(b)-i < 16 {
				return nil, errBadMP4
			}
			n, hdr = int(binary.BigEndian.Uint64(b[i+8:])), 16
		case 0:
			n = len(b) - i
		}
		if n < hdr || i+n > len(b) {
			return nil, errBadMP4
		}
		out = append(out, child{string(b[i+4 : i+8]), i, hdr, i + n})
		i += n
	}
	return out, nil
}

func (c child) content(b []byte) []byte { return b[c.start+c.hdr : c.end] }

func mkbox(typ string, content ...[]byte) []byte {
	n := 8
	for _, c := range content {
		n += len(c)
	}
	b := make([]byte, 8, n)
	binary.BigEndian.PutUint32(b, uint32(n))
	copy(b[4:], typ)
	for _, c := range content {
		b = append(b, c...)
	}
	return b
}

// editChild replaces the first child typ (or appends one) with fn's content.
func editChild(b []byte, typ string, fn func(content []byte, found bool) ([]byte, error)) ([]byte, error) {
	cs, err := children(b)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.typ == typ {
			nc, err := fn(c.content(b), true)
			if err != nil {
				return nil, err
			}
			out := append([]byte{}, b[:c.start]...)
			out = append(out, mkbox(typ, nc)...)
			return append(out, b[c.end:]...), nil
		}
	}
	nc, err := fn(nil, false)
	if err != nil {
		return nil, err
	}
	return append(append([]byte{}, b...), mkbox(typ, nc)...), nil
}

func findChild(b []byte, typ string) ([]byte, bool) {
	cs, err := children(b)
	if err != nil {
		return nil, false
	}
	for _, c := range cs {
		if c.typ == typ {
			return c.content(b), true
		}
	}
	return nil, false
}

// metaChildren splits a meta box into its full-box prefix (absent in the
// QuickTime form) and its children.
func metaChildren(m []byte) (prefix, kids []byte) {
	if len(m) >= 8 && string(m[4:8]) == "hdlr" {
		return nil, m
	}
	if len(m) < 4 {
		return []byte{0, 0, 0, 0}, nil
	}
	return m[:4], m[4:]
}

var hdlrMdir = append([]byte{0, 0, 0, 0, 0, 0, 0, 0}, []byte("mdirappl\x00\x00\x00\x00\x00\x00\x00\x00\x00")...)

type item struct {
	key string // atom name, or "----:<mean>:<name>"
	raw []byte // the whole item box
}

type ilst []item

func parseIlst(b []byte) (ilst, error) {
	cs, err := children(b)
	if err != nil {
		return nil, err
	}
	var out ilst
	for _, c := range cs {
		key := c.typ
		if key == "----" {
			var mean, name string
			kids, _ := children(c.content(b))
			for _, k := range kids {
				v := k.content(c.content(b))
				if len(v) < 4 {
					continue
				}
				switch k.typ {
				case "mean":
					mean = string(v[4:])
				case "name":
					name = string(v[4:])
				}
			}
			key = "----:" + mean + ":" + name
		}
		out = append(out, item{key, append([]byte{}, b[c.start:c.end]...)})
	}
	return out, nil
}

// put replaces every item with this key (case-insensitive) by raw, keeping the first position.
func (l *ilst) put(key string, raw []byte) {
	out := (*l)[:0]
	placed := false
	for _, it := range *l {
		if sameKey(it.key, key) {
			if !placed {
				out = append(out, item{key, raw})
				placed = true
			}
			continue
		}
		out = append(out, it)
	}
	if !placed {
		out = append(out, item{key, raw})
	}
	*l = out
}

// sameKey: freeform names match in any case (ReplayGain variants); atom names
// match exactly (EqualFold would treat any two non-UTF-8 bytes like © as equal).
func sameKey(a, b string) bool {
	if strings.HasPrefix(a, "----:") && strings.HasPrefix(b, "----:") {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (l *ilst) del(key string) {
	out := (*l)[:0]
	for _, it := range *l {
		if !sameKey(it.key, key) {
			out = append(out, it)
		}
	}
	*l = out
}

// values returns each data atom's (type, payload) for key.
func (l ilst) values(key string) (types []uint32, vals [][]byte) {
	for _, it := range l {
		if sameKey(it.key, key) {
			t, v := it.data()
			types, vals = append(types, t...), append(vals, v...)
		}
	}
	return
}

func (it item) data() (types []uint32, vals [][]byte) {
	cs, err := children(it.raw)
	if err != nil || len(cs) != 1 {
		return
	}
	body := cs[0].content(it.raw)
	kids, _ := children(body)
	for _, k := range kids {
		d := k.content(body)
		if k.typ == "data" && len(d) >= 8 {
			types = append(types, binary.BigEndian.Uint32(d)&0xffffff)
			vals = append(vals, d[8:])
		}
	}
	return
}

func (l ilst) texts(key string) []string {
	_, vals := l.values(key)
	var out []string
	for _, v := range vals {
		out = append(out, string(v))
	}
	return out
}

func dataAtom(typ uint32, payload []byte) []byte {
	h := make([]byte, 8)
	binary.BigEndian.PutUint32(h, typ)
	return mkbox("data", h, payload)
}

func textItem(atom string, vals ...string) []byte {
	var ds [][]byte
	for _, v := range vals {
		ds = append(ds, dataAtom(1, []byte(v)))
	}
	return mkbox(atom, ds...)
}

func freeformKey(mean, name string) string { return "----:" + mean + ":" + name }

func freeformItem(mean, name, val string) []byte {
	z := []byte{0, 0, 0, 0}
	return mkbox("----", mkbox("mean", z, []byte(mean)), mkbox("name", z, []byte(name)), dataAtom(1, []byte(val)))
}

const itunes = "com.apple.iTunes"

func pairItem(atom string, n, total int, size int) []byte {
	p := make([]byte, size)
	binary.BigEndian.PutUint16(p[2:], uint16(n))
	binary.BigEndian.PutUint16(p[4:], uint16(total))
	return mkbox(atom, dataAtom(0, p))
}

// editMP4 rewrites path with edit applied to its ilst.
func editMP4(path string, edit func(l *ilst)) error {
	return replaceFile(path, func(w io.Writer) error {
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		st, err := src.Stat()
		if err != nil {
			return err
		}
		tops, err := scanTop(src, st.Size())
		if err != nil {
			return err
		}
		mi := -1
		for i, b := range tops {
			if b.typ == "moov" {
				mi = i
				break
			}
		}
		if mi < 0 {
			return errors.New("tag: MP4 has no moov box")
		}
		mv := tops[mi]
		moov := make([]byte, mv.total-mv.hdr)
		if _, err := src.ReadAt(moov, mv.off+mv.hdr); err != nil {
			return err
		}
		content, err := editChild(moov, "udta", func(u []byte, _ bool) ([]byte, error) {
			return editChild(u, "meta", func(m []byte, found bool) ([]byte, error) {
				prefix, kids := []byte{0, 0, 0, 0}, []byte(nil)
				if found {
					prefix, kids = metaChildren(m)
				}
				if _, ok := findChild(kids, "hdlr"); !ok {
					kids = append(mkbox("hdlr", hdlrMdir), kids...)
				}
				kids, err := editChild(kids, "ilst", func(il []byte, _ bool) ([]byte, error) {
					items, err := parseIlst(il)
					if err != nil {
						return nil, err
					}
					edit(&items)
					var out []byte
					for _, it := range items {
						out = append(out, it.raw...)
					}
					return out, nil
				})
				if err != nil {
					return nil, err
				}
				return append(append([]byte{}, prefix...), kids...), nil
			})
		})
		if err != nil {
			return err
		}
		newMoov := mkbox("moov", content)
		end := mv.off + mv.total // everything at or past here moves by delta
		delta := int64(len(newMoov)) - mv.total
		if delta != 0 {
			if err := shiftOffsets(newMoov, end, delta); err != nil {
				return err
			}
		}
		if _, err := io.Copy(w, io.NewSectionReader(src, 0, mv.off)); err != nil {
			return err
		}
		if _, err := w.Write(newMoov); err != nil {
			return err
		}
		for _, b := range tops[mi+1:] {
			if delta != 0 && (b.typ == "moof" || b.typ == "mfra") {
				buf := make([]byte, b.total)
				if _, err := src.ReadAt(buf, b.off); err != nil {
					return err
				}
				if err := shiftBox(b.typ, buf[b.hdr:], end, delta); err != nil {
					return err
				}
				if _, err := w.Write(buf); err != nil {
					return err
				}
				continue
			}
			if _, err := io.Copy(w, io.NewSectionReader(src, b.off, b.total)); err != nil {
				return err
			}
		}
		return nil
	})
}

// shiftOffsets walks a whole box (header included) and moves absolute offsets >= end.
func shiftOffsets(box []byte, end, delta int64) error {
	cs, err := children(box)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if err := shiftBox(c.typ, c.content(box), end, delta); err != nil {
			return err
		}
	}
	return nil
}

func shiftBox(typ string, b []byte, end, delta int64) error {
	switch typ {
	case "moov", "trak", "mdia", "minf", "stbl", "moof", "traf", "mfra":
		cs, err := children(b)
		if err != nil {
			return err
		}
		for _, c := range cs {
			if err := shiftBox(c.typ, c.content(b), end, delta); err != nil {
				return err
			}
		}
	case "stco":
		if len(b) < 8 {
			return errBadMP4
		}
		n := int(binary.BigEndian.Uint32(b[4:]))
		if 8+4*n > len(b) {
			return errBadMP4
		}
		for i := 0; i < n; i++ {
			p := b[8+4*i:]
			v := int64(binary.BigEndian.Uint32(p))
			if v >= end {
				v += delta
				if v < 0 || v > 0xffffffff {
					return fmt.Errorf("tag: chunk offset out of range after moving moov")
				}
				binary.BigEndian.PutUint32(p, uint32(v))
			}
		}
	case "co64":
		if len(b) < 8 {
			return errBadMP4
		}
		n := int(binary.BigEndian.Uint32(b[4:]))
		if 8+8*n > len(b) {
			return errBadMP4
		}
		for i := 0; i < n; i++ {
			p := b[8+8*i:]
			if v := int64(binary.BigEndian.Uint64(p)); v >= end {
				binary.BigEndian.PutUint64(p, uint64(v+delta))
			}
		}
	case "tfhd":
		if len(b) < 8 {
			return errBadMP4
		}
		if binary.BigEndian.Uint32(b)&1 != 0 { // base-data-offset-present
			if len(b) < 16 {
				return errBadMP4
			}
			if v := int64(binary.BigEndian.Uint64(b[8:])); v >= end {
				binary.BigEndian.PutUint64(b[8:], uint64(v+delta))
			}
		}
	case "tfra":
		if len(b) < 16 {
			return errBadMP4
		}
		v1 := b[0] == 1
		lens := binary.BigEndian.Uint32(b[8:])
		n := int(binary.BigEndian.Uint32(b[12:]))
		w := 4
		if v1 {
			w = 8
		}
		esize := 2*w + int(lens>>4&3) + 1 + int(lens>>2&3) + 1 + int(lens&3) + 1
		if 16+n*esize > len(b) {
			return errBadMP4
		}
		for i := 0; i < n; i++ {
			p := b[16+i*esize+w:]
			if v1 {
				if v := int64(binary.BigEndian.Uint64(p)); v >= end {
					binary.BigEndian.PutUint64(p, uint64(v+delta))
				}
			} else if v := int64(binary.BigEndian.Uint32(p)); v >= end {
				v += delta
				if v < 0 || v > 0xffffffff {
					return fmt.Errorf("tag: moof offset out of range after moving moov")
				}
				binary.BigEndian.PutUint32(p, uint32(v))
			}
		}
	}
	return nil
}

func writeMP4(path string, f Fields, o Options) error {
	return editMP4(path, func(l *ilst) {
		text := func(atom, id string, vals ...string) {
			if vals = nonEmpty(vals); len(vals) > 0 && o.want(id) {
				l.put(atom, textItem(atom, vals...))
			}
		}
		ff := func(name, id, v string) {
			if v != "" && o.want(id) {
				l.put(freeformKey(itunes, name), freeformItem(itunes, name, v))
			}
		}
		text("\xa9nam", "title", f.Title)
		text("\xa9ART", "artist", artistValues(f.Artists, f.Separator)...)
		text("aART", "album_artist", joined(f.AlbumArtists, f.Separator))
		text("\xa9alb", "album", f.Album)
		text("\xa9day", "date", dateText(f, o.DateFormat, false))
		if f.Track > 0 && o.want("track_number") {
			total := 0
			if o.want("track_total") {
				total = f.TrackTotal
			}
			l.put("trkn", pairItem("trkn", f.Track, total, 8))
		}
		if f.Disc > 0 && o.want("disc_number") {
			l.put("disk", pairItem("disk", f.Disc, 0, 6))
		}
		text("\xa9gen", "genre", f.Genres...)
		ff("SPOTIFYID", "spotify_id", f.SpotifyID)
		ff("ISRC", "isrc", f.ISRC)
		if f.Explicit != nil && o.want("advisory") {
			v := byte(2)
			if *f.Explicit {
				v = 1
			}
			l.put("rtng", mkbox("rtng", dataAtom(21, []byte{v})))
		}
		text("\xa9wrt", "composer", f.Composer)
		ff("LABEL", "label", f.Label)
		if o.want("lyrics") {
			_, synced := lyricTexts(f, o)
			best := synced // Python: the LRC wins in ©lyr
			if best == "" {
				best = f.Lyrics
			}
			text("\xa9lyr", "lyrics", best)
		}
		for _, k := range sortedKeys(f.Provenance) {
			if v := f.Provenance[k]; v != "" {
				l.put(freeformKey("com.antra", k), freeformItem("com.antra", k, v))
			}
		}
		if f.Cover != nil && len(f.Cover.Data) > 0 && o.want("cover") {
			typ := uint32(13)
			if f.Cover.MIME == "image/png" {
				typ = 14
			}
			l.put("covr", mkbox("covr", dataAtom(typ, f.Cover.Data)))
		}
	})
}

func loadIlst(path string) (ilst, error) {
	src, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return nil, err
	}
	tops, err := scanTop(src, st.Size())
	if err != nil {
		return nil, err
	}
	for _, b := range tops {
		if b.typ != "moov" {
			continue
		}
		moov := make([]byte, b.total-b.hdr)
		if _, err := src.ReadAt(moov, b.off+b.hdr); err != nil {
			return nil, err
		}
		u, ok := findChild(moov, "udta")
		if !ok {
			return nil, nil
		}
		m, ok := findChild(u, "meta")
		if !ok {
			return nil, nil
		}
		_, kids := metaChildren(m)
		il, ok := findChild(kids, "ilst")
		if !ok {
			return nil, nil
		}
		return parseIlst(il)
	}
	return nil, errors.New("tag: MP4 has no moov box")
}

func readMP4(path string) (Fields, error) {
	l, err := loadIlst(path)
	if err != nil {
		return Fields{}, err
	}
	t := func(k string) string { return first(l.texts(k)) }
	f := Fields{
		Title: t("\xa9nam"), Artists: l.texts("\xa9ART"), Album: t("\xa9alb"), Date: t("\xa9day"),
		Genres: l.texts("\xa9gen"), Composer: t("\xa9wrt"), Lyrics: t("\xa9lyr"),
		ISRC: t(freeformKey(itunes, "ISRC")), SpotifyID: t(freeformKey(itunes, "SPOTIFYID")), Label: t(freeformKey(itunes, "LABEL")),
	}
	if a := t("aART"); a != "" {
		f.AlbumArtists = []string{a}
	}
	if y := yearText(f); y != "" {
		f.Year = y
	}
	if _, v := l.values("trkn"); len(v) > 0 && len(v[0]) >= 6 {
		f.Track, f.TrackTotal = int(binary.BigEndian.Uint16(v[0][2:])), int(binary.BigEndian.Uint16(v[0][4:]))
	}
	if _, v := l.values("disk"); len(v) > 0 && len(v[0]) >= 4 {
		f.Disc = int(binary.BigEndian.Uint16(v[0][2:]))
	}
	if _, v := l.values("rtng"); len(v) > 0 && len(v[0]) > 0 && (v[0][0] == 1 || v[0][0] == 2) {
		e := v[0][0] == 1
		f.Explicit = &e
	}
	if ts, v := l.values("covr"); len(v) > 0 {
		mime := "image/jpeg"
		if ts[0] == 14 {
			mime = "image/png"
		}
		f.Cover = &Cover{Data: bytes.Clone(v[0]), MIME: mime}
	}
	f.Provenance = provenanceFrom(func(k string) string { return t(freeformKey("com.antra", k)) })
	return f, nil
}

func rgMP4(path string, vals map[string]string, remove map[string]bool) error {
	return editMP4(path, func(l *ilst) {
		for k := range remove {
			l.del(freeformKey(itunes, k))
		}
		for _, k := range sortedKeys(vals) {
			name := strings.ToLower(k)
			l.put(freeformKey(itunes, name), freeformItem(itunes, name, vals[k]))
		}
	})
}

// rawMP4 lists item values by key (ints as decimal); for tests.
func rawMP4(path string) (map[string][]string, error) {
	l, err := loadIlst(path)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, it := range l {
		ts, vals := it.data()
		for i, v := range vals {
			if ts[i] == 21 && len(v) == 1 {
				out[it.key] = append(out[it.key], strconv.Itoa(int(v[0])))
			} else {
				out[it.key] = append(out[it.key], string(v))
			}
		}
	}
	return out, nil
}
