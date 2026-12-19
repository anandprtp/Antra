package naming

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const ws = `[\s\p{Z}\x{85}]` // Python's \s: RE2's own \s is ASCII only

var (
	albumVersionRE = regexp.MustCompile(`(?i)` + ws + `*(?:[\(\[]` + ws + `*album` + ws + `+(?:version|ver\.?)` + ws + `*[\)\]]|-` + ws + `*album` + ws + `+(?:version|ver\.?)` + ws + `*$)`)
	featBracketRE  = regexp.MustCompile(`(?i)` + ws + `*[\(\[]` + ws + `*(?:feat\.?|ft\.?|featuring|with)` + ws + `+([^\)\]]+?)` + ws + `*[\)\]]`)
	featTrailingRE = regexp.MustCompile(`(?i)` + ws + `+(?:feat\.?|ft\.?|featuring)` + ws + `+(.+?)` + ws + `*$`)
	featSplitRE    = regexp.MustCompile(ws + `*(?:,|&|\band\b|\+)` + ws + `*`)
	multiWSRE      = regexp.MustCompile(ws + `{2,}`)
	oneWSRE        = regexp.MustCompile(ws + `+`)
)

func norm(s string) string {
	return strings.ToLower(strings.TrimSpace(oneWSRE.ReplaceAllString(s, " ")))
}

func applyCasing(s, mode string) string {
	if s == "" {
		return s
	}
	switch mode {
	case "lower":
		return strings.ToLower(s)
	case "upper":
		return strings.ToUpper(s)
	case "sentence":
		l := []rune(strings.ToLower(s))
		if unicode.IsLetter(l[0]) {
			l[0] = unicode.ToUpper(l[0])
		}
		return string(l)
	case "start": // not strings.Title: it yields "Don'T"
		l := []rune(strings.ToLower(s))
		for i, r := range l {
			if unicode.IsLetter(r) && (i == 0 || isWordSep(l[i-1])) {
				l[i] = unicode.ToUpper(r)
			}
		}
		return string(l)
	}
	return s
}

func isWordSep(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("-([{/&_–—", r)
}

func stripAlbumVersion(title string) string {
	v := title
	for i := 0; i < 3; i++ {
		s := strings.TrimSpace(albumVersionRE.ReplaceAllString(v, ""))
		if s == v {
			break
		}
		v = s
	}
	if v == "" {
		return title
	}
	return v
}

func dedupeArtists(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		k := norm(a)
		if !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out
}

// splitFeatured returns the title without its feat. credit and the credited names.
func splitFeatured(title string) (string, []string) {
	var names []string
	base := featBracketRE.ReplaceAllStringFunc(title, func(m string) string {
		names = append(names, strings.TrimSpace(featBracketRE.FindStringSubmatch(m)[1]))
		return ""
	})
	if len(names) == 0 {
		if loc := featTrailingRE.FindStringSubmatchIndex(base); loc != nil {
			names = append(names, strings.TrimSpace(base[loc[2]:loc[3]]))
			base = base[:loc[0]]
		}
	}
	base = strings.TrimSpace(multiWSRE.ReplaceAllString(base, " "))
	base = strings.TrimSpace(strings.TrimRight(base, "-,&/ "))
	var parts []string
	for _, n := range names {
		for _, piece := range featSplitRE.Split(n, -1) {
			if piece = strings.TrimSpace(piece); piece != "" {
				parts = append(parts, piece)
			}
		}
	}
	if base == "" {
		base = title
	}
	return base, parts
}

func formatFeatured(n []string) string {
	switch len(n) {
	case 0:
		return ""
	case 1:
		return n[0]
	}
	return strings.Join(n[:len(n)-1], ", ") + " & " + n[len(n)-1]
}

func trackArtists(t meta.Track) []string {
	src := t.Artists
	if len(src) == 0 && strings.TrimSpace(t.Artist) != "" {
		src = []string{t.Artist}
	}
	var out []string
	for _, a := range src {
		if strings.TrimSpace(a) != "" {
			out = append(out, a)
		}
	}
	return out
}

// Transform derives the strings to WRITE; the track itself is never changed.
func Transform(t meta.Track, p Prefs) (title string, artists, albumArtists []string) {
	p = Normalize(p)
	artists = trackArtists(t)
	if strings.TrimSpace(t.AlbumArtist) != "" {
		albumArtists = []string{t.AlbumArtist}
	}
	if p.RemoveDuplicateArtists {
		artists, albumArtists = dedupeArtists(artists), dedupeArtists(albumArtists)
	}
	title = t.Title
	if p.FeaturedArtistsMode == "remove" || p.FeaturedArtistsMode == "move" {
		base, inTitle := splitFeatured(t.Title)
		if p.FeaturedArtistsMode == "remove" {
			title = base
		} else {
			var extra []string
			if len(artists) > 1 {
				extra = artists[1:]
			}
			seen := map[string]bool{}
			var merged []string
			for _, n := range append(append([]string{}, inTitle...), extra...) {
				if k := norm(n); k != "" && !seen[k] {
					seen[k] = true
					merged = append(merged, strings.TrimSpace(n))
				}
			}
			title = base
			if len(merged) > 0 {
				title = base + " (feat. " + formatFeatured(merged) + ")"
			}
			if len(artists) > 0 {
				artists = artists[:1]
			}
		}
	}
	if p.RemoveAlbumVersion {
		title = stripAlbumVersion(title)
	}
	title = applyCasing(title, p.TitleCasing)
	for i, a := range artists {
		artists[i] = applyCasing(a, p.ArtistCasing)
	}
	for i, a := range albumArtists {
		albumArtists[i] = applyCasing(a, p.ArtistCasing)
	}
	if len(albumArtists) == 1 { // the tag follows the folder (v2 transform_text)
		albumArtists[0] = resolveVarious(albumArtists[0], artists, p)
	}
	return
}
