package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/export"
	"github.com/anandprtp/Antra/desktop/internal/extlink"
)

// exportSource is the queue: it knows each job's rows (track + saved file) and release name.
type exportSource interface {
	ExportRows(jobID string) (rows []export.Row, release string, err error)
}

// ExportTracklist writes a job's tracklist through a save dialog and returns the file's
// basename ("" when the user cancelled). format: csv, txt, m3u8, xspf or json.
func (a *App) ExportTracklist(jobID, format string) (string, error) {
	ext, ok := export.Ext[format]
	if !ok {
		return "", errors.New("that export format is not supported")
	}
	src := a.exports
	if src == nil {
		q, err := a.queue()
		if err != nil {
			return "", errors.New("nothing to export yet")
		}
		src = q
	}
	rows, release, err := src.ExportRows(jobID)
	if err != nil {
		return "", errors.New("that download is no longer available to export")
	}
	if len(rows) == 0 {
		return "", errors.New("nothing to export yet")
	}
	name := release
	if name == "" {
		name = "tracklist"
	}
	out, err := a.askSave("Export tracklist", sanitizeName(name)+ext)
	if err != nil || out == "" {
		return "", err
	}
	if err := export.Write(out, format, rows, release); err != nil {
		return "", errors.New("the tracklist could not be saved")
	}
	return filepath.Base(out), nil
}

// sanitizeName keeps a release name usable as a default file name.
func sanitizeName(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			b[i] = '_'
		}
	}
	if len(b) > 100 {
		b = b[:100]
	}
	return string(b)
}

func (a *App) askSave(title, name string) (string, error) {
	if a.saveFile != nil {
		return a.saveFile(title, name)
	}
	opts := runtime.SaveDialogOptions{Title: title, DefaultFilename: name}
	if ext := strings.ToLower(filepath.Ext(name)); ext != "" { // the dialog offers the file's own type, not "All Files (*.*)"
		opts.Filters = []runtime.FileFilter{{DisplayName: strings.ToUpper(ext[1:]) + " file (*" + ext + ")", Pattern: "*" + ext}}
	}
	return runtime.SaveFileDialog(a.context(), opts)
}

// OpenExternal opens an https link in the OS browser; anything else is refused.
func (a *App) OpenExternal(url string) error {
	if !extlink.Safe(url) {
		return errors.New("that link cannot be opened")
	}
	if a.openURL != nil {
		a.openURL(url)
		return nil
	}
	runtime.BrowserOpenURL(a.context(), url)
	return nil
}
