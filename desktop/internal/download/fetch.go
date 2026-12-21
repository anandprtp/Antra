// Package download writes a track's bytes to a resumable .part file.
package download

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"fmt"

	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/media"
)

var (
	ErrWrongBody = errors.New("download: body is not the wanted format")
	ErrShort     = errors.New("download: fewer bytes than announced after 3 resumes")
)

// WrongBodyError says what the body turned out to be; errors.Is(err, ErrWrongBody) matches.
type WrongBodyError struct{ Kind media.Kind }

func (e *WrongBodyError) Error() string        { return fmt.Sprintf("%v (got %v)", ErrWrongBody, e.Kind) }
func (e *WrongBodyError) Is(target error) bool { return target == ErrWrongBody }

const headLen = 12

// pause waits between a failed resume open and the next try (a var so tests stay fast).
var pause = func(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Opener opens the stream from byte offset from; the stream's Start says where its body really begins.
type Opener func(ctx context.Context, from int64) (*freelane.Stream, error)

const (
	chunk   = 256 << 10
	resumes = 3
)

// Fetch downloads into partPath, resuming from what is already there. It never renames; the
// caller does after success. A body whose sniffed kind accept refuses deletes the part and returns a *WrongBodyError;
// ErrShort leaves it for a later resume. Returns the final size.
func Fetch(ctx context.Context, open Opener, partPath string, accept func(media.Kind) bool, progress func(done, total int64)) (int64, error) {
	f, err := os.OpenFile(partPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return 0, err
	}
	closed := false
	defer func() {
		if !closed {
			f.Close()
		}
	}()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	var kind media.Kind
	bad := func() (int64, error) { // wrong format: no part file stays
		f.Close()
		closed = true
		os.Remove(partPath)
		return 0, &WrongBodyError{Kind: kind}
	}
	checked := false
	check := func() (bool, error) { // true = magic wrong
		if checked || size < headLen {
			return false, nil
		}
		head := make([]byte, headLen)
		if _, err := f.ReadAt(head, 0); err != nil {
			return false, err
		}
		checked = true
		kind = media.Sniff(head)
		return !accept(kind), nil
	}
	restart := func() error {
		size, checked = 0, false
		if err := f.Truncate(0); err != nil {
			return err
		}
		_, err := f.Seek(0, io.SeekStart)
		return err
	}
	if wrong, err := check(); err != nil {
		return 0, err
	} else if wrong {
		return bad()
	}
	finish := func() (int64, error) {
		if wrong, err := check(); err != nil {
			return 0, err
		} else if wrong {
			return bad()
		}
		if err := f.Sync(); err != nil {
			return 0, err
		}
		closed = true
		if err := f.Close(); err != nil {
			return 0, err
		}
		if progress != nil {
			progress(size, size)
		}
		return size, nil
	}
	buf := make([]byte, chunk)
	opens := 0
	for attempt := 0; attempt <= resumes; attempt++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		st, err := open(ctx, size)
		opens++
		var br *freelane.BadRangeError
		if errors.As(err, &br) { // the part is as long as the file, or longer than it
			if size > 0 && br.Size == size {
				return finish()
			}
			if err := restart(); err != nil {
				return 0, err
			}
			continue
		}
		if err != nil {
			var le *freelane.LimitError
			if opens == 1 || ctx.Err() != nil || (errors.As(err, &le) && le.Kind != "rate_limited") {
				return 0, err
			}
			// a resume right after a break: the server may not have freed the stream slot yet
			d := time.Second
			if le != nil && le.RetryAfter > 0 {
				d = min(le.RetryAfter, 30*time.Second)
			}
			if err := pause(ctx, d); err != nil {
				return 0, err
			}
			continue
		}
		if st.Start != size && st.Start != 0 { // an answer from the wrong offset is never written
			st.Body.Close()
			continue
		}
		if st.Start != size { // the source ignored our Range and sent everything
			if err := restart(); err != nil {
				st.Body.Close()
				return 0, err
			}
		}
		opened := size
		total := st.Total // the whole file's size (Content-Range's, for a 206), -1 if unknown
		for {
			if err := ctx.Err(); err != nil { // a cancel during the last chunk must not save the file
				st.Body.Close()
				return 0, err
			}
			n, rerr := st.Body.Read(buf)
			if n > 0 {
				if _, werr := f.Write(buf[:n]); werr != nil {
					st.Body.Close()
					return 0, werr
				}
				size += int64(n)
				if wrong, err := check(); err != nil {
					st.Body.Close()
					return 0, err
				} else if wrong {
					st.Body.Close()
					return bad()
				}
				if progress != nil {
					progress(size, total)
				}
			}
			if rerr != nil {
				st.Body.Close() // freed before the next open, or the slot answers rate_limited
				if rerr == io.EOF && (total < 0 || size == total) {
					return finish()
				}
				if rerr == io.EOF && size > opened && size < total {
					// a clean end short of the file: the source serves it in pieces (Amazon /api/audio
					// answers one fragment per request); fetch the next piece without using a resume
					attempt--
					break
				}
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				if size > total && total >= 0 { // longer than announced: start over
					if err := restart(); err != nil {
						return 0, err
					}
				}
				break
			}
		}
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	return size, ErrShort
}
