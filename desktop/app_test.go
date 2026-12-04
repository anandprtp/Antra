package main

import "testing"

func TestVersion(t *testing.T) {
	if NewApp().Version() == "" {
		t.Fatal("empty version")
	}
}
