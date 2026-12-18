package meta

import (
	"context"
	"strings"
	"testing"
)

func TestDeezerArtistPicture(t *testing.T) {
	serve(t, 200, `{"data":[{"name":"The Killers Tribute","picture_xl":"https://e/wrong.jpg"},`+
		`{"name":"The Killers","picture_xl":"","picture_big":"https://e/big.jpg"},{"name":"The Killers","picture_xl":"https://e/later.jpg"}]}`)
	same := func(a, b string) bool { return strings.EqualFold(a, b) }
	if u, err := DeezerArtistPicture(context.Background(), nil, "the killers", same); err != nil || u != "https://e/big.jpg" {
		t.Fatalf("got %q %v", u, err)
	}
	if u, _ := DeezerArtistPicture(context.Background(), nil, "Nobody", same); u != "" {
		t.Fatalf("unverified hit taken: %q", u)
	}
	if u, _ := DeezerArtistPicture(context.Background(), nil, "  ", same); u != "" {
		t.Fatal("empty name searched")
	}
	serve(t, 200, `{"data":[{"name":"X","picture_xl":"http://e/plain.jpg"}]}`)
	if u, _ := DeezerArtistPicture(context.Background(), nil, "X", same); u != "" {
		t.Fatalf("non-https picture taken: %q", u)
	}
}
