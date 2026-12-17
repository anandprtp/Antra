package loudness

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strings"
	"time"
)

// PCM is decoded planar audio. Truncated says decoding stopped at a cap
// (duration or bytes) before the end of the file.
type PCM struct {
	Rate      int
	Ch        [][]float32
	Truncated bool
}

// onStart is a test seam: it sees the ffmpeg command right after it starts.
var onStart func(*exec.Cmd)

// DecodeWAV decodes file with ffmpeg to 32-bit float WAV on a pipe and keeps
// at most maxDur of audio and maxBytes of samples (whichever is smaller). The
// ffmpeg child is always stopped and waited for before returning.
func DecodeWAV(ctx context.Context, ff, file string, maxDur time.Duration, maxBytes int64) (PCM, error) {
	dctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(dctx, ff, "-hide_banner", "-nostats", "-nostdin", "-v", "error",
		"-i", file, "-vn", "-map", "0:a:0", "-map_metadata", "-1", "-f", "wav", "-c:a", "pcm_f32le", "-")
	hide(cmd)
	var se strings.Builder
	cmd.Stderr = &limitedWriter{w: &se, left: 4096}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return PCM{}, err
	}
	if err := cmd.Start(); err != nil {
		return PCM{}, err
	}
	if onStart != nil {
		onStart(cmd)
	}
	p, rerr := readPCM(dctx, out, maxDur, maxBytes)
	if rerr != nil || p.Truncated {
		cancel() // stop the decode: we have what we keep (or it failed)
	}
	_, _ = io.Copy(io.Discard, out)
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return PCM{}, ctx.Err()
	}
	if rerr != nil {
		return PCM{}, fmt.Errorf("%w (%s)", rerr, strings.TrimSpace(se.String()))
	}
	if werr != nil && !p.Truncated {
		return PCM{}, fmt.Errorf("decode: ffmpeg: %v (%s)", werr, strings.TrimSpace(se.String()))
	}
	return p, nil
}

// readPCM reads a float32 WAV stream into planar channels, stopping at the caps.
func readPCM(ctx context.Context, r io.Reader, maxDur time.Duration, maxBytes int64) (PCM, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	f, err := readWAVHeader(br)
	if err != nil {
		return PCM{}, err
	}
	limit := int64(maxDur.Seconds() * float64(f.rate))
	if byFrames := maxBytes / int64(4*f.ch); byFrames < limit {
		limit = byFrames
	}
	p := PCM{Rate: f.rate, Ch: make([][]float32, f.ch)}
	frameBytes := 4 * f.ch
	buf := make([]byte, frameBytes*4096)
	var n64 int64
	for {
		if ctx.Err() != nil {
			return PCM{}, ctx.Err()
		}
		n, err := io.ReadFull(br, buf)
		for i := 0; i+frameBytes <= n; i += frameBytes {
			if n64 >= limit {
				p.Truncated = true
				return p, nil
			}
			for c := 0; c < f.ch; c++ {
				if len(p.Ch[c]) == cap(p.Ch[c]) { // grow by hand so capacity never passes the cap
					nc := min(max(2*int64(cap(p.Ch[c])), 1<<16), limit)
					p.Ch[c] = append(make([]float32, 0, nc), p.Ch[c]...)
				}
				p.Ch[c] = append(p.Ch[c], math.Float32frombits(binary.LittleEndian.Uint32(buf[i+4*c:])))
			}
			n64++
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return p, nil
			}
			return PCM{}, err
		}
	}
}
