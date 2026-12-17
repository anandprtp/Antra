package meta

import "context"

// Token returns this instance's access token (the user's for an SpDC instance) for the
// spclient calls the podcast download makes; send it only through a host-guarded client.
func (s *Spotify) Token(ctx context.Context) (string, error) { return s.accessToken(ctx, "") }
