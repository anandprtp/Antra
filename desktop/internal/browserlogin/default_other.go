//go:build !windows

package browserlogin

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// defaultFamily reads the macOS LaunchServices handlers; elsewhere there is no default order.
func defaultFamily(goos string) string {
	if goos != "darwin" {
		return "chrome"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "defaults", "read",
		"com.apple.LaunchServices/com.apple.launchservices.secure", "LSHandlers").Output()
	if err != nil {
		return "chrome"
	}
	o := strings.ToLower(string(out))
	switch {
	case strings.Contains(o, "brave"):
		return "brave"
	case strings.Contains(o, "microsoft.edge") || strings.Contains(o, "msedge"):
		return "edge"
	}
	return "chrome"
}
