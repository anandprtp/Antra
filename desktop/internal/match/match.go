// Package match scores how well a source's candidate answers a wanted track.
// It is a Go port of antra/utils/matching.py (Python names kept in comments).
// Differences from Python: strings.ToLower instead of str.lower (identical
// except a few special-casing letters), and \b is made Unicode-aware by mapping
// non-ASCII word runes to '_' before matching (see uword).
package match

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	acceptThreshold  = 0.70 // resolver.ACCEPT_THRESHOLD
	strictThreshold  = 0.85
	explicitPenalty  = 0.20 // resolver._explicit_penalty
	versionMismatchC = 0.40 // VERSION_MISMATCH_CAP
	wrongArtistCap   = 0.50 // WRONG_ARTIST_CAP
)

// Candidate is one result from a source's search.
type Candidate struct {
	Title      string
	Artists    []string
	DurationMs int
	Explicit   *bool
}

// Opts tunes Pick.
type Opts struct{ PreferExplicit, Strict bool }

// ws is Python's Unicode \s.
const ws = `[\s\p{Z}\x{85}\x{1c}-\x{1f}]`
const wch = `\p{L}\p{N}_` // Python's \w

var (
	parenRe   = regexp.MustCompile(`\(.*?\)|\[.*?\]`)
	nonWordRe = regexp.MustCompile(`[^` + wch + `\s\p{Z}\x{85}\x{1c}-\x{1f}]`)
	spacesRe  = regexp.MustCompile(ws + `+`)
	collabRe  = regexp.MustCompile(`(?i)` + ws + `*[\(\[](with|feat\.?|ft\.?|featuring)` + ws + `+[^\)\]]+[\)\]]`)
	suffixRe  = regexp.MustCompile(`\(([^)]*)\)|\[([^\]]*)\]|` + ws + `[-–—]` + ws + `(.+)$`)
	mixKeyRe  = regexp.MustCompile(`(?i)\b(mix|mixes|mixx?es|edit|edits|dub|version|cut|remix|remixes|rework|re-?edit|vip)\b`)
	yearRe    = regexp.MustCompile(`^(19|20)\p{Nd}\p{Nd}$`)
	splitW    = regexp.MustCompile(`[^` + wch + `]+`)
	artistSep = regexp.MustCompile(`(?i),|&|/|\bfeat\.?\b|\bft\.?\b|\bfeaturing\b|\bwith\b|\bvs\.?\b|\bx\b`)
	tributeRe = regexp.MustCompile(`(?i)\b(karaoke|tribute|cover(s| band| version)?|in the style of|made famous|vitamin string quartet|rockabye baby|kidz bop|party tyme|ameritz|8[- ]?bit arcade|lullaby|music box|sleep baby|piano dreamers)\b`)
)

// versionMarkerClasses is _VERSION_MARKER_CLASSES.
var markerNames = []string{"instrumental", "tribute", "acapella", "live", "acoustic", "remix", "altered", "demo", "rerecording", "orchestral"}
var markerRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(instrumental|inst|off vocal|karaoke|backing track)\b`),
	regexp.MustCompile(`(?i)\b(tribute|cover|originally performed|in the style of)\b`),
	regexp.MustCompile(`(?i)\b(acapella|a cappella|vocals? only)\b`),
	regexp.MustCompile(`(?i)\b(live|unplugged|concert)\b`),
	regexp.MustCompile(`(?i)\bacoustic\b`),
	regexp.MustCompile(`(?i)\b(remix|flip|bootleg|rework|re-?edit)\b`),
	regexp.MustCompile(`(?i)\b(sped ?up|slowed|reverb|nightcore|8[- ]?bit|chopped|screwed|music box|lullaby)\b`),
	regexp.MustCompile(`(?i)\b(demo|rough mix|early version)\b`),
	regexp.MustCompile(`(?i)\b(taylor'?s version|re-?recorded|re-?recording)\b`),
	regexp.MustCompile(`(?i)\b(orchestral|orchestra version|piano version|strings version)\b`),
}

func set(words ...string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words {
		m[w] = true
	}
	return m
}

// _DESIGNATOR_NOISE and _DESIGNATOR_CANONICAL.
var designatorNoise = set("mix", "mixes", "mixxes", "edit", "edits", "version", "versions", "cut",
	"remix", "remixes", "rework", "reedit", "mixed", "inch", "re",
	"the", "a", "an", "of", "and", "by", "from", "on", "in",
	"feat", "ft", "featuring", "with",
	"remaster", "remastered", "remastering", "deluxe", "anniversary", "bonus",
	"expanded", "mono", "stereo", "explicit", "clean", "digital", "reissue",
	"edition", "special", "limited", "hd", "hq")
var designatorCanonical = set("radio", "single", "album", "original", "main", "standard", "full",
	"short", "normal", "default")

// uword maps non-ASCII word runes to '_' so Go's ASCII \b behaves like Python's
// Unicode \b (the result is used only for matching, never shown).
func uword(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r > 127 && (unicode.IsLetter(r) || unicode.IsNumber(r)) {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalize is Python normalize(): lowercase, drop parentheticals and punctuation.
func normalize(s string) string {
	s = strings.ToLower(s)
	s = parenRe.ReplaceAllString(s, "")
	s = nonWordRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
}

// StripCollab is strip_collab (search-query helper, exported for the sources).
func StripCollab(title string) string {
	return strings.TrimSpace(collabRe.ReplaceAllString(title, ""))
}

// SameName is the artist-name check v2 used before taking an artist picture: similarity of at least 0.85.
func SameName(want, got string) bool { return stringSimilarity(want, got) >= 0.85 }

// stringSimilarity is string_similarity (difflib ratio after normalize).
func stringSimilarity(a, b string) float64 {
	a, b = normalize(a), normalize(b)
	if a == "" || b == "" {
		return 0
	}
	return ratio([]rune(a), []rune(b))
}

// --- difflib.SequenceMatcher(None, a, b).ratio(), autojunk on ---------------

func ratio(a, b []rune) float64 {
	if len(a)+len(b) == 0 {
		return 1
	}
	b2j := map[rune][]int{}
	for j, r := range b {
		b2j[r] = append(b2j[r], j)
	}
	if n := len(b); n >= 200 {
		ntest := n/100 + 1
		for r, idx := range b2j {
			if len(idx) > ntest {
				delete(b2j, r)
			}
		}
	}
	type blk struct{ i, j, n int }
	longest := func(alo, ahi, blo, bhi int) blk {
		bi, bj, bs := alo, blo, 0
		j2len := map[int]int{}
		for i := alo; i < ahi; i++ {
			nj := map[int]int{}
			for _, j := range b2j[a[i]] {
				if j < blo {
					continue
				}
				if j >= bhi {
					break
				}
				k := j2len[j-1] + 1
				nj[j] = k
				if k > bs {
					bi, bj, bs = i-k+1, j-k+1, k
				}
			}
			j2len = nj
		}
		for bi > alo && bj > blo && a[bi-1] == b[bj-1] {
			bi, bj, bs = bi-1, bj-1, bs+1
		}
		for bi+bs < ahi && bj+bs < bhi && a[bi+bs] == b[bj+bs] {
			bs++
		}
		return blk{bi, bj, bs}
	}
	matches := 0
	var rec func(alo, ahi, blo, bhi int)
	rec = func(alo, ahi, blo, bhi int) {
		m := longest(alo, ahi, blo, bhi)
		if m.n == 0 {
			return
		}
		matches += m.n
		if alo < m.i && blo < m.j {
			rec(alo, m.i, blo, m.j)
		}
		if m.i+m.n < ahi && m.j+m.n < bhi {
			rec(m.i+m.n, ahi, m.j+m.n, bhi)
		}
	}
	rec(0, len(a), 0, len(b))
	return 2 * float64(matches) / float64(len(a)+len(b))
}

// --- version markers and mix designators (BUG-MIX-1) ------------------------

func segments(title string) []string {
	var out []string
	for _, m := range suffixRe.FindAllStringSubmatch(title, -1) {
		for _, g := range m[1:] {
			if g != "" {
				out = append(out, g)
			}
		}
	}
	return out
}

// versionMarkers is version_markers().
func versionMarkers(title string) map[string]bool {
	segs := segments(title)
	out := map[string]bool{}
	if len(segs) == 0 {
		return out
	}
	blob := uword(strings.Join(segs, " "))
	for i, re := range markerRes {
		if re.MatchString(blob) {
			out[markerNames[i]] = true
		}
	}
	return out
}

func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// mixDesignator is mix_designator().
func mixDesignator(title string) map[string]bool {
	toks := map[string]bool{}
	for _, seg := range segments(title) {
		if !mixKeyRe.MatchString(uword(seg)) {
			continue
		}
		for _, w := range splitW.Split(strings.ToLower(seg), -1) {
			if w == "" || designatorNoise[w] || yearRe.MatchString(w) {
				continue
			}
			toks[w] = true
		}
	}
	for t := range toks {
		if !designatorCanonical[t] {
			return toks
		}
	}
	return map[string]bool{}
}

// stripDesignatorSegments is _strip_designator_segments().
func stripDesignatorSegments(title string) string {
	if title == "" {
		return title
	}
	out := strings.TrimSpace(suffixRe.ReplaceAllStringFunc(title, func(m string) string {
		sub := suffixRe.FindStringSubmatch(m)
		seg := ""
		for _, g := range sub[1:] {
			if g != "" {
				seg = g
				break
			}
		}
		if mixKeyRe.MatchString(uword(seg)) {
			return ""
		}
		return m
	}))
	if out == "" {
		return title
	}
	return out
}

// versionMismatch is version_mismatch() (classes, then designators).
func versionMismatch(q, r string) bool {
	if !sameSet(versionMarkers(q), versionMarkers(r)) {
		return true
	}
	return !sameSet(mixDesignator(q), mixDesignator(r))
}

// --- artists ----------------------------------------------------------------

func isTributeArtist(result string, query []string) bool {
	if result == "" || !tributeRe.MatchString(uword(result)) {
		return false
	}
	for _, a := range query {
		if tributeRe.MatchString(uword(a)) {
			return false
		}
	}
	return true
}

// artistTokens is _artist_tokens(): split a credit into normalized acts.
func artistTokens(v string) []string {
	if v == "" {
		return nil
	}
	mapped := []rune(uword(v))
	orig := []rune(v)
	var out []string
	last := 0
	add := func(lo, hi int) {
		if p := normalize(string(orig[lo:hi])); p != "" {
			out = append(out, p)
		}
	}
	for _, loc := range artistSep.FindAllStringIndex(string(mapped), -1) {
		lo := utf8.RuneCountInString(string(mapped)[:loc[0]])
		hi := utf8.RuneCountInString(string(mapped)[:loc[1]])
		add(last, lo)
		last = hi
	}
	add(last, len(orig))
	return out
}

// namesOneInsideTheOther is _names_one_inside_the_other() (whole-word).
func namesOneInsideTheOther(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	for _, p := range [][2]string{{a, b}, {b, a}} {
		if p[0] == p[1] {
			return true
		}
		if regexp.MustCompile(`(?:^|` + ws + `)` + regexp.QuoteMeta(p[0]) + `(?:` + ws + `|$)`).MatchString(p[1]) {
			return true
		}
	}
	return false
}

// artistMatchScore is artist_match_score().
func artistMatchScore(query []string, result string) float64 {
	result = strings.TrimSpace(result)
	if result == "" {
		return 0
	}
	rn := normalize(result)
	rt := artistTokens(result)
	if len(rt) == 0 {
		rt = []string{rn}
	}
	best := 0.0
	for _, raw := range query {
		if raw == "" {
			continue
		}
		qn := normalize(raw)
		if qn == "" {
			continue
		}
		if namesOneInsideTheOther(qn, rn) {
			return 1
		}
		qt := artistTokens(raw)
		if len(qt) == 0 {
			qt = []string{qn}
		}
		for _, q := range qt {
			for _, r := range rt {
				if namesOneInsideTheOther(q, r) {
					return 1
				}
				best = math.Max(best, stringSimilarity(q, r))
			}
		}
		best = math.Max(best, stringSimilarity(qn, rn))
	}
	return best
}

// scoreSimilarity is score_similarity().
func scoreSimilarity(qTitle string, qArtists []string, rTitle, rArtist string) float64 {
	mismatched := versionMismatch(qTitle, rTitle) || isTributeArtist(rArtist, qArtists)
	capped := func(s float64) float64 {
		if mismatched {
			return math.Min(s, versionMismatchC)
		}
		return s
	}
	titleScore := stringSimilarity(stripDesignatorSegments(qTitle), stripDesignatorSegments(rTitle))
	artistScore := artistMatchScore(qArtists, rArtist)

	// Artist named in the result title, outside the part the query title explains.
	titleArtist := 0.0
	if rTitle != "" {
		residual := normalize(rTitle)
		if qn := normalize(qTitle); qn != "" {
			residual = strings.ReplaceAll(residual, qn, " ")
		}
		residual = strings.TrimSpace(spacesRe.ReplaceAllString(residual, " "))
		for _, a := range qArtists {
			an := normalize(a)
			if an != "" && residual != "" && namesOneInsideTheOther(an, residual) {
				titleArtist = 1
				break
			}
		}
	}
	bestArtist := math.Max(artistScore, titleArtist*0.8)
	composite := 0.60*titleScore + 0.40*bestArtist
	if titleScore >= 0.55 && composite < 0.35 {
		return capped(titleScore * 0.75)
	}
	if bestArtist < 0.45 && strings.TrimSpace(rArtist) != "" {
		return capped(math.Min(composite, wrongArtistCap))
	}
	return capped(composite)
}

// words lowercases and reduces s to space-separated word runs (keeps
// parenthetical text, unlike normalize).
func words(s string) string {
	s = nonWordRe.ReplaceAllString(strings.ToLower(s), " ")
	return strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
}

// queryTitle joins Deezer's title and version the way catalogues print it.
// The version is added unless the title already carries it as whole words
// ("Alive" does not contain "Live"); brackets around the version are optional.
func queryTitle(t meta.Track) string {
	v := strings.TrimSpace(strings.Trim(strings.TrimSpace(t.Version), "()[]"))
	if v == "" || strings.Contains(" "+words(t.Title)+" ", " "+words(v)+" ") {
		return t.Title
	}
	return t.Title + " (" + v + ")"
}

func queryArtists(t meta.Track) []string {
	if len(t.Artists) > 0 {
		return t.Artists
	}
	if t.Artist != "" {
		return []string{t.Artist}
	}
	return nil
}

// Score ports score_similarity for a wanted track and one candidate.
func Score(t meta.Track, c Candidate) float64 {
	return scoreSimilarity(queryTitle(t), queryArtists(t), c.Title, strings.Join(c.Artists, ", "))
}

// SevereDurationMismatch is has_severe_duration_mismatch (milliseconds in).
func SevereDurationMismatch(wantMs, gotMs int) bool {
	if wantMs <= 0 || gotMs <= 0 {
		return false
	}
	w, g := float64(wantMs)/1000, float64(gotMs)/1000
	return (g < w*0.8 && w-g >= 20) || (g > w*1.3 && g-w >= 45)
}

// Pick chooses the best acceptable candidate. The threshold gates the raw
// score; the clean-copy penalty (resolver._explicit_penalty) only ranks, so a
// clean copy that is the only match is still accepted.
func Pick(t meta.Track, cs []Candidate, o Opts) (int, bool) {
	th := acceptThreshold
	if o.Strict {
		th = strictThreshold
	}
	type sc struct {
		i    int
		rank float64
		diff int
	}
	var ok []sc
	for i, c := range cs {
		if SevereDurationMismatch(t.DurationMs, c.DurationMs) {
			continue
		}
		s := Score(t, c)
		if s < th {
			continue
		}
		rank := s
		if o.PreferExplicit && t.Explicit != nil && *t.Explicit && c.Explicit != nil && !*c.Explicit {
			rank -= explicitPenalty
		}
		d := math.MaxInt32 // unknown duration loses ties
		if t.DurationMs > 0 && c.DurationMs > 0 {
			d = t.DurationMs - c.DurationMs
			if d < 0 {
				d = -d
			}
		}
		ok = append(ok, sc{i, rank, d})
	}
	if len(ok) == 0 {
		return 0, false
	}
	sort.SliceStable(ok, func(x, y int) bool {
		if math.Abs(ok[x].rank-ok[y].rank) > 1e-9 {
			return ok[x].rank > ok[y].rank
		}
		return ok[x].diff < ok[y].diff
	})
	return ok[0].i, true
}
