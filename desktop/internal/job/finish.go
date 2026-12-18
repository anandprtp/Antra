package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/loudness"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/postcmd"
	"github.com/anandprtp/Antra/desktop/internal/sidecar"
	"github.com/anandprtp/Antra/desktop/internal/tag"
	"github.com/anandprtp/Antra/desktop/internal/verify"
)

// Files are the settings for everything done to a file after it is placed
// (Settings-table names in comments).
type Files struct {
	Naming          naming.Prefs // shapes the written title/artists (Transform)
	Tags            tag.Options  // disabled_tags, date_format, write_id3v1
	Provenance      bool         // write_antra_tags
	Version         string       // ANTRA_VERSION
	EmbedSize       int          // embedded_artwork_size, 0 = no cap
	EmbedPNG        bool         // embedded_artwork_png
	JPEGQuality     int          // jpeg_image_quality
	CoverFile       bool         // save_cover_art_sidecar
	LocalArtSize    int          // local_artwork_size
	LocalArtFormat  string       // local_artwork_format: jpg, png, both
	CoverTemplate   string       // cover_image_template
	ArtistImage     bool         // save_artist_image
	ArtistTemplate  string       // artist_image_template
	Lyrics          bool         // fetch_lyrics
	ReplayGain      bool         // replaygain
	Verify          bool         // verify_audio
	VerifyThreshold float64      // verify_audio_threshold
	CUE, NFO, JSON  bool         // sidecar_cue, sidecar_nfo, sidecar_json
	PlaylistMode    string       // playlist_storage_mode
	Prune           string       // playlist_prune_orphans: ask, auto, off
	Post            postcmd.Config
}

// The steps after the download; vars so tests can watch the order and force failures.
var (
	fetchBody = download.Fetch
	convert   = prepare
	fetchArt  = getArt
	lyricsFor = func(ctx context.Context, f *lyrics.Fetcher, t meta.Track) lyrics.Result {
		if f == nil {
			return lyrics.Result{}
		}
		return f.Fetch(ctx, t)
	}
	writeTags   = tag.Write
	writeFile   = fsutil.WriteAtomic
	analyse     = loudness.Analyse
	writeRG     = tag.WriteReplayGain
	runTrackCmd = postcmd.RunTrack
	runBatchCmd = postcmd.RunBatch
	checkAudio  = verify.Check
	planExtra   = sidecar.Plan
	writeExtra  = sidecar.Write
	ffCaps      = ffmpeg.Capabilities
)

const (
	noteTags   = "Saved, but its tags could not be written"
	maxArt     = 15 << 20
	artTimeout = 20 * time.Second
)

// getArt fetches one cover: https only, 15 MiB cap, 20 s deadline.
func getArt(ctx context.Context, hc *http.Client, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, errors.New("not an https link")
	}
	if hc == nil {
		hc = meta.Client()
	}
	ctx, cancel := context.WithTimeout(ctx, artTimeout)
	defer cancel()
	c := *hc // a copy: the shared client is not changed
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("redirect to a non-https link")
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxArt+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxArt {
		return nil, errors.New("image too large")
	}
	return b, nil
}

// memo is shared by the tracks of one release: covers by URL, FFmpeg caps.
type memo struct {
	mu   sync.Mutex
	art  map[string]artHit
	caps *ffmpeg.Caps
	capE error
	capD bool
}

type artHit struct {
	b   []byte
	err error
}

func (m *memo) cover(ctx context.Context, hc *http.Client, u string) ([]byte, error) {
	if m == nil {
		return fetchArt(ctx, hc, u)
	}
	m.mu.Lock()
	h, ok := m.art[u]
	m.mu.Unlock()
	if ok {
		return h.b, h.err
	}
	b, err := fetchArt(ctx, hc, u)
	if ctx.Err() == nil { // a cancel is not remembered as a bad cover
		m.mu.Lock()
		if m.art == nil {
			m.art = map[string]artHit{}
		}
		m.art[u] = artHit{b, err}
		m.mu.Unlock()
	}
	return b, err
}

// capsOf asks FFmpeg what it can do; nil means unknown (the step is tried anyway).
func (m *memo) capsOf(ctx context.Context, ff string) *ffmpeg.Caps {
	if ff == "" {
		return nil
	}
	if m == nil {
		c, err := ffCaps(ctx, ff)
		if err != nil {
			return nil
		}
		return &c
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.capD {
		c, err := ffCaps(ctx, ff)
		m.capD, m.capE = true, err
		if err == nil {
			m.caps = &c
		}
	}
	return m.caps
}

// separators are multi_artist_separator values; default keeps multi-value tags.
var separators = map[string]string{"comma": ", ", "semicolon": "; ", "slash": "/"}

func yearOf(t meta.Track) string {
	if t.Year > 0 {
		return strconv.Itoa(t.Year)
	}
	if len(t.ReleaseDate) >= 4 {
		return t.ReleaseDate[:4]
	}
	return ""
}

// fields builds the tags from naming.Transform and the track. TrackTotal is
// album-wide, so it is written only for a single-disc release: on a multi-disc
// album "3/25" on disc 2 would be wrong (the per-disc total is not known).
func fields(t meta.Track, f Files, source, label string) tag.Fields {
	title, artists, albumArtists := naming.Transform(t, f.Naming)
	tf := tag.Fields{Title: title, Artists: artists, AlbumArtists: albumArtists, Album: t.Album,
		Date: t.ReleaseDate, Year: yearOf(t), Track: t.TrackNumber, Disc: t.DiscNumber, Genres: t.Genres,
		Label: t.Label, Composer: t.Composer, ISRC: t.ISRC, UPC: t.UPC, ISWC: t.ISWC, SpotifyID: t.SpotifyID,
		AudioTraits: t.AudioTraits, Explicit: t.Explicit, Separator: separators[naming.Normalize(f.Naming).MultiArtistSeparator]}
	if t.DiscTotal <= 1 && t.DiscNumber <= 1 {
		tf.TrackTotal = t.TrackTotal
	}
	if tf.Date == "" {
		tf.Date = tf.Year
	}
	if f.Provenance {
		src := source
		if label != "" {
			src += " " + label
		}
		tf.Provenance = map[string]string{"ANTRA_VERSION": f.Version, "ANTRA_DOWNLOADED": time.Now().UTC().Format(time.RFC3339), "ANTRA_SOURCE": strings.TrimSpace(src)}
	}
	return tf
}

// embeds says the container holds cover and lyrics (C5-R6: Opus/Ogg do not).
func embeds(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac", ".mp3", ".m4a", ".mp4":
		return true
	}
	return false
}

func existsFile(p string) bool { _, err := os.Stat(fsutil.Long(p)); return err == nil }

func stem(p string) string { return strings.TrimSuffix(p, filepath.Ext(p)) }

// mainArtist is the artist an artist folder is about: the album artist, else the first artist (v2 order).
func mainArtist(t meta.Track) string {
	if a := strings.TrimSpace(t.AlbumArtist); a != "" {
		return a
	}
	if len(t.Artists) > 0 {
		return strings.TrimSpace(t.Artists[0])
	}
	return strings.TrimSpace(t.Artist)
}

// finish runs everything after placing a new file. It never fails the track:
// every problem is a note. retag=true is tag_only: tags only, nothing else.
func finish(ctx context.Context, cfg Config, t meta.Track, path, source, label string, retag bool) (notes []string, m *loudness.Measure, g *tag.Gain) {
	f := cfg.Files
	tf := fields(t, f, source, label)
	var raw []byte
	// cancelled: no network steps and no notes about them, but the placed file is still tagged
	if t.ArtURL != "" && ctx.Err() == nil && (!f.Tags.Disabled["cover"] || f.CoverFile) {
		b, err := cfg.memo.cover(ctx, cfg.HTTP, t.ArtURL)
		if err != nil && ctx.Err() == nil {
			notes = append(notes, "Cover could not be downloaded")
		}
		raw = b
	}
	var lyr lyrics.Result
	if f.Lyrics && ctx.Err() == nil {
		lyr = lyricsFor(ctx, cfg.Lyrics, t)
		lyr.Synced = lyrics.TrimToDuration(lyr.Synced, t.DurationMs)
	}
	if embeds(path) {
		if raw != nil && !f.Tags.Disabled["cover"] {
			if c, err := tag.ProcessCover(raw, f.EmbedSize, f.EmbedPNG, f.JPEGQuality); err == nil {
				tf.Cover = &c
			} else {
				notes = append(notes, "Cover could not be embedded")
			}
		}
		tf.Lyrics, tf.SyncedLyrics = lyr.Plain, lyr.Synced
	}
	if err := writeTags(path, tf, f.Tags); err != nil && !errors.Is(err, tag.ErrUnsupported) {
		notes = append(notes, noteTags)
	}
	if retag || ctx.Err() != nil {
		return notes, nil, nil
	}
	if f.CoverFile && raw != nil && !(t.PlaylistName != "" && f.PlaylistMode != "library") {
		if n := coverFiles(filepath.Dir(path), raw, f); n != "" {
			notes = append(notes, n)
		}
	}
	if f.ArtistImage && !(t.PlaylistName != "" && f.PlaylistMode != "library") {
		u := t.ArtistImageURL
		if u == "" && cfg.ArtistPicture != nil { // only Deezer metadata carries one; v2 searched by name for every link
			u = cfg.ArtistPicture(ctx, mainArtist(t))
		}
		if u != "" {
			if n := artistImageFile(ctx, cfg, u, path); n != "" {
				notes = append(notes, n)
			}
		}
	}
	if !embeds(path) && (lyr.Synced != "" || lyr.Plain != "") {
		p, body := stem(path)+".lrc", lyr.Synced
		if body == "" {
			p, body = stem(path)+".txt", lyr.Plain
		}
		if !existsFile(p) {
			if err := writeFile(p, []byte(body)); err != nil {
				notes = append(notes, "Lyrics file could not be written")
			}
		}
	}
	if f.ReplayGain && ctx.Err() == nil {
		if c := cfg.memo.capsOf(ctx, cfg.FFmpeg); cfg.FFmpeg == "" {
			notes = append(notes, "ReplayGain needs FFmpeg (not found)")
		} else if c != nil && !c.Can("pcm_f32le", "wav") {
			notes = append(notes, "FFmpeg here cannot do ReplayGain (needs pcm_f32le and wav)")
		} else if ms, err := analyse(ctx, cfg.FFmpeg, path); err != nil {
			notes = append(notes, "ReplayGain could not be measured")
		} else if lufs, ok := loudness.Integrated(ms); ok {
			m, g = &ms, &tag.Gain{DB: loudness.Gain(lufs), Peak: ms.Peak}
			if err := writeRG(path, g, nil); err != nil && !errors.Is(err, tag.ErrUnsupported) {
				notes = append(notes, "ReplayGain could not be written")
			}
		}
	}
	if ctx.Err() != nil {
		return notes, m, g
	}
	if n := runTrackCmd(ctx, f.Post, cmdVals(t, path, source, cfg.Root), cfg.Root); n != "" {
		notes = append(notes, n)
	}
	return notes, m, g
}

// coverFiles writes cover_image_template.(jpg|png) next to the file unless it exists.
func coverFiles(dir string, raw []byte, f Files) string {
	name := naming.SanitizeSegment(f.CoverTemplate, naming.Normalize(f.Naming).IllegalCharacterReplacement, 80)
	if strings.TrimSpace(f.CoverTemplate) == "" {
		name = "cover"
	}
	var exts []string
	switch f.LocalArtFormat {
	case "png":
		exts = []string{".png"}
	case "both":
		exts = []string{".jpg", ".png"}
	default:
		exts = []string{".jpg"}
	}
	for _, e := range exts {
		p := filepath.Join(dir, name+e)
		if existsFile(p) {
			continue
		}
		c, err := tag.ProcessCover(raw, f.LocalArtSize, e == ".png", f.JPEGQuality)
		if err != nil || writeFile(p, c.Data) != nil {
			return "Cover file could not be written"
		}
	}
	return ""
}

// artistImageFile writes the artist picture once into the artist folder (the folder above the
// release folder) as <artist_image_template>.jpg, never overwriting. shortcut: the artist
// folder is assumed to be the parent of the file's folder; a flat layout (parent is the
// library root or outside it) writes nothing; revisit when folder templates are inspected.
func artistImageFile(ctx context.Context, cfg Config, url, path string) string {
	dir := filepath.Dir(filepath.Dir(path))
	root, err1 := filepath.Abs(cfg.Root)
	abs, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return ""
	}
	if rel, err := filepath.Rel(root, abs); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	f := cfg.Files
	name := naming.SanitizeSegment(f.ArtistTemplate, naming.Normalize(f.Naming).IllegalCharacterReplacement, 80)
	if strings.TrimSpace(f.ArtistTemplate) == "" {
		name = "folder"
	}
	for _, e := range []string{".jpg", ".jpeg", ".png"} {
		if existsFile(filepath.Join(dir, name+e)) {
			return ""
		}
	}
	raw, err := cfg.memo.cover(ctx, cfg.HTTP, url)
	if err != nil {
		if ctx.Err() != nil {
			return ""
		}
		return "Artist image could not be downloaded"
	}
	png := f.LocalArtFormat == "png"
	ext := ".jpg"
	if png {
		ext = ".png"
	}
	c, err := tag.ProcessCover(raw, f.LocalArtSize, png, f.JPEGQuality)
	if err != nil || writeFile(filepath.Join(dir, name+ext), c.Data) != nil {
		return "Artist image could not be written"
	}
	return ""
}

// cmdVals are the post-command tokens (Python's names).
func cmdVals(t meta.Track, path, source, root string) map[string]string {
	itoa := func(n int) string {
		if n <= 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	artist := strings.Join(t.Artists, ", ")
	if artist == "" {
		artist = t.Artist
	}
	return map[string]string{"path": path, "filename": filepath.Base(path), "folder": filepath.Dir(path),
		"release_folder": filepath.Dir(path), "library": root, "title": t.Title, "artist": artist, "album": t.Album,
		"album_artist": t.AlbumArtist, "year": yearOf(t), "isrc": t.ISRC, "track": itoa(t.TrackNumber),
		"disc": itoa(t.DiscNumber), "source": source, "format": strings.TrimPrefix(filepath.Ext(path), ".")}
}
