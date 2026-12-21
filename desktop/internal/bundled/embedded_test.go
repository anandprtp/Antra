//go:build windows && bundled

package bundled

import (
	"os/exec"
	"testing"
)

// CI runs this on the release build's tags: the embedded helpers must unpack and start.
func TestEmbeddedHelpersRun(t *testing.T) {
	for _, n := range []string{"ffmpeg.exe", "fpcalc.exe"} {
		p := Path(n)
		if p == "" {
			t.Fatalf("%s not embedded or not unpacked", n)
		}
		if out, err := exec.Command(p, "-version").CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", n, err, out)
		}
	}
}
