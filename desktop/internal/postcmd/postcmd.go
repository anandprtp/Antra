// Package postcmd runs the user's post-download command.
//
// The command is never given to a shell. The template is split into an
// argument vector once, before any value is known, and token values are put
// into the already-split elements, so whatever a track title contains it stays
// exactly one argument. Runs are serialised, bounded by a timeout that kills
// the whole process tree, and can never fail a track: every outcome is a short
// note string.
package postcmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Config is the user's setting. Both Enabled and Confirmed must be true to run.
type Config struct {
	Enabled, Confirmed bool
	Template, Mode     string // Mode: "track" (default) or "batch"
	Timeout            time.Duration
}

const (
	defaultTimeout = 30 * time.Second
	maxOutput      = 64 << 10
)

var runLock sync.Mutex // one hook at a time across the whole app

// capped keeps the first maxOutput bytes and discards the rest.
type capped struct {
	mu sync.Mutex
	b  []byte
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := maxOutput - len(c.b); room > 0 {
		c.b = append(c.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.b)
}

func timeout(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultTimeout
	}
	return min(max(d, time.Second), 600*time.Second)
}

func mode(m string) string {
	if strings.ToLower(strings.TrimSpace(m)) == "batch" {
		return "batch"
	}
	return "track"
}

// RunTrack runs the command for one new file when the mode is "track".
// vals maps template tokens (path, title, artist, album, dir ...) to values
// the caller already rendered. It returns "" on success or when there was
// nothing to do, else a short note for the row.
func RunTrack(ctx context.Context, cfg Config, vals map[string]string, libraryRoot string) string {
	return run(ctx, cfg, "track", vals, libraryRoot)
}

// RunBatch runs the command once after a release when the mode is "batch".
func RunBatch(ctx context.Context, cfg Config, vals map[string]string, libraryRoot string) string {
	return run(ctx, cfg, "batch", vals, libraryRoot)
}

func run(ctx context.Context, cfg Config, want string, vals map[string]string, libraryRoot string) string {
	if !cfg.Enabled || strings.TrimSpace(cfg.Template) == "" || mode(cfg.Mode) != want {
		return ""
	}
	if !cfg.Confirmed {
		return "post command not run: confirm it once in settings first"
	}
	parts, err := splitTemplate(cfg.Template, runtime.GOOS == "windows")
	if err != nil {
		return "post command not run: " + err.Error()
	}
	argv := render(parts, vals)
	if len(argv) == 0 {
		return "post command not run: it resolved to nothing"
	}
	// Resolve first: an extension-less name runs foo.bat through PATHEXT, so the
	// check must look at what will really run, and that is what we execute.
	dir := ""
	if st, err := os.Stat(libraryRoot); err == nil && st.IsDir() {
		dir = libraryRoot
	}
	// A relative path is run from libraryRoot, so check the file found there.
	if dir != "" && !filepath.IsAbs(argv[0]) && strings.ContainsAny(argv[0], `/\`) {
		argv[0] = filepath.Join(dir, argv[0])
	}
	exe, err := exec.LookPath(argv[0])
	if err != nil {
		return "post command not found: " + argv[0]
	}
	argv[0] = exe
	if batchRisk(argv, runtime.GOOS == "windows") {
		return "post command not run: a .bat/.cmd file would re-read a value as syntax; point it at an .exe or an interpreter"
	}
	runLock.Lock()
	defer runLock.Unlock()
	return execute(ctx, argv, dir, timeout(cfg.Timeout))
}

// splitTemplate splits like Python's shlex: POSIX rules, or on Windows the
// non-POSIX rules (backslashes stay literal, outer quotes stripped by hand).
func splitTemplate(s string, windows bool) ([]string, error) {
	var out []string
	var cur strings.Builder
	has := false
	var quote rune
	rs := []rune(strings.TrimSpace(s))
	flush := func() {
		if has {
			out = append(out, cur.String())
			cur.Reset()
			has = false
		}
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case quote != 0:
			switch {
			case c == quote:
				quote = 0
				if windows {
					cur.WriteRune(c)
				}
			case !windows && quote == '"' && c == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`\n", rs[i+1]):
				i++
				cur.WriteRune(rs[i])
			default:
				cur.WriteRune(c)
			}
		case c == '"' || c == '\'':
			quote, has = c, true
			if windows {
				cur.WriteRune(c)
			}
		case !windows && c == '\\':
			if i+1 >= len(rs) {
				return nil, errors.New("command ends with a backslash")
			}
			i++
			cur.WriteRune(rs[i])
			has = true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			flush()
		default:
			cur.WriteRune(c)
			has = true
		}
	}
	if quote != 0 {
		return nil, errors.New("command has an unclosed quote")
	}
	flush()
	if windows {
		for i, p := range out {
			if len(p) >= 2 && p[0] == p[len(p)-1] && (p[0] == '"' || p[0] == '\'') {
				out[i] = p[1 : len(p)-1]
			}
		}
	}
	return out, nil
}

var tokenRE = regexp.MustCompile(`\{([a-z_]+)\}`)

// render puts values into the already-split elements. An element that held a
// token and came out empty is dropped; an unknown token renders empty.
func render(parts []string, vals map[string]string) []string {
	var out []string
	for _, p := range parts {
		had := false
		r := tokenRE.ReplaceAllStringFunc(p, func(m string) string {
			had = true
			return vals[m[1:len(m)-1]]
		})
		if had && r == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// batchRisk: cmd.exe re-parses a .bat/.cmd command line, so an argument with
// one of these characters could run a second command.
func batchRisk(argv []string, windows bool) bool {
	if !windows || len(argv) == 0 {
		return false
	}
	// Windows ignores trailing dots and spaces in a file name, so "hook.bat." still runs hook.bat.
	exe := strings.TrimRight(argv[0], ". ")
	switch strings.ToLower(filepath.Ext(exe)) {
	case ".bat", ".cmd":
	default:
		// cmd itself (cmd /c x.bat ...) re-parses its arguments the same way.
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
		if base != "cmd" && base != "cmd.exe" {
			return false
		}
	}
	for _, a := range argv[1:] {
		if strings.ContainsAny(a, "\"&|<>^%\r\n") {
			return true
		}
	}
	return false
}

func execute(ctx context.Context, argv []string, dir string, limit time.Duration) string {
	// Output is drained into capped buffers (the child never blocks, memory is
	// bounded). WaitDelay stops a background process that inherited a pipe from
	// holding Wait open past the timeout.
	var ferr capped
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Stderr = dir, &ferr // stdout is not used: nil means the null device
	cmd.WaitDelay = 500 * time.Millisecond
	setupProc(cmd)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return "post command not found: " + argv[0]
		}
		return "post command could not start: " + err.Error()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	var err error
	select {
	case err = <-done:
	case <-timer.C:
		killTree(cmd)
		<-done
		return fmt.Sprintf("post command timed out after %ds and was stopped", int(limit/time.Second))
	case <-ctx.Done():
		killTree(cmd)
		<-done
		return "post command stopped"
	}
	// ErrWaitDelay: it exited cleanly but a background process kept stderr open.
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return ""
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return "post command failed: " + err.Error()
	}
	note := fmt.Sprintf("post command exited with status %d", ee.ExitCode())
	for _, ln := range strings.Split(ferr.String(), "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			if r := []rune(ln); len(r) > 120 {
				ln = string(r[:120])
			}
			return note + ": " + ln
		}
	}
	return note
}
