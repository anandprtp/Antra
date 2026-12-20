// Package freelanetest is a fake Antra-GO free lane for tests. It is not a test
// file so tests in other packages (package main) can reuse it.
package freelanetest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// GoodAT is the website token the fake accepts at activate.
const GoodAT = "at_good"

const clockWindow = 120 * time.Second

// Forced makes one path answer with a fixed status and {"error": Kind}.
type Forced struct {
	Status     int
	Kind       string
	RetryAfter int // seconds; 0 = no header
	Times      int // how many requests it applies to; 0 = all
}

type device struct {
	ID, Name string
	Pub      ed25519.PublicKey
	Created  int64
}

type token struct {
	dev string
	exp time.Time
}

// Server is the fake. Change knobs under Lock/Unlock or before requests.
type Server struct {
	*httptest.Server
	sync.Mutex
	Skew        time.Duration // the fake's clock = real time + Skew
	DateLie     time.Duration // extra offset on the Date header only (a skew the client cannot fix)
	TokenTTL    time.Duration // lifetime of minted tokens (default 24 h)
	MaxDevices  int           // default 3
	PerDay      int           // free tracks per day (default 2000)
	Force       map[string]*Forced
	Calls       map[string]int // successful-signature or activate calls per path
	Hits        map[string]int // every request per path
	TracksToday int

	IDsBody     map[string]any    // answer of /ids (default all null)
	LastIDs     map[string]string // query of the last /ids call
	LyricsBody  map[string]any    // answer of /lyrics (default: no lyrics)
	LastLyrics  map[string]string // query of the last /lyrics call
	BreakAlways bool              // BreakAfter applies to every stream, not just the next
	BreakAfter  int               // close the next stream connection after N body bytes (once)
	IgnoreRange bool              // answer 200 with the whole body to a Range request
	NotFound    map[string]bool   // service -> 404
	TidalBody   map[string]any    // "<kind>/<id>" -> answer of /tidal/<kind>/<id> (missing = 404)
	QobuzBody   map[string]any    // "<kind>/<id>" -> answer of /qobuz/<kind>/<id> (missing = 404)

	devices map[string]*device
	tokens  map[string]token
	streams map[string]streamBody
	seen    map[string]bool // tracks already counted today
	open    int
}

type streamBody struct {
	body []byte
	ct   string
}

// Stream registers the body served for /stream/<service>/<id>.
func (s *Server) Stream(service, id string, body []byte, contentType string) {
	s.Lock()
	defer s.Unlock()
	s.streams[service+"/"+id] = streamBody{body, contentType}
}

// OpenStreams is the number of stream responses still being written.
func (s *Server) OpenStreams() int {
	s.Lock()
	defer s.Unlock()
	return s.open
}

// New starts the fake and closes it when the test ends.
func New(t testing.TB) *Server {
	s := &Server{TokenTTL: 24 * time.Hour, MaxDevices: 3, PerDay: 2000,
		Force: map[string]*Forced{}, Calls: map[string]int{}, Hits: map[string]int{},
		devices: map[string]*device{}, tokens: map[string]token{}, streams: map[string]streamBody{},
		seen: map[string]bool{}, NotFound: map[string]bool{}, LastIDs: map[string]string{}, LastLyrics: map[string]string{},
		IDsBody: map[string]any{"deezer": nil, "tidal": nil, "asin": nil, "qobuz": nil}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) now() time.Time { return time.Now().Add(s.Skew) }

func rnd(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func errReply(w http.ResponseWriter, code int, kind string, retry int) {
	if retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	}
	reply(w, code, map[string]string{"error": kind})
}

func (s *Server) mint(dev string) map[string]any {
	tok := "ft_" + rnd(16)
	exp := s.now().Add(s.TokenTTL)
	s.tokens[tok] = token{dev, exp}
	return map[string]any{"token": tok, "expires_at": exp.Unix(), "tier": "free", "device_id": dev}
}

// ExpireTokens moves every token's expiry to now+d (fake clock).
func (s *Server) ExpireTokens(d time.Duration) {
	s.Lock()
	defer s.Unlock()
	for k, v := range s.tokens {
		v.exp = s.now().Add(d)
		s.tokens[k] = v
	}
}

// RevokeAll drops every token and device (the account was signed out server-side).
func (s *Server) RevokeAll() {
	s.Lock()
	defer s.Unlock()
	s.tokens = map[string]token{}
	s.devices = map[string]*device{}
}

// Devices is the number of activated devices.
func (s *Server) Devices() int {
	s.Lock()
	defer s.Unlock()
	return len(s.devices)
}

// verify checks token, clock window and signature; grace allows an expired token (renew).
func (s *Server) verify(r *http.Request, grace time.Duration) (*device, bool) {
	tk, ok := s.tokens[r.Header.Get("X-Go-Token")]
	if !ok || s.now().After(tk.exp.Add(grace)) {
		return nil, false
	}
	tsStr := r.Header.Get("X-Go-Ts")
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return nil, false
	}
	if d := s.now().Sub(time.Unix(ts, 0)); d > clockWindow || d < -clockWindow {
		return nil, false
	}
	dev := s.devices[tk.dev]
	sig, err := base64.RawURLEncoding.DecodeString(r.Header.Get("X-Go-Sig"))
	if dev == nil || err != nil {
		return nil, false
	}
	pq := r.URL.Path // like the real server: decoded path + raw query
	if r.URL.RawQuery != "" {
		pq += "?" + r.URL.RawQuery
	}
	msg := r.Method + "\n" + pq + "\n" + tsStr
	return dev, ed25519.Verify(dev.Pub, []byte(msg), sig)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	held := true
	release := func() {
		if held {
			held = false
			s.Unlock()
		}
	}
	defer release()
	w.Header().Set("Date", s.now().Add(s.DateLie).UTC().Format(http.TimeFormat))
	path := r.URL.Path
	s.Hits[path]++
	if f := s.Force[path]; f != nil {
		if f.Times > 0 {
			f.Times--
			if f.Times == 0 {
				delete(s.Force, path)
			}
		}
		errReply(w, f.Status, f.Kind, f.RetryAfter)
		return
	}
	if !strings.HasPrefix(path, "/go/v1/free/") {
		errReply(w, 404, "not_found", 0)
		return
	}
	var body map[string]any
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			errReply(w, 400, "bad_request", 0)
			return
		}
	}
	if path == "/go/v1/free/activate" {
		s.Calls[path]++
		pub, err := base64.RawURLEncoding.DecodeString(str(body["device_pubkey"]))
		name := str(body["device_name"])
		if err != nil || len(pub) != ed25519.PublicKeySize || len(name) > 64 {
			errReply(w, 400, "bad_request", 0)
			return
		}
		if str(body["at_token"]) != GoodAT {
			errReply(w, 401, "unauthorized", 0)
			return
		}
		if len(s.devices) >= s.MaxDevices {
			errReply(w, 429, "too_many_devices", 3600)
			return
		}
		d := &device{ID: "d_" + rnd(6), Name: name, Pub: pub, Created: s.now().Unix()}
		s.devices[d.ID] = d
		reply(w, 200, s.mint(d.ID))
		return
	}
	grace := time.Duration(0)
	if path == "/go/v1/free/renew" {
		grace = 7 * 24 * time.Hour
	}
	dev, ok := s.verify(r, grace)
	if !ok {
		errReply(w, 401, "unauthorized", 0)
		return
	}
	s.Calls[path]++
	switch {
	case path == "/go/v1/free/renew":
		reply(w, 200, s.mint(dev.ID))
	case path == "/go/v1/free/me":
		var devs []map[string]any
		for _, d := range s.devices {
			devs = append(devs, map[string]any{"id": d.ID, "name": d.Name, "created": d.Created, "last_seen": d.Created})
		}
		exp := s.tokens[r.Header.Get("X-Go-Token")].exp.Unix()
		reply(w, 200, map[string]any{"tier": "free", "expires_at": exp, "devices": devs,
			"usage": map[string]int{"tracks_today": s.TracksToday, "tracks_per_day": s.PerDay, "active": 0}})
	case path == "/go/v1/free/deactivate":
		id := str(body["device_id"])
		if s.devices[id] == nil {
			errReply(w, 404, "not_found", 0)
			return
		}
		delete(s.devices, id)
		for k, v := range s.tokens {
			if v.dev == id {
				delete(s.tokens, k)
			}
		}
		reply(w, 200, map[string]bool{"ok": true})
	case path == "/go/v1/free/ids":
		q := r.URL.Query()
		for _, k := range []string{"isrc", "title", "artist", "duration_ms", "with"} {
			s.LastIDs[k] = q.Get(k)
		}
		// same checks as go_free.free_ids
		isrc, dur := strings.ToUpper(strings.TrimSpace(q.Get("isrc"))), q.Get("duration_ms")
		if dur == "" {
			dur = "0"
		}
		if n, err := strconv.Atoi(dur); !isrc12(isrc) || err != nil || n < 0 || n > 3600000 || dur[0] == '+' ||
			len(q.Get("title")) > 200 || len(q.Get("artist")) > 200 {
			errReply(w, 400, "bad_request", 0)
			return
		}
		if w2 := q.Get("with"); w2 != "" && w2 != "apple" {
			errReply(w, 400, "bad_request", 0)
			return
		}
		body := map[string]any{}
		for k, v := range s.IDsBody {
			if k != "apple" || q.Get("with") == "apple" {
				body[k] = v
			}
		}
		reply(w, 200, body)
	case path == "/go/v1/free/lyrics":
		q := r.URL.Query()
		for _, k := range []string{"isrc", "deezer_id", "title", "artist", "album", "duration_ms"} {
			s.LastLyrics[k] = q.Get(k)
		}
		if !q.Has("isrc") && s.LyricsBody == nil {
			// signature tests (client_test) send a bare query and only want a 200
			reply(w, 200, map[string]string{"ok": path})
			return
		}
		if !isrc12(strings.ToUpper(q.Get("isrc"))) {
			errReply(w, 400, "bad_request", 0)
			return
		}
		if s.LyricsBody == nil {
			errReply(w, 404, "not_found", 0)
			return
		}
		reply(w, 200, s.LyricsBody)
	case strings.HasPrefix(path, "/go/v1/free/qobuz/"):
		b, ok := s.QobuzBody[strings.TrimPrefix(path, "/go/v1/free/qobuz/")]
		if !ok {
			errReply(w, 404, "not_found", 0)
			return
		}
		reply(w, 200, b)
	case strings.HasPrefix(path, "/go/v1/free/tidal/"):
		b, ok := s.TidalBody[strings.TrimPrefix(path, "/go/v1/free/tidal/")]
		if !ok {
			errReply(w, 404, "not_found", 0)
			return
		}
		reply(w, 200, b)
	case strings.HasPrefix(path, "/go/v1/free/stream/"):
		s.stream(w, r, strings.TrimPrefix(path, "/go/v1/free/stream/"), release)
	default:
		reply(w, 200, map[string]string{"ok": path})
	}
}

func str(v any) string { s, _ := v.(string); return s }

// stream answers like free_stream: Range support, one open stream per account, a per-day count
// that only grows on 2xx and once per track. It runs without the lock while writing the body.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, key string, release func()) {
	service, id, _ := strings.Cut(key, "/")
	rng := r.Header.Get("Range")
	if !validStream(service, id, r.URL.Query().Get("quality")) || (rng != "" && !rangeRe.MatchString(rng)) {
		errReply(w, 400, "bad_request", 0)
		return
	}
	if s.open > 0 { // go_data._limited: a held slot is rate_limited, there is no "busy" kind
		w.Header().Set("Retry-After", "5")
		reply(w, 429, map[string]any{"error": "rate_limited", "retry_after": 5})
		return
	}
	if !s.seen[key] && s.TracksToday >= s.PerDay {
		errReply(w, 429, "daily_limit", 600)
		return
	}
	sb, ok := s.streams[key]
	if !ok || s.NotFound[service] {
		errReply(w, 404, "not_found", 0)
		return
	}
	body, status := sb.body, 200
	h := w.Header()
	h.Set("Content-Type", sb.ct)
	h.Set("Accept-Ranges", "bytes")
	if rng != "" && !s.IgnoreRange {
		m := rangeRe.FindStringSubmatch(rng)
		from, to := 0, len(body)-1
		switch {
		case m[1] == "" && m[2] == "":
			from = len(body)
		case m[1] == "": // suffix range
			n, _ := strconv.Atoi(m[2])
			from = max(0, len(body)-n)
		default:
			from, _ = strconv.Atoi(m[1])
			if m[2] != "" {
				e, _ := strconv.Atoi(m[2])
				to = min(to, e)
			}
		}
		if from >= len(body) || from > to {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
			errReply(w, 416, "bad_range", 0)
			return
		}
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(body)))
		body, status = body[from:to+1], 206
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if !s.seen[key] {
		s.seen[key] = true
		s.TracksToday++
	}
	s.open++
	cut := s.BreakAfter
	if !s.BreakAlways {
		s.BreakAfter = 0
	}
	release()
	defer func() {
		s.Lock()
		s.open--
		s.Unlock()
	}()
	w.WriteHeader(status)
	if cut > 0 && cut < len(body) {
		w.Write(body[:cut])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler) // drops the connection mid-body
	}
	w.Write(body)
}

func isrc12(v string) bool {
	if len(v) != 12 {
		return false
	}
	for _, c := range v {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

var rangeRe = regexp.MustCompile(`^bytes=([0-9]{0,15})-([0-9]{0,15})$`)

// validStream mirrors go_free.FREE_MIRRORS (qualities) and go_data._ID_RE.
func validStream(service, id, quality string) bool {
	qs := map[string][]string{"deezer": {"", "lossless", "mp3"}, "tidal": {"", "lossless", "hires", "aac"},
		"amazon": {"", "hires", "lossless", "opus"}, "apple": {"", "lossless", "aac"}, "qobuz": {"", "hires", "lossless", "mp3"}}[service]
	ok := false
	for _, q := range qs {
		ok = ok || q == quality
	}
	if service == "amazon" {
		return ok && regexp.MustCompile(`^[A-Z0-9]{10}$`).MatchString(id)
	}
	return ok && regexp.MustCompile(`^[0-9]{1,20}$`).MatchString(id)
}
