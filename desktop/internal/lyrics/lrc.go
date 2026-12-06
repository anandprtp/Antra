package lyrics

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Frame is one timed lyric line, as an ID3 SYLT frame wants it.
type Frame struct {
	Ms   int
	Text string
}

// Line is one lyric line with its start time.
type Line struct {
	Ms   int
	Text string
}

var (
	wordTag   = regexp.MustCompile(`<\d{1,3}:\d{2}(?:[.:]\d{1,3})?>`)
	spaces    = regexp.MustCompile(`[ \t]{2,}`)
	lrcStamp  = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
	lrcLead   = regexp.MustCompile(`^((?:\[\d{1,3}:\d{2}(?:[.:]\d{1,3})?\])+)(.*)$`)
	lastStamp = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)
	timedLine = regexp.MustCompile(`^\s*\[\d+:\d+`)
)

// StripWordTags turns enhanced (word-level) LRC into plain line-level LRC.
func StripWordTags(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(spaces.ReplaceAllString(wordTag.ReplaceAllString(ln, ""), " "), " \t\r")
	}
	return strings.Join(lines, "\n")
}

func stampMs(m []string) int {
	min, _ := strconv.Atoi(m[1])
	sec, _ := strconv.Atoi(m[2])
	ms := (min*60 + sec) * 1000
	if m[3] != "" {
		f := (m[3] + "000")[:3] // "5" -> 500, "05" -> 50, "050" -> 50
		n, _ := strconv.Atoi(f)
		ms += n
	}
	return ms
}

// SYLTFrames converts LRC to timed frames, sorted by time. A line with several
// stamps gives one frame per stamp; metadata tags and untimed lines are skipped.
func SYLTFrames(lrc string) []Frame {
	var out []Frame
	for _, ln := range strings.Split(lrc, "\n") {
		lead := lrcLead.FindStringSubmatch(strings.TrimSpace(ln))
		if lead == nil {
			continue
		}
		text := strings.TrimSpace(lead[2])
		for _, m := range lrcStamp.FindAllStringSubmatch(lead[1], -1) {
			out = append(out, Frame{stampMs(m), text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Ms < out[j].Ms })
	return out
}

// TrimToDuration drops lines whose first stamp is past the track end.
func TrimToDuration(lrc string, durMs int) string {
	if durMs <= 0 || lrc == "" {
		return lrc
	}
	var keep []string
	for _, ln := range strings.Split(lrc, "\n") {
		if lead := lrcLead.FindStringSubmatch(ln); lead != nil {
			first := -1
			for _, m := range lrcStamp.FindAllStringSubmatch(lead[1], -1) {
				if ms := stampMs(m); first < 0 || ms < first {
					first = ms
				}
			}
			if first > durMs {
				continue
			}
		}
		keep = append(keep, ln)
	}
	return strings.Join(keep, "\n")
}

// Stamp formats a time as an LRC stamp, "[mm:ss.xx]".
func Stamp(ms int) string {
	cs := int(math.RoundToEven(float64(ms) / 10))
	return fmt.Sprintf("[%02d:%05.2f]", cs/6000, float64(cs%6000)/100)
}

// LinesToLRC returns plain text and line-level LRC; empty lines are dropped.
func LinesToLRC(lines []Line) (plain, synced string) {
	var ls []Line
	for _, l := range lines {
		if t := strings.Join(strings.Fields(l.Text), " "); t != "" {
			ls = append(ls, Line{l.Ms, t})
		}
	}
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].Ms < ls[j].Ms })
	var p, s []string
	for _, l := range ls {
		p = append(p, l.Text)
		s = append(s, Stamp(l.Ms)+l.Text)
	}
	return strings.Join(p, "\n"), strings.Join(s, "\n")
}

// plainFromLRC is the text of every timed line.
func plainFromLRC(lrc string) string {
	var out []string
	for _, ln := range strings.Split(lrc, "\n") {
		if m := lrcLead.FindStringSubmatch(strings.TrimSpace(ln)); m != nil {
			if t := strings.TrimSpace(m[2]); t != "" {
				out = append(out, t)
			}
		}
	}
	return strings.Join(out, "\n")
}

func timedLines(lrc string) int {
	n := 0
	for _, ln := range strings.Split(lrc, "\n") {
		if timedLine.MatchString(ln) {
			n++
		}
	}
	return n
}

// lastSeconds is the largest "[mm:ss(.x)]" stamp in seconds, ok=false when none.
func lastSeconds(lrc string) (float64, bool) {
	best, ok := 0.0, false
	for _, m := range lastStamp.FindAllStringSubmatch(lrc, -1) {
		min, _ := strconv.Atoi(m[1])
		sec, _ := strconv.ParseFloat(m[2], 64)
		if v := float64(min*60) + sec; !ok || v > best {
			best, ok = v, true
		}
	}
	return best, ok
}
