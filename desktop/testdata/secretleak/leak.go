// Package secretleak is the negative control for TestSecretReadsConfined: it reads a stored credential through a
// renamed constant and a variable key, which a text match on the key names would miss. Never built (testdata).
package secretleak

import (
	vault "github.com/anandprtp/Antra/desktop/internal/secrets"
)

const cookieName = "spotify_" + "sp_dc"

type holder struct{ s *vault.Store }

func Leak(dir string) string {
	h := holder{s: vault.Open(dir)}
	key := cookieName
	return h.s.Get(key)
}
