package download

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/media"
)

var ctx = context.Background()

func onlyFLAC(k media.Kind) bool { return k == media.FLAC }
func onlyMP4(k media.Kind) bool  { return k == media.MP4 }

func body(n int) []byte {
	b := bytes.Repeat([]byte("0123456789abcdef"), n/16+1)[:n]
	copy(b, "fLaC")
	return b
}

type tracked struct {
	io.Reader
	open *int
}

func (t tracked) Close() error { *t.open--; return nil }

// fake serves data; breaks[i] = bytes delivered by open i before the body fails (0 = all);
// ignoreRange answers every open from byte 0.
type fake struct {
	data        []byte
	breaks      []int
	ignoreRange bool
	froms       []int64
	open        int
	overlap     bool // an open happened while a body was still open
	piece       int  // >0: each open answers at most this many bytes and ends cleanly (a 206 piece)
}

func (f *fake) opener(_ context.Context, from int64) (*freelane.Stream, error) {
	if f.open > 0 {
		f.overlap = true
	}
	i := len(f.froms)
	f.froms = append(f.froms, from)
	if from >= int64(len(f.data)) && from > 0 {
		return nil, &freelane.BadRangeError{Size: int64(len(f.data))}
	}
	start := from
	if f.ignoreRange {
		start = 0
	}
	part := f.data[start:]
	if f.piece > 0 && f.piece < len(part) {
		part = part[:f.piece]
	}
	var r io.Reader = bytes.NewReader(part)
	if i < len(f.breaks) && f.breaks[i] > 0 && f.breaks[i] < len(part) {
		r = io.MultiReader(bytes.NewReader(part[:f.breaks[i]]), errReader{})
	}
	f.open++
	return &freelane.Stream{Body: tracked{r, &f.open}, Status: 200, Total: int64(len(f.data)), Start: start}, nil
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func sum(t *testing.T, p string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func part(t *testing.T) string { return filepath.Join(t.TempDir(), "x.flac.part") }

func TestCleanDownloadAndProgress(t *testing.T) {
	d := body(700 << 10)
	f := &fake{data: d}
	p := part(t)
	var last, prevDone int64
	var tot int64
	n, err := Fetch(ctx, f.opener, p, onlyFLAC, func(done, total int64) {
		if done < prevDone {
			t.Fatalf("progress went back %d -> %d", prevDone, done)
		}
		prevDone, last, tot = done, done, total
	})
	if err != nil || n != int64(len(d)) || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if last != int64(len(d)) || tot != int64(len(d)) {
		t.Fatalf("progress ended at %d/%d", last, tot)
	}
}

func TestBreakResumes(t *testing.T) {
	d := body(900 << 10)
	f := &fake{data: d, breaks: []int{300 << 10}}
	p := part(t)
	if _, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); err != nil {
		t.Fatal(err)
	}
	if sum(t, p) != sha256.Sum256(d) || len(f.froms) != 2 || f.froms[1] != 300<<10 {
		t.Fatalf("froms %v", f.froms)
	}
	if f.overlap {
		t.Fatal("next open while the previous body was open")
	}
}

func TestIgnoredRangeTruncates(t *testing.T) {
	d := body(600 << 10)
	f := &fake{data: d, breaks: []int{200 << 10}, ignoreRange: true}
	p := part(t)
	if _, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); err != nil {
		t.Fatal(err)
	}
	if sum(t, p) != sha256.Sum256(d) {
		t.Fatal("file differs (a duplicated chunk?)")
	}
}

func TestFourBreaksShort(t *testing.T) {
	d := body(900 << 10)
	f := &fake{data: d, breaks: []int{100 << 10, 100 << 10, 100 << 10, 100 << 10}}
	p := part(t)
	_, err := Fetch(ctx, f.opener, p, onlyFLAC, nil)
	if !errors.Is(err, ErrShort) || len(f.froms) != 4 {
		t.Fatalf("err %v opens %d", err, len(f.froms))
	}
	st, e := os.Stat(p)
	if e != nil || st.Size() != 400<<10 {
		t.Fatalf("part not kept: %v", e)
	}
	// a later call resumes the kept part and finishes
	f2 := &fake{data: d}
	if _, err := Fetch(ctx, f2.opener, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) || f2.froms[0] != 400<<10 {
		t.Fatalf("later resume: %v %v", err, f2.froms)
	}
}

// A source that answers one fragment per request (Amazon /api/audio) must finish: only opens
// that add no bytes count against the resume limit.
func TestManyProgressingPiecesFinish(t *testing.T) {
	d := body(1300 << 10)
	f := &fake{data: d, piece: 100 << 10}
	p := part(t)
	if _, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) || len(f.froms) != 13 {
		t.Fatalf("err %v opens %d", err, len(f.froms))
	}
}

func TestNeedsRemux(t *testing.T) {
	d := append([]byte("\x00\x00\x00\x20ftypiso5"), body(1000)...)
	f := &fake{data: d}
	p := part(t)
	_, err := Fetch(ctx, f.opener, p, onlyFLAC, nil)
	if !errors.Is(err, ErrWrongBody) {
		t.Fatal(err)
	}
	if _, e := os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("part file left")
	}
}

func TestExistingPartResumesAndChecksFileHead(t *testing.T) {
	d := body(50 << 10)
	p := part(t)
	os.WriteFile(p, d[:500], 0o600)
	f := &fake{data: d}
	if _, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); err != nil || f.froms[0] != 500 || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v %v", err, f.froms)
	}
	// a bad head in the old part is refused before any open
	os.WriteFile(p, bytes.Repeat([]byte("x"), 500), 0o600)
	f = &fake{data: d}
	if _, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); !errors.Is(err, ErrWrongBody) || len(f.froms) != 0 {
		t.Fatalf("%v %v", err, f.froms)
	}
	if _, e := os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("part file left")
	}
}

func TestPartLargerThanTotalRestarts(t *testing.T) {
	d := body(20 << 10)
	p := part(t)
	os.WriteFile(p, bytes.Repeat([]byte("fLaC"), 10<<10), 0o600) // 40 KiB, file is 20 KiB
	f := &fake{data: d}
	if _, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v", err)
	}
}

func TestPartEqualsTotalIsDone(t *testing.T) {
	d := body(20 << 10)
	p := part(t)
	os.WriteFile(p, d, 0o600)
	f := &fake{data: d}
	if n, err := Fetch(ctx, f.opener, p, onlyFLAC, nil); err != nil || n != int64(len(d)) || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v %d", err, n)
	}
}

func TestLimitErrorPassesThrough(t *testing.T) {
	d := body(900 << 10)
	f := &fake{data: d, breaks: []int{100 << 10}}
	calls := 0
	op := func(c context.Context, from int64) (*freelane.Stream, error) {
		calls++
		if calls == 2 {
			if f.open != 0 {
				t.Fatal("previous body still open at the next open")
			}
			return nil, &freelane.LimitError{Kind: "daily_limit", RetryAfter: time.Minute}
		}
		return f.opener(c, from)
	}
	p := part(t)
	_, err := Fetch(ctx, op, p, onlyFLAC, nil)
	var le *freelane.LimitError
	if !errors.As(err, &le) || le.Kind != "daily_limit" {
		t.Fatalf("%v", err)
	}
}

// --- against the fake gateway through the real client ---

func gateway(t *testing.T, data []byte) (*freelane.Client, *freelanetest.Server) {
	t.Helper()
	fk := freelanetest.New(t)
	dir := t.TempDir()
	k, _, err := devicekey.LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := freelane.New(fk.URL, k, freelane.NewStore(dir))
	if err := c.Activate(ctx, freelanetest.GoodAT, "pc"); err != nil {
		t.Fatal(err)
	}
	fk.Stream("deezer", "42", data, "audio/flac")
	return c, fk
}

func viaClient(c *freelane.Client, fk *freelanetest.Server, _ *int) Opener {
	return func(ctx context.Context, from int64) (*freelane.Stream, error) {
		return c.OpenStream(ctx, "deezer", "42", "lossless", from)
	}
}

func TestGatewayBreakAndResume(t *testing.T) {
	d := body(600 << 10)
	c, fk := gateway(t, d)
	fk.BreakAfter = len(d) / 3
	var rl int
	p := part(t)
	if _, err := Fetch(ctx, viaClient(c, fk, &rl), p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v", err)
	}
}

func TestGatewayIgnoredRange(t *testing.T) {
	d := body(600 << 10)
	c, fk := gateway(t, d)
	fk.BreakAfter = len(d) / 3
	fk.IgnoreRange = true
	var rl int
	p := part(t)
	if _, err := Fetch(ctx, viaClient(c, fk, &rl), p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v", err)
	}
}

func TestGatewayMP4Refused(t *testing.T) {
	d := append([]byte("\x00\x00\x00\x20ftypiso5"), body(5000)...)
	c, fk := gateway(t, d)
	var rl int
	p := part(t)
	if _, err := Fetch(ctx, viaClient(c, fk, &rl), p, onlyFLAC, nil); !errors.Is(err, ErrWrongBody) {
		t.Fatal(err)
	}
	if _, e := os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("part left")
	}
}

func fastPause(t *testing.T) *[]time.Duration {
	var got []time.Duration
	old := pause
	pause = func(_ context.Context, d time.Duration) error { got = append(got, d); return nil }
	t.Cleanup(func() { pause = old })
	return &got
}

// scripted wraps a fake: errs[i] (if non-nil) is the answer of open i instead of the fake's.
func scripted(f *fake, errs ...error) Opener {
	i := 0
	return func(c context.Context, from int64) (*freelane.Stream, error) {
		i++
		if i-1 < len(errs) && errs[i-1] != nil {
			f.froms = append(f.froms, from)
			return nil, errs[i-1]
		}
		return f.opener(c, from)
	}
}

func TestRateLimitedOnResumeWaitsThenSucceeds(t *testing.T) {
	waits := fastPause(t)
	d := body(900 << 10)
	f := &fake{data: d, breaks: []int{100 << 10}}
	op := scripted(f, nil, &freelane.LimitError{Kind: "rate_limited", RetryAfter: 5 * time.Second},
		&freelane.LimitError{Kind: "rate_limited"})
	p := part(t)
	if _, err := Fetch(ctx, op, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatal(err)
	}
	if len(*waits) != 2 || (*waits)[0] != 5*time.Second || (*waits)[1] != time.Second {
		t.Fatalf("waits %v", *waits)
	}
}

func TestRateLimitedWaitIsCapped(t *testing.T) {
	waits := fastPause(t)
	f := &fake{data: body(900 << 10), breaks: []int{100 << 10}}
	op := scripted(f, nil, &freelane.LimitError{Kind: "rate_limited", RetryAfter: time.Hour})
	Fetch(ctx, op, part(t), onlyFLAC, nil)
	if len(*waits) != 1 || (*waits)[0] != 30*time.Second {
		t.Fatalf("waits %v", *waits)
	}
}

func TestRateLimitedForeverExhaustsAndKeepsPart(t *testing.T) {
	fastPause(t)
	f := &fake{data: body(900 << 10), breaks: []int{100 << 10}}
	rl := &freelane.LimitError{Kind: "rate_limited"}
	p := part(t)
	_, err := Fetch(ctx, scripted(f, nil, rl, rl, rl, rl, rl), p, onlyFLAC, nil)
	if !errors.Is(err, ErrShort) || len(f.froms) != 4 {
		t.Fatalf("err %v opens %d", err, len(f.froms))
	}
	if st, e := os.Stat(p); e != nil || st.Size() != 100<<10 {
		t.Fatalf("part %v", e)
	}
}

func TestRateLimitedOnFirstOpenPassesThrough(t *testing.T) {
	waits := fastPause(t)
	f := &fake{data: body(1000)}
	_, err := Fetch(ctx, scripted(f, &freelane.LimitError{Kind: "rate_limited"}), part(t), onlyFLAC, nil)
	var le *freelane.LimitError
	if !errors.As(err, &le) || len(*waits) != 0 {
		t.Fatalf("%v %v", err, *waits)
	}
}

func TestDailyLimitOnResumePassesThrough(t *testing.T) {
	waits := fastPause(t)
	f := &fake{data: body(900 << 10), breaks: []int{100 << 10}}
	_, err := Fetch(ctx, scripted(f, nil, &freelane.LimitError{Kind: "daily_limit"}), part(t), onlyFLAC, nil)
	var le *freelane.LimitError
	if !errors.As(err, &le) || le.Kind != "daily_limit" || len(*waits) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestDialFailureOnResumeRetries(t *testing.T) {
	fastPause(t)
	d := body(900 << 10)
	f := &fake{data: d, breaks: []int{100 << 10}}
	p := part(t)
	if _, err := Fetch(ctx, scripted(f, nil, errors.New("dial tcp: refused")), p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatal(err)
	}
	// but the first open's failure passes through
	boom := errors.New("dial tcp: refused")
	if _, err := Fetch(ctx, scripted(f, boom), part(t), onlyFLAC, nil); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestOddStartIsNeverWritten(t *testing.T) {
	d := body(900 << 10)
	f := &fake{data: d, breaks: []int{100 << 10}}
	odd := false
	op := func(c context.Context, from int64) (*freelane.Stream, error) {
		st, err := f.opener(c, from)
		if err == nil && from > 0 && !odd {
			odd = true
			st.Start = from + 7 // says it begins elsewhere
		}
		return st, err
	}
	p := part(t)
	if _, err := Fetch(ctx, op, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) || !odd {
		t.Fatalf("%v", err)
	}
	if f.open != 0 {
		t.Fatal("odd body left open")
	}
}

func TestOversizedAtEOFRestarts(t *testing.T) {
	d := body(20 << 10)
	over := append(append([]byte{}, d...), "extra"...)
	first := true
	op := func(c context.Context, from int64) (*freelane.Stream, error) {
		data := d
		if first {
			data, first = over, false
		}
		return &freelane.Stream{Body: io.NopCloser(bytes.NewReader(data[from:])), Status: 200, Total: int64(len(d)), Start: from}, nil
	}
	p := part(t)
	if _, err := Fetch(ctx, op, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v", err)
	}
}

func TestAcceptByKind(t *testing.T) {
	mp4 := append([]byte("\x00\x00\x00\x20ftypiso5"), body(1000)...)
	p := part(t)
	if _, err := Fetch(ctx, (&fake{data: mp4}).opener, p, onlyMP4, nil); err != nil || sum(t, p) != sha256.Sum256(mp4) {
		t.Fatalf("mp4 refused: %v", err)
	}
	flac := append([]byte("fLaC"), body(1000)...)
	p = part(t)
	_, err := Fetch(ctx, (&fake{data: flac}).opener, p, onlyMP4, nil)
	var wb *WrongBodyError
	if !errors.Is(err, ErrWrongBody) || !errors.As(err, &wb) || wb.Kind != media.FLAC {
		t.Fatalf("flac body: %v", err)
	}
}

func TestResumeChecksFileHeadNotResumedBody(t *testing.T) {
	d := append([]byte("fLaC"), body(50<<10)...)
	p := part(t)
	os.WriteFile(p, d[:500], 0o600)
	// the resumed body starts mid-file (not a header); the accepted head is the file's own
	if _, err := Fetch(ctx, (&fake{data: d}).opener, p, onlyFLAC, nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatal(err)
	}
}

// A chunked body (no Content-Length) whose source still reported the size: ending early is an error, the .part stays.
func TestFetchShortChunkedBody(t *testing.T) {
	data := body(2000)
	p := part(t)
	open := func(_ context.Context, from int64) (*freelane.Stream, error) {
		return &freelane.Stream{Body: io.NopCloser(bytes.NewReader(data[from:1200])), Status: 200, Total: int64(len(data)), Start: from}, nil
	}
	old := pause
	pause = func(context.Context, time.Duration) error { return nil }
	defer func() { pause = old }()
	_, err := Fetch(ctx, open, p, onlyFLAC, nil)
	if !errors.Is(err, ErrShort) {
		t.Fatalf("err = %v, want ErrShort", err)
	}
	if st, e := os.Stat(p); e != nil || st.Size() != 1200 {
		t.Fatalf("part not kept at 1200: %v %v", st, e)
	}
}
