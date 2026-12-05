// Package direct holds the sources the app reaches without our gateway.
package direct

import (
	"context"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/match"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Result is one search hit. Kbps is 0 when the source only learns it on Open.
type Result struct {
	Source, ID string
	match.Candidate
	Kbps  int
	Extra map[string]string
}

// Source is a direct audio source. Open returns a stream from byte from, like the gateway client does.
type Source interface {
	Name() string
	Search(ctx context.Context, t meta.Track, f format.Format) ([]Result, error)
	Open(ctx context.Context, r Result, from int64) (*freelane.Stream, error)
}
