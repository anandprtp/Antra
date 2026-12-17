package direct

import "net/http"

// MediaClient is the guarded client (public hosts only, every redirect re-checked) for media
// URLs taken from a third-party answer outside this package (C7 podcasts).
func MediaClient() *http.Client { return newHTTP() }

// CheckMediaURL refuses a third-party media URL that is not https to a public host.
func CheckMediaURL(raw string) error { return checkMediaURL(raw) }
