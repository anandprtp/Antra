package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/applog"
)

func TestLogSaveWritesRedactedTextAndReturnsBasename(t *testing.T) {
	r := applog.NewRing()
	fmt.Fprintf(r, "hello\nX-Go-Token: supersecret12345\n")
	dir := t.TempDir()
	defer restoreDialog(saveDialog)()
	saveDialog = func(context.Context, string) (string, error) { return filepath.Join(dir, "mine"), nil }
	name, err := logSaveTo(context.Background(), r, time.Now())
	if err != nil || name != "mine.txt" {
		t.Fatalf("name %q err %v", name, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "mine.txt"))
	if !strings.Contains(string(b), "hello") || strings.Contains(string(b), "supersecret12345") {
		t.Fatalf("file: %q", b)
	}
}

func TestLogSaveCancelled(t *testing.T) {
	defer restoreDialog(saveDialog)()
	saveDialog = func(context.Context, string) (string, error) { return "", nil }
	if name, err := logSaveTo(context.Background(), applog.NewRing(), time.Now()); name != "" || err != nil {
		t.Fatalf("%q %v", name, err)
	}
}

func restoreDialog(old func(context.Context, string) (string, error)) func() {
	return func() { saveDialog = old }
}
