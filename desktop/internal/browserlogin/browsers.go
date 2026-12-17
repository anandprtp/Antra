// Package browserlogin signs the user in to Spotify or Apple Music in their own
// installed Chrome-family browser and reads the session over the DevTools
// protocol (C7-R4, port of the public Antra json_cli browser login). Nothing it
// captures is logged, returned to the webview or sent anywhere: the caller stores it.
package browserlogin

import (
	"path"
	"strings"
)

// Browser is one installed Chrome-family browser.
type Browser struct{ Family, Label, Path string }

// detectDefault returns the family of the OS default browser ("chrome" when unknown).
var detectDefault = defaultFamily

type family struct {
	id, label string
	paths     []string
}

// FindBrowsers lists the installed Chrome-family browsers, the OS default first
// (Windows, macOS). exists reports whether a file exists; getenv reads the environment.
func FindBrowsers(goos string, getenv func(string) string, exists func(string) bool) []Browser {
	var fams []family
	switch goos {
	case "windows":
		join := func(base string, p ...string) string {
			if base == "" {
				return ""
			}
			return strings.Join(append([]string{strings.TrimRight(base, `\`)}, p...), `\`)
		}
		pf, pf86, local := getenv("ProgramFiles"), getenv("ProgramFiles(x86)"), getenv("LOCALAPPDATA")
		triple := func(p ...string) []string { return []string{join(pf, p...), join(pf86, p...), join(local, p...)} }
		fams = []family{
			{"chrome", "Chrome", triple("Google", "Chrome", "Application", "chrome.exe")},
			{"edge", "Edge", []string{join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
				join(pf, "Microsoft", "Edge", "Application", "msedge.exe"), join(local, "Microsoft", "Edge", "Application", "msedge.exe")}},
			{"brave", "Brave", triple("BraveSoftware", "Brave-Browser", "Application", "brave.exe")},
		}
		fams = defaultFirst(fams, detectDefault(goos))
	case "darwin":
		home := getenv("HOME")
		app := func(bundle, bin string) []string {
			p := []string{"/Applications/" + bundle + "/Contents/MacOS/" + bin}
			if home != "" {
				p = append(p, path.Join(home, "Applications", bundle, "Contents", "MacOS", bin))
			}
			return p
		}
		fams = []family{
			{"chrome", "Chrome", app("Google Chrome.app", "Google Chrome")},
			{"brave", "Brave", app("Brave Browser.app", "Brave Browser")},
			{"edge", "Edge", app("Microsoft Edge.app", "Microsoft Edge")},
			{"chromium", "Chromium", app("Chromium.app", "Chromium")},
		}
		fams = defaultFirst(fams, detectDefault(goos))
	default: // Linux and the BSDs: commands on PATH
		onPath := func(names ...string) []string {
			var out []string
			for _, dir := range strings.Split(getenv("PATH"), ":") {
				for _, n := range names {
					if dir != "" {
						out = append(out, path.Join(dir, n))
					}
				}
			}
			return out
		}
		fams = []family{
			{"chrome", "Chrome", onPath("google-chrome", "google-chrome-stable", "google-chrome-beta")},
			{"chromium", "Chromium", onPath("chromium-browser", "chromium")},
			{"brave", "Brave", onPath("brave-browser", "brave")},
			{"edge", "Edge", onPath("microsoft-edge", "microsoft-edge-stable", "microsoft-edge-beta")},
		}
	}
	var out []Browser
	seen := map[string]bool{}
	for _, f := range fams {
		for _, p := range f.paths {
			if p != "" && !seen[p] && exists(p) {
				seen[p] = true
				out = append(out, Browser{Family: f.id, Label: f.label, Path: p})
				break
			}
		}
	}
	return out
}

func defaultFirst(fams []family, def string) []family {
	for i, f := range fams {
		if f.id == def && i > 0 {
			return append([]family{f}, append(fams[:i:i], fams[i+1:]...)...)
		}
	}
	return fams
}

// familyOf maps a default-browser id (Windows ProgId, macOS handler list) to a family.
func familyOf(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "mse") || strings.Contains(s, "edge"):
		return "edge"
	case strings.Contains(s, "brave"):
		return "brave"
	}
	return "chrome"
}
