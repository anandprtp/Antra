package loudness

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
)

// wavHead is a float32 WAV header whose data chunk promises dataBytes.
func wavHead(rate, ch int, dataBytes uint32) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36)+dataBytes)
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(3))
	binary.Write(&b, binary.LittleEndian, uint16(ch))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*ch*4))
	binary.Write(&b, binary.LittleEndian, uint16(ch*4))
	binary.Write(&b, binary.LittleEndian, uint16(32))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, dataBytes)
	return b.Bytes()
}

// endless yields zero samples forever (a stream that never ends).
type endless struct{}

func (endless) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// TestDecodeCap: a stream promising 10 hours stops at 10 minutes with Truncated, under the byte cap.
func TestDecodeCap(t *testing.T) {
	const rate = 8000
	tenHours := uint32(10 * 3600 * rate * 4) // what the header promises
	r := io.MultiReader(bytes.NewReader(wavHead(rate, 1, tenHours)), endless{})
	p, err := readPCM(context.Background(), r, 10*time.Minute, 512<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Truncated || len(p.Ch[0]) != 10*60*rate {
		t.Fatalf("truncated=%v frames=%d, want true %d", p.Truncated, len(p.Ch[0]), 10*60*rate)
	}
	if c := int64(cap(p.Ch[0])) * 4; c > 512<<20 {
		t.Fatalf("capacity %d bytes over the cap", c)
	}
	// The byte cap wins when it is the smaller one, and capacity never passes it.
	r = io.MultiReader(bytes.NewReader(wavHead(rate, 2, tenHours)), endless{})
	const maxBytes = 1 << 20
	p, err = readPCM(context.Background(), r, 10*time.Minute, maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	total := int64(cap(p.Ch[0])+cap(p.Ch[1])) * 4
	if !p.Truncated || total > maxBytes || len(p.Ch[0]) != maxBytes/8 {
		t.Fatalf("truncated=%v frames=%d capBytes=%d", p.Truncated, len(p.Ch[0]), total)
	}
	// A stream that ends inside the caps is not truncated.
	short := append(wavHead(rate, 1, 4000), make([]byte, 4000)...)
	p, err = readPCM(context.Background(), bytes.NewReader(short), time.Minute, 1<<20)
	if err != nil || p.Truncated || len(p.Ch[0]) != 1000 {
		t.Fatalf("short: %v truncated=%v frames=%d", err, p.Truncated, len(p.Ch[0]))
	}
}

// TestDecodeCapFFmpeg runs the same cap through a real ffmpeg on a file whose header lies.
func TestDecodeCapFFmpeg(t *testing.T) {
	ff, err := ffmpeg.Find()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	const rate = 8000
	f := filepath.Join(t.TempDir(), "long.wav")
	data := make([]byte, 70*rate*4) // 70 s of real data, header says 10 h
	if err := os.WriteFile(f, append(wavHead(rate, 1, uint32(10*3600*rate*4)), data...), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := DecodeWAV(context.Background(), ff, f, time.Minute, 512<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Truncated || p.Rate != rate || len(p.Ch[0]) != 60*rate {
		t.Fatalf("truncated=%v rate=%d frames=%d", p.Truncated, p.Rate, len(p.Ch[0]))
	}
}

// TestCancelKillsFFmpeg: cancelling mid-decode returns the context error and the child has exited.
func TestCancelKillsFFmpeg(t *testing.T) {
	ff, err := ffmpeg.Find()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	f := filepath.Join(t.TempDir(), "a.wav")
	const rate = 48000
	if err := os.WriteFile(f, append(wavHead(rate, 2, uint32(120*rate*8)), make([]byte, 120*rate*8)...), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var cmd *exec.Cmd
	onStart = func(c *exec.Cmd) { cmd = c; cancel() }
	defer func() { onStart = nil }()
	_, err = DecodeWAV(ctx, ff, f, 10*time.Minute, 512<<20)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if cmd == nil || cmd.ProcessState == nil {
		t.Fatal("ffmpeg was not waited for")
	}
}
