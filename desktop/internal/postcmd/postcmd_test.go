package postcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test binary re-enters itself as the "hook" program.
func TestMain(m *testing.M) {
	switch os.Getenv("POSTCMD_HELPER") {
	case "args":
		var b strings.Builder
		for _, a := range os.Args[1:] {
			fmt.Fprintf(&b, "%q\n", a)
		}
		os.WriteFile(os.Getenv("POSTCMD_OUT"), []byte(b.String()), 0o644)
		os.Exit(0)
	case "parent":
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), "POSTCMD_HELPER=beat")
		c.Start()
		time.Sleep(time.Hour)
		os.Exit(0)
	case "beat":
		for {
			f, err := os.OpenFile(os.Getenv("POSTCMD_OUT"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				f.WriteString("x")
				f.Close()
			}
			time.Sleep(50 * time.Millisecond)
		}
	case "noisy":
		os.Stderr.WriteString(strings.Repeat("y", 1<<20) + "\n")
		os.Exit(4)
	case "fail":
		fmt.Fprintln(os.Stderr, "\nbad thing happened")
		os.Exit(3)
	}
	os.Exit(m.Run())
}

func quoteExe() string {
	exe := os.Args[0]
	if runtime.GOOS == "windows" {
		return `"` + exe + `"`
	}
	return `'` + exe + `'`
}

func cfg(tmpl string) Config {
	return Config{Enabled: true, Confirmed: true, Template: tmpl, Timeout: 10 * time.Second}
}

func helper(t *testing.T, mode string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	t.Setenv("POSTCMD_HELPER", mode)
	t.Setenv("POSTCMD_OUT", out)
	return out
}

func TestPostcmdNoInjection(t *testing.T) {
	out := helper(t, "args")
	evil := `x" & del *`
	note := RunTrack(context.Background(), cfg(quoteExe()+` --t={title} {path} {missing}`),
		map[string]string{"title": evil, "path": `C:\a b\c.flac`}, t.TempDir())
	if note != "" {
		t.Fatal(note)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%q\n%q\n", "--t="+evil, `C:\a b\c.flac`)
	if string(b) != want {
		t.Fatalf("argv:\n%s\nwant:\n%s", b, want)
	}
}

func TestPostcmdNeedsBothGates(t *testing.T) {
	out := helper(t, "args")
	c := cfg(quoteExe())
	c.Confirmed = false
	if note := RunTrack(context.Background(), c, nil, ""); note == "" {
		t.Error("unconfirmed must say why")
	}
	c.Confirmed, c.Enabled = true, false
	if note := RunTrack(context.Background(), c, nil, ""); note != "" {
		t.Errorf("disabled is silent, got %q", note)
	}
	c.Enabled, c.Mode = true, "batch"
	RunTrack(context.Background(), c, nil, "") // wrong mode
	if _, err := os.Stat(out); err == nil {
		t.Fatal("ran without both gates / in the wrong mode")
	}
	if note := RunBatch(context.Background(), c, nil, ""); note != "" {
		t.Fatal(note)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal("batch mode did not run")
	}
}

func TestPostcmdTimeoutKillsTree(t *testing.T) {
	out := helper(t, "parent")
	c := cfg(quoteExe())
	c.Timeout = time.Second
	start := time.Now()
	note := RunTrack(context.Background(), c, nil, "")
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("took %v", el)
	}
	if !strings.Contains(note, "timed out") {
		t.Fatalf("note %q", note)
	}
	time.Sleep(300 * time.Millisecond)
	a, _ := os.Stat(out)
	if a == nil {
		t.Fatal("grandchild never started")
	}
	time.Sleep(400 * time.Millisecond)
	b, _ := os.Stat(out)
	if a.Size() != b.Size() {
		t.Fatal("grandchild still running after the timeout")
	}
}

func TestPostcmdNotes(t *testing.T) {
	helper(t, "fail")
	if n := RunTrack(context.Background(), cfg(quoteExe()), nil, ""); !strings.Contains(n, "status 3: bad thing happened") {
		t.Errorf("exit note %q", n)
	}
	if n := RunTrack(context.Background(), cfg(filepath.Join(t.TempDir(), "nope")), nil, ""); !strings.Contains(n, "not found") {
		t.Errorf("missing %q", n)
	}
	if n := RunTrack(context.Background(), cfg(`"unclosed`), nil, ""); !strings.Contains(n, "unclosed") {
		t.Errorf("malformed %q", n)
	}
	if n := RunTrack(context.Background(), cfg(`{path}`), nil, ""); !strings.Contains(n, "nothing") {
		t.Errorf("empty %q", n)
	}
}

var _, _ = errors.New, io.EOF

func TestSplitTemplate(t *testing.T) {
	for _, c := range []struct {
		in      string
		windows bool
		want    []string
	}{
		{`a "b c" 'd e' f\ g`, false, []string{"a", "b c", "d e", "f g"}},
		{`"C:\Program Files\x.exe" --p={path}`, true, []string{`C:\Program Files\x.exe`, "--p={path}"}},
		{`x ""`, false, []string{"x", ""}},
		{`  `, false, nil},
	} {
		got, err := splitTemplate(c.in, c.windows)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestBatchRisk(t *testing.T) {
	if !batchRisk([]string{`x.cmd`, `a & b`}, true) || !batchRisk([]string{`x.BAT`, "a\nb"}, true) {
		t.Error("risky batch call allowed")
	}
	if batchRisk([]string{`x.cmd`, `plain title`}, true) || batchRisk([]string{`x.exe`, `a & b`}, true) || batchRisk([]string{`x.cmd`, `a & b`}, false) {
		t.Error("safe call refused")
	}
}

func TestPostcmdBatRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	out := helper(t, "args")
	bat := filepath.Join(t.TempDir(), "hook.cmd")
	os.WriteFile(bat, []byte("@echo off\r\necho hi> "+out+"\r\n"), 0o644)
	n := RunTrack(context.Background(), cfg(`"`+bat+`" {title}`), map[string]string{"title": `x" & echo pwned`}, "")
	if !strings.Contains(n, ".bat/.cmd") {
		t.Fatalf("note %q", n)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("ran")
	}
}

func writeCmd(t *testing.T, out string) string {
	t.Helper()
	dir := t.TempDir()
	body := "@echo off" + "\r\n" + "echo %1> " + `"` + out + `"` + "\r\n"
	os.WriteFile(filepath.Join(dir, "hook.cmd"), []byte(body), 0o644)
	return dir
}

// An extension-less name runs hook.cmd through PATHEXT; the check must see that.
func TestPostcmdExtensionlessBatRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	out := filepath.Join(t.TempDir(), "out")
	dir := writeCmd(t, out)
	hostile := map[string]string{"title": `x" & echo PWNED > ` + out + ` & "`}
	for _, tmpl := range []string{`"` + filepath.Join(dir, "hook") + `" {title}`, `cmd /c "` + filepath.Join(dir, "hook.cmd") + `" {title}`} {
		if n := RunTrack(context.Background(), cfg(tmpl), hostile, ""); !strings.Contains(n, ".bat/.cmd") {
			t.Errorf("%s: note %q", tmpl, n)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("%s: ran a command", tmpl)
		}
	}
	if n := RunTrack(context.Background(), cfg(`"`+filepath.Join(dir, "hook")+`" {title}`), map[string]string{"title": "plain"}, ""); n != "" {
		t.Fatalf("safe title: %q", n)
	}
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "plain") {
		t.Fatalf("safe run did not happen: %q", b)
	}
}

func TestPostcmdOutputIsCapped(t *testing.T) {
	helper(t, "noisy")
	n := RunTrack(context.Background(), cfg(quoteExe()), nil, "")
	if !strings.Contains(n, "status 4") || len(n) > 300 {
		t.Fatalf("note %d bytes: %.80q", len(n), n)
	}
	var c capped
	if k, _ := c.Write(make([]byte, 100<<10)); k != 100<<10 || len(c.String()) != maxOutput {
		t.Fatalf("capped kept %d", len(c.String()))
	}
}

// Windows drops trailing dots and spaces, so these names still reach cmd.exe.
func TestPostcmdTrailingDotBypassRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	out := filepath.Join(t.TempDir(), "out")
	dir := writeCmd(t, out)
	hostile := map[string]string{"title": `x" & echo PWNED > ` + out + ` & "`}
	for _, tmpl := range []string{`"` + filepath.Join(dir, "hook.cmd") + `." {title}`, `cmd.exe. /c x {title}`} {
		if n := RunTrack(context.Background(), cfg(tmpl), hostile, ""); !strings.Contains(n, ".bat/.cmd") && !strings.Contains(n, "not found") {
			t.Errorf("%s: note %q", tmpl, n)
		}
	}
	if !batchRisk([]string{`\x\hook.bat.`, `a&b`}, true) || !batchRisk([]string{`\x\hook.bat `, `a&b`}, true) ||
		!batchRisk([]string{`cmd.exe.`, `a&b`}, true) || !batchRisk([]string{`C:\Windows\system32\CMD.EXE`, `a&b`}, true) {
		t.Error("trailing dot/space or cmd path not caught")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("ran a command")
	}
}

func TestPostcmdRelativeResolvesAgainstLibraryRoot(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("uses a .cmd file")
	}
	out := filepath.Join(t.TempDir(), "out")
	root := writeCmd(t, out)
	if n := RunTrack(context.Background(), cfg(`.\hook {title}`), map[string]string{"title": "plain"}, root); n != "" {
		t.Fatalf("note %q", n)
	}
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "plain") {
		t.Fatal("relative hook did not run from the library root")
	}
	if n := RunTrack(context.Background(), cfg(`.\hook {title}`), map[string]string{"title": "a&b"}, root); !strings.Contains(n, ".bat/.cmd") {
		t.Fatalf("relative .cmd not checked: %q", n)
	}
}
