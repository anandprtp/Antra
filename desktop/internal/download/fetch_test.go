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
)

var ctx = context.Background()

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
	n, err := Fetch(ctx, f.opener, p, []byte("fLaC"), func(done, total int64) {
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
	if _, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil); err != nil {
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
	if _, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil); err != nil {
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
	_, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil)
	if !errors.Is(err, ErrShort) || len(f.froms) != 4 {
		t.Fatalf("err %v opens %d", err, len(f.froms))
	}
	st, e := os.Stat(p)
	if e != nil || st.Size() != 400<<10 {
		t.Fatalf("part not kept: %v", e)
	}
	// a later call resumes the kept part and finishes
	f2 := &fake{data: d}
	if _, err := Fetch(ctx, f2.opener, p, []byte("fLaC"), nil); err != nil || sum(t, p) != sha256.Sum256(d) || f2.froms[0] != 400<<10 {
		t.Fatalf("later resume: %v %v", err, f2.froms)
	}
}

func TestNeedsRemux(t *testing.T) {
	d := append([]byte("\x00\x00\x00\x20ftypiso5"), body(1000)...)
	f := &fake{data: d}
	p := part(t)
	_, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil)
	if !errors.Is(err, ErrNeedsRemux) {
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
	if _, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil); err != nil || f.froms[0] != 500 || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v %v", err, f.froms)
	}
	// a bad head in the old part is refused before any open
	os.WriteFile(p, bytes.Repeat([]byte("x"), 500), 0o600)
	f = &fake{data: d}
	if _, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil); !errors.Is(err, ErrNeedsRemux) || len(f.froms) != 0 {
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
	if _, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v", err)
	}
}

func TestPartEqualsTotalIsDone(t *testing.T) {
	d := body(20 << 10)
	p := part(t)
	os.WriteFile(p, d, 0o600)
	f := &fake{data: d}
	if n, err := Fetch(ctx, f.opener, p, []byte("fLaC"), nil); err != nil || n != int64(len(d)) || sum(t, p) != sha256.Sum256(d) {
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
	_, err := Fetch(ctx, op, p, []byte("fLaC"), nil)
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

// the fake frees its slot a moment after a dropped connection; wait it out so only a held body counts.
func viaClient(c *freelane.Client, fk *freelanetest.Server, rateLimited *int) Opener {
	return func(ctx context.Context, from int64) (*freelane.Stream, error) {
		for i := 0; i < 100; i++ {
			st, err := c.OpenStream(ctx, "deezer", "42", "lossless", from)
			var le *freelane.LimitError
			if errors.As(err, &le) && le.Kind == "rate_limited" {
				*rateLimited++
				time.Sleep(20 * time.Millisecond)
				continue
			}
			return st, err
		}
		return nil, errors.New("slot never freed")
	}
}

func TestGatewayBreakAndResume(t *testing.T) {
	d := body(600 << 10)
	c, fk := gateway(t, d)
	fk.BreakAfter = len(d) / 3
	var rl int
	p := part(t)
	if _, err := Fetch(ctx, viaClient(c, fk, &rl), p, []byte("fLaC"), nil); err != nil || sum(t, p) != sha256.Sum256(d) {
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
	if _, err := Fetch(ctx, viaClient(c, fk, &rl), p, []byte("fLaC"), nil); err != nil || sum(t, p) != sha256.Sum256(d) {
		t.Fatalf("%v", err)
	}
}

func TestGatewayMP4Refused(t *testing.T) {
	d := append([]byte("\x00\x00\x00\x20ftypiso5"), body(5000)...)
	c, fk := gateway(t, d)
	var rl int
	p := part(t)
	if _, err := Fetch(ctx, viaClient(c, fk, &rl), p, []byte("fLaC"), nil); !errors.Is(err, ErrNeedsRemux) {
		t.Fatal(err)
	}
	if _, e := os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("part left")
	}
}
