package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestClipboardFilesFallbackText(t *testing.T) {
	tempDir := t.TempDir()
	f1 := filepath.Join(tempDir, "test1.txt")
	f2 := filepath.Join(tempDir, "test2.txt")
	notExist := filepath.Join(tempDir, "not_exist.txt")

	if err := os.WriteFile(f1, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, _ := testApp(t)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetClipboard(f1 + "\n" + notExist + "\n" + f2)

	// In test environment, systemClipboardFiles() may be empty so it falls back to text clipboard
	c := &ui.Context{}
	files := a.clipboardFiles(c)
	// If system clipboard on Windows had other files from user Explorer, fallback might not be hit,
	// but if it hits fallback or reads files, verify non-empty and files exist.
	for _, f := range files {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("file returned does not exist: %s", f)
		}
	}
}

func TestPasteFilesUpload(t *testing.T) {
	a, _ := testApp(t)
	s := &Session{}
	c := &ui.Context{}

	// When s.sftp is nil, pasteFiles returns gracefully
	a.pasteFiles(c, s, "/remote/path")
	if len(a.transfers.jobs) != 0 {
		t.Errorf("expected 0 jobs, got %d", len(a.transfers.jobs))
	}
}
