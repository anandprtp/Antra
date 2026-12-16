package meta

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/anandprtp/Antra/desktop/internal/secrets"
)

// credHosts are the only hosts a user credential (sp_dc, its bearer, the Apple
// media-user-token) may be sent to (C7 Global Constraints).
var credHosts = []string{"open.spotify.com", "api-partner.spotify.com", "clienttoken.spotify.com",
	"spclient.wg.spotify.com", "gue1-spclient.spotify.com", "api.music.apple.com", "amp-api.music.apple.com"}

var errCrossHostRedirect = errors.New("redirect to another host refused for a request with credentials")

// credClient wraps base for a request that carries a user credential: the transport
// refuses any host off the allow list before dialling, and no redirect may change
// host (Go copies custom headers such as Music-User-Token onto redirects).
// overrides are the configured base URLs (tests, dev); each adds its exact origin.
func credClient(base *http.Client, overrides ...string) *http.Client {
	allowed := append([]string(nil), credHosts...)
	for _, o := range overrides {
		if u, err := url.Parse(o); o != "" && err == nil && u.Host != "" {
			allowed = append(allowed, u.Scheme+"://"+u.Host)
		}
	}
	rt := base.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	c := *base
	c.Transport = secrets.HostGuard(rt, allowed...)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host {
			return errCrossHostRedirect
		}
		return nil
	}
	return &c
}
