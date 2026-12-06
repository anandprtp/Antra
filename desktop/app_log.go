package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/applog"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// saveDialog is the native save dialog; tests replace it.
var saveDialog = func(ctx context.Context, name string) (string, error) {
	return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{
		Title:           "Save activity log",
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "Text file (*.txt)", Pattern: "*.txt"}},
	})
}

// LogTail returns the log lines from number next on (already redacted).
func (a *App) LogTail(next int) applog.Chunk { return applog.Default.Tail(next) }

// LogSave writes the redacted log where the user chooses and returns the file's name, or "" if cancelled.
func (a *App) LogSave() (string, error) {
	return logSaveTo(a.context(), applog.Default, time.Now())
}

func logSaveTo(ctx context.Context, r *applog.Ring, now time.Time) (string, error) {
	target, err := saveDialog(ctx, "antra-log-"+now.Format("20060102-150405")+".txt")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(target) == "" {
		return "", nil
	}
	if filepath.Ext(target) == "" {
		target += ".txt"
	}
	// 0600: the log may still hold something we did not recognise.
	if err := os.WriteFile(target, []byte(r.Text()), 0o600); err != nil {
		return "", err
	}
	return filepath.Base(target), nil
}
