package app

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// clipboardFiles returns the list of existing local files or directories from
// the system clipboard (CF_HDROP on Windows, or valid local paths in clipboard text).
func (a *App) clipboardFiles(c *ui.Context) []string {
	// First check system file-drop clipboard (e.g. copied from Windows Explorer)
	if files := systemClipboardFiles(); len(files) > 0 {
		var valid []string
		for _, f := range files {
			f = strings.TrimSpace(f)
			if f != "" {
				if _, err := os.Stat(f); err == nil {
					valid = append(valid, f)
				}
			}
		}
		if len(valid) > 0 {
			return valid
		}
	}

	// Fallback: check if clipboard text contains valid local file paths
	text := c.ReadClipboard()
	if text == "" {
		return nil
	}
	var paths []string
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.Trim(line, `"'`)
		if line == "" {
			continue
		}
		clean := filepath.Clean(line)
		if fi, err := os.Stat(clean); err == nil && (fi.Mode().IsRegular() || fi.IsDir()) {
			paths = append(paths, clean)
		}
	}
	return paths
}

// pasteFiles uploads the local files/folders currently in the clipboard into dir.
func (a *App) pasteFiles(c *ui.Context, s *Session, dir string) {
	if s == nil || s.sftp == nil || dir == "" {
		return
	}
	files := a.clipboardFiles(c)
	if len(files) == 0 {
		return
	}
	a.upload(s, files, dir)
}
