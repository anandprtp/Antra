package podcast

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

// ErrExists: the episode file is already there; the row is skipped (Python PodcastAlreadyExistsError).
var ErrExists = errors.New("podcast: already downloaded")

// episodeKey opens the CENC-encrypted MP4 some Spotify podcast files are (podcast.py).
const episodeKey = "deadbeefdeadbeefdeadbeefdeadbeef"

var kindExt = map[media.Kind]string{media.MP3: ".mp3", media.MP4: ".m4a", media.Ogg: ".ogg", media.FLAC: ".flac", media.WebM: ".webm"}

// guessExt names the file from the URL path before the body is seen.
func guessExt(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		switch e := strings.ToLower(path.Ext(u.Path)); e {
		case ".mp3", ".m4a", ".ogg", ".flac", ".webm":
			return e
		case ".mp4", ".aac":
			return ".m4a"
		}
	}
	return ".mp3"
}

// Download saves one episode as <root>/Podcasts/<show>/<YYYY-MM-DD> - <title><ext> and tags it.
// An existing file returns its path and ErrExists. d supplies the clients (podcast audio never uses the gateway).
func Download(ctx context.Context, ff string, t meta.Track, root string, p naming.Prefs, d Deps) (string, error) {
	e := t.Podcast
	if e == nil {
		return "", errors.New("not a podcast episode")
	}
	repl := p.IllegalCharacterReplacement
	dir := filepath.Join(root, "Podcasts", naming.SanitizeSegment(or(e.ShowName, t.Album), repl, 200))
	stem := t.Title
	if dt := day(t.ReleaseDate); dt != "" {
		stem = dt + " - " + stem
	}
	stem = naming.SanitizeSegment(stem, repl, 200)
	src, ext := e.AudioURL, guessExt(e.AudioURL)
	exists := func(p string) bool { _, err := os.Stat(fsutil.Long(p)); return err == nil }
	if src == "" {
		if e.SpotifyID == "" {
			return "", errors.New("this episode has no audio address")
		}
		ext = ".m4a"
		if exists(filepath.Join(dir, stem+ext)) { // checked before any Spotify call
			return filepath.Join(dir, stem+ext), ErrExists
		}
		if d.User == nil {
			return "", ErrNeedsSpotify
		}
		var err error
		if src, err = d.resolveSpotify(ctx, e.SpotifyID); err != nil {
			return "", err
		}
	}
	final := filepath.Join(dir, stem+ext)
	if exists(final) {
		return final, ErrExists
	}
	if err := os.MkdirAll(fsutil.Long(dir), 0o755); err != nil {
		return "", err
	}
	part := final + ".part"
	fctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	if _, err := download.Fetch(fctx, capped(d.opener(src), stop), fsutil.Long(part), func(k media.Kind) bool { return k != media.Unknown }, nil); err != nil {
		if errors.Is(context.Cause(fctx), ErrTooLarge) {
			os.Remove(fsutil.Long(part))
			return "", ErrTooLarge
		}
		return "", err
	}
	kind, enc := inspect(part)
	if x := kindExt[kind]; x != "" && x != ext { // the body says what it is
		final = filepath.Join(dir, stem+x)
		if exists(final) {
			os.Remove(fsutil.Long(part))
			return final, ErrExists
		}
	}
	if enc {
		if ff == "" {
			os.Remove(fsutil.Long(part))
			return "", errors.New("FFmpeg is needed to open this episode")
		}
		dec := part + ".dec"
		if err := decrypt(ctx, ff, fsutil.Long(part), fsutil.Long(dec)); err != nil {
			os.Remove(fsutil.Long(dec))
			return "", err
		}
		if err := os.Rename(fsutil.Long(dec), fsutil.Long(part)); err != nil {
			return "", err
		}
	}
	if err := os.Rename(fsutil.Long(part), fsutil.Long(final)); err != nil {
		return "", err
	}
	d.tag(ctx, final, t)
	return final, nil
}

// MaxBytes caps one episode's audio (a var so tests use a small one).
var MaxBytes int64 = 2 << 30

var ErrTooLarge = errors.New("this episode is larger than 2 GiB")

// capped refuses a body announced or growing past MaxBytes and stops the whole fetch (no resume).
func capped(open download.Opener, stop context.CancelCauseFunc) download.Opener {
	return func(ctx context.Context, from int64) (*freelane.Stream, error) {
		st, err := open(ctx, from)
		if err != nil {
			return st, err
		}
		if st.Total > MaxBytes {
			st.Body.Close()
			stop(ErrTooLarge)
			return nil, ErrTooLarge
		}
		st.Body = &capBody{ReadCloser: st.Body, left: MaxBytes - st.Start, stop: stop}
		return st, nil
	}
}

type capBody struct {
	io.ReadCloser
	left int64
	stop context.CancelCauseFunc
}

func (c *capBody) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if c.left -= int64(n); c.left < 0 {
		c.stop(ErrTooLarge)
		return 0, ErrTooLarge
	}
	return n, err
}

// opener GETs the media URL from byte from; every URL passes the media guard first.
func (d Deps) opener(src string) download.Opener {
	return func(ctx context.Context, from int64) (*freelane.Stream, error) {
		if err := d.check(src); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		if err != nil {
			return nil, err
		}
		if from > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
		}
		resp, err := d.media().Do(req)
		if err != nil {
			return nil, err
		}
		st := &freelane.Stream{Body: resp.Body, Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Total: resp.ContentLength}
		switch resp.StatusCode {
		case 200:
		case 206:
			var a, b, total int64
			if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &total); err != nil || a != from {
				resp.Body.Close()
				return nil, fmt.Errorf("media: Content-Range %q does not start at %d", resp.Header.Get("Content-Range"), from)
			}
			st.Start, st.Total = a, total
		case 416:
			resp.Body.Close()
			var size int64
			fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes */%d", &size)
			return nil, &freelane.BadRangeError{Size: size}
		default:
			resp.Body.Close()
			return nil, fmt.Errorf("media: HTTP %d", resp.StatusCode)
		}
		return st, nil
	}
}

// inspect sniffs the file and, for MP4, says whether its moov holds an encrypted sample entry (encv/enca).
func inspect(p string) (media.Kind, bool) {
	f, err := os.Open(fsutil.Long(p))
	if err != nil {
		return media.Unknown, false
	}
	defer f.Close()
	head := make([]byte, 12)
	n, _ := io.ReadFull(f, head)
	kind := media.Sniff(head[:n])
	if kind != media.MP4 {
		return kind, false
	}
	var off int64
	for {
		var h [16]byte
		if _, err := f.ReadAt(h[:8], off); err != nil {
			return kind, false
		}
		size, hdr := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
		if size == 1 {
			if _, err := f.ReadAt(h[8:16], off+8); err != nil {
				return kind, false
			}
			size, hdr = int64(binary.BigEndian.Uint64(h[8:16])), 16
		}
		if string(h[4:8]) == "moov" {
			if size == 0 || size-hdr > 64<<20 {
				size = hdr + 64<<20
			}
			b := make([]byte, size-hdr)
			n, _ := f.ReadAt(b, off+hdr)
			b = b[:n]
			return kind, bytes.Contains(b, []byte("enca")) || bytes.Contains(b, []byte("encv"))
		}
		if size < hdr { // 0 = to end of file, or a broken size
			return kind, false
		}
		off += size
	}
}

// decrypt copies in to out without the CENC layer (a var so tests need no FFmpeg).
var decrypt = func(ctx context.Context, ff, in, out string) error {
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-nostdin", "-loglevel", "error", "-y", "-decryption_key", episodeKey,
		"-i", in, "-map", "0:a:0", "-c", "copy", "-f", "mp4", out)
	hide(cmd)
	var se bytes.Buffer
	cmd.Stderr = &se
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(se.String())
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		return fmt.Errorf("ffmpeg could not open the episode: %v: %s", err, msg)
	}
	return nil
}

// tag writes title, show (album), publisher (artist), date and cover. A failure leaves the file untagged.
func (d Deps) tag(ctx context.Context, p string, t meta.Track) {
	f := tag.Fields{Title: t.Title, Album: or(t.Podcast.ShowName, t.Album), Date: day(t.ReleaseDate)}
	if pub := or(t.Podcast.Publisher, t.Artist); pub != "" {
		f.Artists, f.AlbumArtists = []string{pub}, []string{pub}
	}
	if len(f.Date) >= 4 {
		f.Year = f.Date[:4]
	}
	if raw := d.art(ctx, t.ArtURL); raw != nil {
		if c, err := tag.ProcessCover(raw, 1400, false, 90); err == nil {
			f.Cover = &c
		}
	}
	_ = tag.Write(p, f, tag.Options{}) // .ogg/.webm have no tagger here
}

func (d Deps) art(ctx context.Context, u string) []byte {
	if u == "" || d.check(u) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	resp, err := d.media().Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
	if err != nil || len(b) > maxImage {
		return nil
	}
	return b
}
