//go:build !(windows && bundled)

package bundled

import "embed"

var files embed.FS // empty: Path returns ""
