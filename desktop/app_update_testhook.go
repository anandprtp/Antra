//go:build updatetest

package main

import (
	"log"
	"os"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/selfupdate"
)

// Only in builds made with -tags updatetest (the live update proof, docs/UPDATES.md); release builds never have
// this file, so nothing can point a shipped app at another release server or key.
//
//	ANTRA_UPDATE_TEST_URL  a fake release server on loopback: http://127.0.0.1:<port>
//	ANTRA_UPDATE_TEST_KEY  the base64 public key that signed its manifest
//	ANTRA_UPDATE_TEST_SOON check 3 s after start instead of 15 s
func init() {
	updateTestHook = func(u *updater) {
		src, ok := selfupdate.Local(os.Getenv("ANTRA_UPDATE_TEST_URL"))
		pub, err := selfupdate.ParseKey(os.Getenv("ANTRA_UPDATE_TEST_KEY"))
		if !ok || err != nil {
			log.Print("updatetest: ANTRA_UPDATE_TEST_URL/KEY missing or not loopback; using GitHub")
			return
		}
		u.src, u.pub = src, pub
		log.Printf("updatetest: releases from %s", src.Base)
	}
	if os.Getenv("ANTRA_UPDATE_TEST_SOON") != "" {
		updateFirstCheck = 3 * time.Second
	}
}
