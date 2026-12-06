// Package fsutil holds the small filesystem helpers every writer of
// user-visible files shares.
package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

const (
	prefix    = `\\?\`
	uncPrefix = `\\?\UNC\`
	share     = `\\`
)

// longThreshold is a little below Windows' 260 limit: callers often append an
// extension or ".part" after building the path.
const longThreshold = 240

// Long returns a path every file API can open. On Windows a path of 240
// characters or more gets the \\?\ (or \\?\UNC\) prefix; elsewhere it is
// returned unchanged.
func Long(path string) string { return long(path, runtime.GOOS == "windows") }

func long(path string, windows bool) string {
	if path == "" || !windows || strings.HasPrefix(path, prefix) || len(path) < longThreshold {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	abs = strings.ReplaceAll(abs, "/", `\`) // the prefixed form takes no forward slashes
	if strings.HasPrefix(abs, share) {
		return uncPrefix + strings.TrimLeft(abs, `\`)
	}
	return prefix + abs
}

var (
	rename = os.Rename // swapped by tests
	sleep  = time.Sleep
	seq    atomic.Uint64
)

// WriteAtomic writes data to a temp sibling, fsyncs it and renames it over
// path, so a failure leaves the previous file exactly as it was. The temp file
// is removed on any failure. On Windows the rename is retried up to 5 times
// because a scanner or indexer holding the target briefly blocks it.
func WriteAtomic(path string, data []byte) (err error) {
	real := Long(path)
	tmp := fmt.Sprintf("%s.%d.%d.tmp", real, os.Getpid(), seq.Add(1))
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		err = rename(tmp, real)
		if err == nil || runtime.GOOS != "windows" || attempt == 4 {
			return err
		}
		sleep(time.Duration(50*(attempt+1)) * time.Millisecond)
	}
}
