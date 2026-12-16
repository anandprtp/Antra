// Package applog keeps the last 2,000 log lines in memory, redacted as they are written.
package applog

import (
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
)

const Capacity = 2000

const maxPartial = 64 << 10

var (
	reLegacyKey = regexp.MustCompile(`\b[ap]k_[0-9a-fA-F]{16,}\b`)
	// at_/ft_/gt_ tokens: prefix + base64url, optionally "payload.signature".
	// at_ always has the dot; ft_/gt_ need 16+ characters, so words like at_the_door stay.
	reToken = regexp.MustCompile(`\bat_[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}|\b(?:ft|gt)_[A-Za-z0-9_-]{16,}(?:\.[A-Za-z0-9_-]{8,})?`)
	// Header lines: "X-Go-Token: abc", "Authorization: Bearer abc".
	reHeader = regexp.MustCompile(`(?i)\b(X-Antra-Device[\w-]*|X-Go-(?:Token|Sig|Ts)|X-Api-Key|Authorization|Music-User-Token|Media-User-Token|Client-Token)(\s*[:=]\s*)(?:Bearer\s+)?[^\s,;"']+`)
	// A Cookie header carries several secrets: redact the rest of the line.
	reCookie = regexp.MustCompile(`(?i)\bCookie(\s*[:=]\s*)[^\r\n]+`)
	// sp_dc cookie, bare or in a cookie string.
	reSpDc = regexp.MustCompile(`(?i)\bsp_dc(\s*[=:]\s*)[^\s;,"']+`)
	// Secret query values.
	reQuery = regexp.MustCompile(`(?i)([?&](?:token|access_token|refresh_token|api_key|apikey|key|sig|signature|sp_dc|arl|password|secret|auth|device_code|user_code|code|media-user-token|music-user-token)=)[^&\s"']+`)
	// JSON "name":"value" for secret-looking names.
	reJSON = regexp.MustCompile(`(?i)("(?:at_token|token|access_token|refresh_token|device_token|api_key|sig|signature|sp_dc|arl|password|secret|device_code|user_code|code|media-user-token|music-user-token)"\s*:\s*")[^"]*(")`)
)

// held are credential values the secrets store holds right now (RegisterSecret).
var (
	heldMu sync.RWMutex
	held   []string
)

// RegisterSecret makes Redact remove v wherever it appears. Values under 8
// characters are ignored: they would also match ordinary words.
func RegisterSecret(v string) {
	if len(v) < 8 {
		return
	}
	heldMu.Lock()
	defer heldMu.Unlock()
	for _, h := range held {
		if h == v {
			return
		}
	}
	held = append(held, v)
}

// Redact strips credentials from one line. Harmless text is returned unchanged.
func Redact(line string) string {
	heldMu.RLock()
	for _, h := range held {
		line = strings.ReplaceAll(line, h, "[REDACTED:secret]")
	}
	heldMu.RUnlock()
	line = reCookie.ReplaceAllString(line, "Cookie$1[REDACTED]")
	line = reHeader.ReplaceAllString(line, "$1$2[REDACTED]")
	line = reSpDc.ReplaceAllString(line, "sp_dc$1[REDACTED:sp_dc]")
	line = reQuery.ReplaceAllString(line, "$1[REDACTED]")
	line = reJSON.ReplaceAllString(line, "$1[REDACTED]$2")
	line = reLegacyKey.ReplaceAllString(line, "[REDACTED:api-key]")
	line = reToken.ReplaceAllString(line, "[REDACTED:token]")
	return line
}

// Chunk is what LogTail hands the UI.
type Chunk struct {
	Next  int      `json:"next"`
	Lines []string `json:"lines"`
}

// Ring is a fixed-size line buffer. It implements io.Writer and redacts on write.
type Ring struct {
	mu      sync.Mutex
	lines   []string // circular, len <= Capacity
	total   int      // lines ever written; the next line gets this number
	partial string   // bytes after the last newline
}

func NewRing() *Ring { return &Ring{} }

func (r *Ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.partial + string(p)
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			break
		}
		r.add(strings.TrimRight(s[:i], "\r"))
		s = s[i+1:]
	}
	if len(s) > maxPartial { // a writer that never sends a newline must not grow memory
		r.add(s)
		s = ""
	}
	r.partial = s
	return len(p), nil
}

func (r *Ring) add(line string) {
	line = Redact(line)
	if len(r.lines) < Capacity {
		r.lines = append(r.lines, line)
	} else {
		r.lines[r.total%Capacity] = line
	}
	r.total++
}

// Tail returns lines numbered next and up on. If some were overwritten, the first line says how many.
func (r *Ring) Tail(next int) Chunk {
	r.mu.Lock()
	defer r.mu.Unlock()
	first := r.total - len(r.lines)
	if next < 0 {
		next = 0
	}
	if next > r.total {
		next = r.total
	}
	var out []string
	if next < first {
		out = append(out, fmt.Sprintf("[%d lines skipped]", first-next))
		next = first
	}
	for n := next; n < r.total; n++ {
		out = append(out, r.lines[n%Capacity])
	}
	return Chunk{Next: r.total, Lines: out}
}

// Text is every held line, oldest first.
func (r *Ring) Text() string {
	c := r.Tail(0)
	if len(c.Lines) == 0 {
		return ""
	}
	return strings.Join(c.Lines, "\n") + "\n"
}

// Default is the ring Install feeds.
var Default = NewRing()

var once sync.Once

// Install tees the standard logger into Default and keeps stderr output.
func Install() {
	once.Do(func() { log.SetOutput(io.MultiWriter(os.Stderr, Default)) })
}
