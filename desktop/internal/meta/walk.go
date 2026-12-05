package meta

import (
	"fmt"
	"strings"
)

// walkPages drives an offset-paged list. fetch(offset) returns one page and
// the total the server reports (0 = unknown). It advances by the items
// received and stops at the total, an empty page, a page whose first item
// repeats the previous page's (a server ignoring offset), or a cap.
func walkPages[T any](fetch func(offset int) ([]T, int, error), key func(T) string) (items []T, truncated bool, note string) {
	var prevFirst string
	havePrev := false
	total := 0
	for page := 0; ; page++ {
		if page == maxPages {
			return items, true, "stopped at 200 pages"
		}
		got, t, err := fetch(len(items))
		if err != nil {
			return items, true, "stopped early: " + err.Error()
		}
		if len(got) == 0 {
			break
		}
		first := key(got[0])
		if havePrev && first == prevFirst {
			break
		}
		prevFirst, havePrev = first, true
		items = append(items, got...)
		if t > 0 {
			total = t
		}
		if len(items) >= maxTracks {
			if len(items) > maxTracks || total > maxTracks || total == 0 {
				return items[:maxTracks], true, "limited to 5000 tracks"
			}
			return items, false, ""
		}
		if total > 0 && len(items) >= total {
			break
		}
	}
	if total > 0 && len(items) < total {
		return items, true, fmt.Sprintf("got %d of %d tracks", len(items), total)
	}
	return items, false, ""
}

// statusErr names the service for the statuses that matter to a user.
func statusErr(service string, status int) error {
	switch {
	case status == 401 || status == 403:
		return fmt.Errorf("%s: refused by %s (HTTP %d); its public web access may have changed", service, strings.ToUpper(service), status)
	case status == 404:
		return fmt.Errorf("%s: not found (HTTP 404); it may be removed or not available in this region", service)
	}
	return fmt.Errorf("%s: HTTP %d", service, status)
}
