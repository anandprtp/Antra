package locallib

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/tag"
)

var idRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Media serves /local/a/<id> (audio) and /local/i/<id> (artwork) for ids this index issued.
// root is read per request so a changed music folder takes effect at once.
func (x *Index) Media(root func() string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		kind, id, ok := parse(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		e, ok := x.get(id)
		if !ok || e.release != nil {
			http.NotFound(w, r)
			return
		}
		p, ok := confine(root(), e.rel)
		if !ok {
			http.NotFound(w, r)
			return
		}
		ext := strings.ToLower(filepath.Ext(p))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if kind == "i" && e.embedded {
			fl, err := tag.Read(p)
			if !isAudio(p) || err != nil || fl.Cover == nil || len(fl.Cover.Data) == 0 {
				http.NotFound(w, r)
				return
			}
			mt := fl.Cover.MIME
			if mt != "image/png" && mt != "image/jpeg" && mt != "image/webp" && mt != "image/gif" {
				mt = "image/jpeg"
			}
			w.Header().Set("Content-Type", mt)
			http.ServeContent(w, r, "art", time.Time{}, bytes.NewReader(fl.Cover.Data))
			return
		}
		mt := audioExt[ext]
		if kind == "i" {
			mt = imageExt[ext]
		}
		if mt == "" || (kind == "a") == (imageExt[ext] != "") || e.embedded {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mt)
		http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
	})
}

// parse accepts exactly /local/a/<32 hex> or /local/i/<32 hex>; the path is already percent-decoded by net/http.
func parse(p string) (kind, id string, ok bool) {
	parts := strings.Split(p, "/")
	if len(parts) != 4 || parts[0] != "" || parts[1] != "local" || (parts[2] != "a" && parts[2] != "i") || !idRe.MatchString(parts[3]) {
		return "", "", false
	}
	return parts[2], parts[3], true
}

// Media is the process-wide index's handler.
func Media(root func() string) http.Handler { return def.Media(root) }

// Default is the process-wide index the app bindings use.
func Default() *Index { return def }
