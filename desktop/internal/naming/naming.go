// Package naming turns a track into folder and file names: templates, tokens,
// text transforms and segment sanitising. Transforms only affect output text.
package naming

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Prefs are the settings that shape names; JSON keys are the Python names.
type Prefs struct {
	FolderStructureTemplate     string `json:"folder_structure_template"` // "" = flat
	AlbumTrackFilenameTemplate  string `json:"album_track_filename_template"`
	SingleTrackFilenameTemplate string `json:"single_track_filename_template"`
	SingleTrackStructure        string `json:"single_track_structure"`
	MultiDiscHandling           string `json:"multi_disc_handling"`
	TrackNumberPadding          int    `json:"track_number_padding"`
	IllegalCharacterReplacement string `json:"illegal_character_replacement"` // "" = strip
	WhitespaceHandling          string `json:"whitespace_handling"`
	TitleCasing                 string `json:"title_casing"`
	ArtistCasing                string `json:"artist_casing"`
	FeaturedArtistsMode         string `json:"featured_artists_mode"`
	RemoveAlbumVersion          bool   `json:"remove_album_version"`
	RemoveDuplicateArtists      bool   `json:"remove_duplicate_artists"`
	MultiArtistSeparator        string `json:"multi_artist_separator"`
	AlbumVariousArtists         bool   `json:"album_various_artists"`
	FilenameConflictBehavior    string `json:"filename_conflict_behavior"`
	RunDate                     string `json:"-"` // pins {today} for a whole run; "" = now
}

// Output carries facts about the produced file for the codec/bitrate/quality tokens.
type Output struct {
	Ext        string // with or without the dot
	Bits, Rate int    // Rate in Hz
	Kbps       int
	Source     string
}

func Defaults() Prefs {
	return Prefs{
		FolderStructureTemplate:     "{album_artist}/{year} - {album}/",
		AlbumTrackFilenameTemplate:  "{track} - {title}",
		SingleTrackFilenameTemplate: "{artist} - {title}",
		SingleTrackStructure:        "album",
		MultiDiscHandling:           "prefix",
		TrackNumberPadding:          2,
		IllegalCharacterReplacement: "_",
		WhitespaceHandling:          "preserve",
		TitleCasing:                 "nothing",
		ArtistCasing:                "nothing",
		FeaturedArtistsMode:         "nothing",
		RemoveDuplicateArtists:      true,
		MultiArtistSeparator:        "default",
		AlbumVariousArtists:         true,
		FilenameConflictBehavior:    "skip",
	}
}

func oneOf(v, def string, ok ...string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, o := range ok {
		if v == o {
			return v
		}
	}
	return def
}

// Normalize clamps every value to a known one (C5-R5); it is idempotent.
func Normalize(p Prefs) Prefs {
	d := Defaults()
	if strings.TrimSpace(p.AlbumTrackFilenameTemplate) == "" {
		p.AlbumTrackFilenameTemplate = d.AlbumTrackFilenameTemplate
	}
	if strings.TrimSpace(p.SingleTrackFilenameTemplate) == "" {
		p.SingleTrackFilenameTemplate = d.SingleTrackFilenameTemplate
	}
	p.SingleTrackStructure = oneOf(p.SingleTrackStructure, "album", "album", "file")
	m := oneOf(p.MultiDiscHandling, "prefix", "prefix", "dash", "track_only", "offset", "folder")
	p.MultiDiscHandling = m
	if p.TrackNumberPadding < 1 {
		p.TrackNumberPadding = 2
	}
	if p.TrackNumberPadding > 9 { // pad is O(w^2); the UI caps at 9 too
		p.TrackNumberPadding = 9
	}
	// A replacement holding an illegal character would put separators back in.
	if strings.ContainsFunc(p.IllegalCharacterReplacement, illegal) {
		p.IllegalCharacterReplacement = "_"
	}
	switch w := oneOf(p.WhitespaceHandling, "preserve", "preserve", "keep", "underscore", "dash", "hyphen"); w {
	case "keep":
		p.WhitespaceHandling = "preserve"
	case "hyphen":
		p.WhitespaceHandling = "dash"
	default:
		p.WhitespaceHandling = w
	}
	p.TitleCasing = oneOf(p.TitleCasing, "nothing", "nothing", "lower", "upper", "start", "sentence")
	p.ArtistCasing = oneOf(p.ArtistCasing, "nothing", "nothing", "lower", "upper", "start", "sentence")
	p.FeaturedArtistsMode = oneOf(p.FeaturedArtistsMode, "nothing", "nothing", "remove", "move")
	p.MultiArtistSeparator = oneOf(p.MultiArtistSeparator, "default", "default", "comma", "semicolon", "slash")
	c := oneOf(p.FilenameConflictBehavior, "skip", "skip", "overwrite", "append_counter", "tag_only",
		"rename", "keep_both", "tags_only", "retag")
	switch c {
	case "rename", "keep_both":
		c = "append_counter"
	case "tags_only", "retag":
		c = "tag_only"
	}
	p.FilenameConflictBehavior = c
	return p
}

// UnmarshalJSON starts from Defaults(), so a missing key keeps its default.
func (p *Prefs) UnmarshalJSON(b []byte) error {
	type plain Prefs
	q := plain(Defaults())
	// A wrongly typed field keeps its default (json carries on past it);
	// only broken JSON is an error.
	var te *json.UnmarshalTypeError
	if err := json.Unmarshal(b, &q); err != nil && !errors.As(err, &te) {
		return err
	}
	*p = Prefs(q)
	return nil
}

func illegal(r rune) bool {
	return r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r)
}

func isReserved(base string) bool { // same rule as the library package (C2)
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	r := []rune(base)
	if len(r) == 4 && (string(r[:3]) == "COM" || string(r[:3]) == "LPT") {
		return (r[3] >= '1' && r[3] <= '9') || r[3] == '¹' || r[3] == '²' || r[3] == '³'
	}
	return false
}

// SanitizeSegment makes one untrusted string a safe, non-empty path component.
// max is a byte limit (0 = none), cut on a rune boundary.
func SanitizeSegment(s, repl string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if illegal(r) {
			b.WriteString(repl)
		} else {
			b.WriteRune(r)
		}
	}
	v := strings.TrimSpace(multiWSRE.ReplaceAllString(b.String(), " "))
	v = strings.Trim(v, ". ")
	if max > 0 && len(v) > max {
		n := max
		for n > 0 && !utf8.RuneStart(v[n]) {
			n--
		}
		v = strings.TrimRight(v[:n], ". ")
	}
	if v == "" {
		return "Unknown"
	}
	base, rest, dot := strings.Cut(v, ".")
	if isReserved(strings.ToUpper(strings.TrimRight(base, " "))) {
		if dot {
			return base + "_." + rest
		}
		return v + "_"
	}
	return v
}

var (
	tokenRE   = regexp.MustCompile(`(?i)\{([a-z_]+)\}`)
	isoDateRE = regexp.MustCompile(`^(\d{4})(?:-(\d{2}))?(?:-(\d{2}))?`)
	orphans   = []struct {
		re *regexp.Regexp
		to string
	}{
		{regexp.MustCompile(`\(` + ws + `*\)`), ""},
		{regexp.MustCompile(`\[` + ws + `*\]`), ""},
		{regexp.MustCompile(`\{` + ws + `*\}`), ""},
		{regexp.MustCompile(ws + `*-` + ws + `*-` + ws + `*`), " - "},
		{regexp.MustCompile(ws + `*/` + ws + `*/` + ws + `*`), " / "},
		{regexp.MustCompile(ws + `*\|` + ws + `*\|` + ws + `*`), " | "},
		{multiWSRE, " "},
	}
	orphanFix = strings.NewReplacer("( ", "(", " )", ")", "[ ", "[", " ]", "]", "{ ", "{", " }", "}")
	leadSep   = regexp.MustCompile(`^` + ws + `*[-/|_,.]+` + ws + `*`)
	trailSep  = regexp.MustCompile(ws + `*[-/|_,.]+` + ws + `*$`)
)

func collapseOrphans(s string) string {
	for i := 0; i < 6; i++ {
		prev := s
		for _, o := range orphans {
			s = o.re.ReplaceAllString(s, o.to)
		}
		s = orphanFix.Replace(s)
		s = leadSep.ReplaceAllString(s, "")
		s = trailSep.ReplaceAllString(s, "")
		s = strings.TrimSpace(s)
		if s == prev {
			break
		}
	}
	return s
}

func render(tmpl string, vals map[string]string, p Prefs, isPath bool) string {
	repl := p.IllegalCharacterReplacement
	raw := tokenRE.ReplaceAllStringFunc(tmpl, func(m string) string {
		v := strings.TrimSpace(vals[strings.ToLower(m[1:len(m)-1])])
		if isPath { // a "/" inside a value must not become a folder level
			v = strings.NewReplacer("/", repl, `\`, repl).Replace(v)
		}
		return v
	})
	s := collapseOrphans(raw)
	switch p.WhitespaceHandling {
	case "underscore":
		s = strings.ReplaceAll(s, " ", "_")
	case "dash":
		s = strings.ReplaceAll(s, " ", "-")
	}
	if !isPath {
		return SanitizeSegment(s, repl, 180)
	}
	var segs []string
	for _, part := range strings.Split(strings.ReplaceAll(s, `\`, "/"), "/") {
		if strings.TrimSpace(part) != "" {
			segs = append(segs, SanitizeSegment(part, repl, 120))
		}
	}
	return strings.Join(segs, "/")
}

func collapseList(a []string, max int) string {
	joined := strings.Join(a, ", ")
	if utf8.RuneCountInString(joined) <= max || len(a) <= 2 {
		return joined
	}
	for keep := len(a) - 1; keep > 1; keep-- {
		c := strings.Join(a[:keep], ", ") + " & " + strconv.Itoa(len(a)-keep) + " others"
		if utf8.RuneCountInString(c) <= max {
			return c
		}
	}
	return a[0] + " & " + strconv.Itoa(len(a)-1) + " others"
}

func itoa0(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func pad(n, w int) string {
	s := strconv.Itoa(n)
	for len(s) < w {
		s = "0" + s
	}
	return s
}

// trackToken: prefixTotal is the disc count used for the "d-NN" prefix.
func trackToken(num, disc, prefixTotal int, p Prefs) string {
	if num <= 0 {
		return ""
	}
	base := pad(num, p.TrackNumberPadding)
	if prefixTotal < 0 { // no disc part at all (playlist stems)
		return base
	}
	switch p.MultiDiscHandling {
	case "track_only", "folder":
		return base
	case "offset":
		if disc <= 0 {
			disc = 1
		}
		return strconv.Itoa(disc) + base
	}
	if prefixTotal > 1 && disc > 0 { // prefix, dash
		return strconv.Itoa(disc) + "-" + base
	}
	return base
}

func resolveVarious(albumArtist string, artists []string, p Prefs) string {
	if p.AlbumVariousArtists || norm(albumArtist) != "various artists" {
		return albumArtist
	}
	if len(artists) > 0 {
		return artists[0]
	}
	return albumArtist
}

func releaseYear(t meta.Track) int {
	if t.Year > 0 {
		return t.Year
	}
	if len(t.ReleaseDate) >= 4 {
		if y, err := strconv.Atoi(t.ReleaseDate[:4]); err == nil {
			return y
		}
	}
	return 0
}

func dateToken(t meta.Track) string {
	if m := isoDateRE.FindStringSubmatch(strings.TrimSpace(t.ReleaseDate)); m != nil {
		var parts []string
		for _, g := range m[1:] {
			if g != "" {
				parts = append(parts, g)
			}
		}
		return strings.Join(parts, "-")
	}
	return itoa0(t.Year)
}

func trackID(t meta.Track) string {
	switch strings.ToLower(t.Source) {
	case "spotify":
		if t.SpotifyID != "" {
			return t.SpotifyID
		}
	case "deezer":
		if t.DeezerID != "" {
			return t.DeezerID
		}
	}
	for _, v := range []string{t.SpotifyID, t.DeezerID, t.YouTubeID} {
		if v != "" {
			return v
		}
	}
	return ""
}

func qualityOf(out Output) string {
	if out.Bits > 0 && out.Rate > 0 {
		return strconv.Itoa(out.Bits) + "-bit / " + strconv.Itoa(out.Rate/1000) + " kHz"
	}
	if out.Kbps > 0 {
		return strconv.Itoa(out.Kbps) + " kbps"
	}
	return ""
}

func ctx(t meta.Track, p Prefs, out Output, num, disc, prefixTotal int) map[string]string {
	title, artists, albArtists := Transform(t, p)
	albumArtist := ""
	if len(albArtists) > 0 {
		albumArtist = collapseList(albArtists, 60)
	}
	artist := t.Artist
	if len(artists) > 1 {
		artist = collapseList(artists, 60)
	} else if len(artists) == 1 {
		artist = artists[0]
	}
	aa := albumArtist
	if aa == "" {
		aa = artist
	}
	aa = resolveVarious(aa, artists, p)

	_, featured := splitFeatured(title)
	fk := map[string]bool{}
	for _, n := range featured {
		fk[norm(n)] = true
	}
	var main, all []string
	seen := map[string]bool{}
	for _, a := range artists {
		if !fk[norm(a)] {
			main = append(main, a)
		}
	}
	for _, n := range append(append([]string{}, artists...), featured...) {
		if k := norm(n); k != "" && !seen[k] {
			seen[k] = true
			all = append(all, n)
		}
	}
	var genres []string
	for _, g := range t.Genres {
		if g != "" {
			genres = append(genres, g)
		}
	}
	explicit := ""
	if t.Explicit != nil {
		explicit = map[bool]string{true: "Explicit", false: "Clean"}[*t.Explicit]
	}
	position := ""
	if t.PlaylistPosition > 0 {
		position = pad(t.PlaylistPosition, p.TrackNumberPadding)
	}
	kind := strings.ToLower(strings.TrimSpace(t.Kind))
	if t.PlaylistName != "" {
		kind = "playlist"
	}
	today := p.RunDate
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	quality := qualityOf(out)
	codec := strings.ToUpper(strings.TrimLeft(out.Ext, "."))
	if codec == "" {
		codec = "FLAC"
	}
	list := func(a []string) string {
		if len(a) == 0 {
			return ""
		}
		return collapseList(a, 60)
	}
	return map[string]string{
		"title": title, "artist": artist, "album_artist": aa, "album": t.Album,
		"year": itoa0(releaseYear(t)), "track": trackToken(num, disc, prefixTotal, p), "disc": itoa0(disc),
		"genre": strings.Join(genres, ", "), "composer": t.Composer, "isrc": t.ISRC,
		"codec": codec, "bitrate": quality, "quality": quality,
		"upc": t.UPC, "label": t.Label, "explicit": explicit,
		"track_total": itoa0(t.TrackTotal), "disc_total": itoa0(t.DiscTotal), "date": dateToken(t),
		"playlist": t.PlaylistName, "position": position, "owner": t.PlaylistOwner,
		"main_artists": list(main), "feat_artists": list(featured), "all_artists": list(all),
		"today": today, "type": kind, "album_id": t.AlbumID, "track_id": trackID(t),
	}
}

// Context is every token's value for a track as it would be named in a folder or file.
func Context(t meta.Track, p Prefs, out Output) map[string]string {
	p = Normalize(p)
	return ctx(t, p, out, t.TrackNumber, t.DiscNumber, t.DiscTotal)
}

// FolderPath is the album folder as path segments; nil when the template is empty (flat).
func FolderPath(t meta.Track, p Prefs, out Output) []string {
	p = Normalize(p)
	if strings.TrimSpace(p.FolderStructureTemplate) == "" {
		return nil
	}
	c := Context(t, p, out)
	s := strings.Trim(render(p.FolderStructureTemplate, c, p, true), "/")
	if s == "" { // a template that renders to nothing: the default, never the root
		s = strings.Trim(render(Defaults().FolderStructureTemplate, c, p, true), "/")
	}
	if s == "" {
		return nil
	}
	return strings.Split(s, "/")
}

func TrackStem(t meta.Track, p Prefs, out Output) string {
	p = Normalize(p)
	return render(p.AlbumTrackFilenameTemplate, Context(t, p, out), p, false)
}

func SingleStem(t meta.Track, p Prefs, out Output) string {
	p = Normalize(p)
	return render(p.SingleTrackFilenameTemplate, Context(t, p, out), p, false)
}

// PlaylistStem numbers by playlist position and never adds a disc prefix.
func PlaylistStem(t meta.Track, p Prefs, out Output) string {
	p = Normalize(p)
	n := t.PlaylistPosition
	if n <= 0 {
		n = t.TrackNumber
	}
	c := ctx(t, p, out, n, 1, -1)
	c["disc_total"] = "1"
	return render(p.AlbumTrackFilenameTemplate, c, p, false)
}

// DiscFolder is "CD<n>" in folder mode on a release with more than one disc, else "".
func DiscFolder(t meta.Track, p Prefs) string {
	p = Normalize(p)
	if p.MultiDiscHandling != "folder" || (t.DiscTotal <= 1 && t.DiscNumber < 2) {
		return ""
	}
	d := t.DiscNumber
	if d <= 0 {
		d = 1
	}
	return "CD" + strconv.Itoa(d)
}
