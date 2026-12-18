package meta

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// DeezerArtistPicture searches Deezer's free artist search for name and returns the picture of the first hit
// that same(name, hit) accepts, "" when none does (v2 tagger._resolve_artist_image_url). The name is checked
// by the caller: an unverified hit would save another artist's photo.
func DeezerArtistPicture(ctx context.Context, c *http.Client, name string, same func(want, got string) bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	if c == nil {
		c = newClient()
	}
	var res struct {
		Data []struct {
			Name       string `json:"name"`
			PictureXL  string `json:"picture_xl"`
			PictureBig string `json:"picture_big"`
		} `json:"data"`
	}
	if err := getJSON(ctx, c, deezerBase+"/search/artist?limit=3&q="+url.QueryEscape(name), nil, &res); err != nil {
		return "", err
	}
	for _, h := range res.Data {
		if h.Name == "" || !same(name, h.Name) {
			continue
		}
		for _, p := range []string{h.PictureXL, h.PictureBig} {
			if p = httpsOnly(p); p != "" {
				return p, nil
			}
		}
	}
	return "", nil
}
