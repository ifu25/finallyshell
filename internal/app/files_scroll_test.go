package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUploadRevealsNewFileSortedByModifiedDesc(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "files", "127.0.0.1")
	a.active = 0
	remote, local := t.TempDir(), t.TempDir()
	remoteDir := path.Clean(filepath.ToSlash(remote))
	s.sftp = localSFTP(t)
	s.files = fileState{}
	s.files.init()
	s.files.sort = ui.SortOrder{Column: "modified", Descending: true}

	// Populate enough older files so the file table overflows vertically.
	baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	for i := range 40 {
		name := fmt.Sprintf("patch_%02d.gs", i)
		fp := filepath.Join(remote, name)
		if err := os.WriteFile(fp, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := baseTime.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(fp, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openDir(s, remoteDir)
	p.until(t, "initial listing", func() bool { return s.files.cwd == remoteDir && !s.files.loading && len(s.files.entries) == 40 })
	tt.Frame()
	tt.Frame()

	first, last := s.files.table.Visible()
	if first != 0 || last >= len(s.files.entries)-1 {
		t.Fatalf("expected scrollable table starting at top, got visible [%d, %d] of %d", first, last, len(s.files.entries))
	}

	// Case 1: At top of date-descending list, upload a newer file.
	// Without KeepOffset/reveal, ListState anchored to patch_39.gs and scrolled
	// down by one row, hiding the newly uploaded file above the viewport.
	newest1 := filepath.Join(local, "newest_upload_1.gs")
	if err := os.WriteFile(newest1, []byte("new-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.upload(s, []string{newest1}, remoteDir)
	p.until(t, "first upload", func() bool { return len(a.transfers.jobs) == 1 && a.transfers.active() == 0 })
	p.until(t, "listing after first upload", func() bool { return !s.files.loading && len(s.files.entries) == 41 })
	tt.Frame()
	tt.Frame()

	if s.files.entries[0].Name != "newest_upload_1.gs" {
		t.Fatalf("expected newest_upload_1.gs at index 0, got %q", s.files.entries[0].Name)
	}
	first, last = s.files.table.Visible()
	if first != 0 {
		t.Fatalf("expected table to stay at top (first=0) after upload, got visible [%d, %d]", first, last)
	}
	if !tt.HasText("newest_upload_1.gs") {
		t.Fatalf("newly uploaded file is not visible in viewport")
	}
	if got := s.files.chosenNames(); !slices.Equal(got, []string{"newest_upload_1.gs"}) {
		t.Fatalf("expected newly uploaded file to be selected, got %q", got)
	}

	// Case 2: Scroll down away from the top, then upload an even newer file.
	// Age newest_upload_1.gs on the server so newest_upload_2.gs is strictly
	// newer (SFTP v3 timestamps have 1-second precision).
	older := baseTime.Add(50 * time.Minute)
	if err := os.Chtimes(filepath.Join(remote, "newest_upload_1.gs"), older, older); err != nil {
		t.Fatal(err)
	}
	s.files.table.ScrollTo(25, ui.Start)
	tt.Frame()
	tt.Frame()
	if f, _ := s.files.table.Visible(); f < 15 {
		t.Fatalf("expected table to be scrolled down, got first=%d", f)
	}

	newest2 := filepath.Join(local, "newest_upload_2.gs")
	if err := os.WriteFile(newest2, []byte("new-2"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.upload(s, []string{newest2}, remoteDir)
	p.until(t, "second upload", func() bool { return len(a.transfers.jobs) == 2 && a.transfers.active() == 0 })
	p.until(t, "listing after second upload", func() bool { return !s.files.loading && len(s.files.entries) == 42 })
	tt.Frame()
	tt.Frame()

	if s.files.entries[0].Name != "newest_upload_2.gs" {
		t.Fatalf("expected newest_upload_2.gs at index 0, got %q", s.files.entries[0].Name)
	}
	first, last = s.files.table.Visible()
	if first != 0 || !tt.HasText("newest_upload_2.gs") {
		t.Fatalf("expected newest_upload_2.gs scrolled into view at top, got visible [%d, %d], hasText=%v", first, last, tt.HasText("newest_upload_2.gs"))
	}
	if got := s.files.chosenNames(); !slices.Equal(got, []string{"newest_upload_2.gs"}) {
		t.Fatalf("expected newest_upload_2.gs to be selected, got %q", got)
	}

	// Case 3: Manual refresh while at top after an external file arrives on the server.
	// KeepOffset ensures the table stays at row 0 instead of drifting down.
	ext := filepath.Join(remote, "external_newer.gs")
	if err := os.WriteFile(ext, []byte("ext"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(10 * time.Second)
	if err := os.Chtimes(ext, later, later); err != nil {
		t.Fatal(err)
	}
	a.openDir(s, remoteDir)
	p.until(t, "manual refresh", func() bool { return !s.files.loading && len(s.files.entries) == 43 })
	tt.Frame()
	tt.Frame()

	if s.files.entries[0].Name != "external_newer.gs" {
		t.Fatalf("expected external_newer.gs at index 0, got %q", s.files.entries[0].Name)
	}
	first, last = s.files.table.Visible()
	if first != 0 || !tt.HasText("external_newer.gs") {
		t.Fatalf("expected external_newer.gs visible at top after manual refresh, got visible [%d, %d]", first, last)
	}
}

func TestUploadRevealsNewFileSortedByNameAsc(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "files", "127.0.0.1")
	a.active = 0
	remote, local := t.TempDir(), t.TempDir()
	remoteDir := path.Clean(filepath.ToSlash(remote))
	s.sftp = localSFTP(t)
	s.files = fileState{}
	s.files.init()
	s.files.sort = ui.SortOrder{Column: "name", Descending: false}

	for i := range 40 {
		fp := filepath.Join(remote, fmt.Sprintf("file_%02d.txt", i))
		if err := os.WriteFile(fp, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openDir(s, remoteDir)
	p.until(t, "initial listing", func() bool { return s.files.cwd == remoteDir && !s.files.loading && len(s.files.entries) == 40 })
	tt.Frame()
	tt.Frame()

	// Upload a file that sorts at the very end (offscreen below).
	tail := filepath.Join(local, "zzz_tail.txt")
	if err := os.WriteFile(tail, []byte("tail"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.upload(s, []string{tail}, remoteDir)
	p.until(t, "tail upload", func() bool { return len(a.transfers.jobs) == 1 && a.transfers.active() == 0 })
	p.until(t, "listing after tail upload", func() bool { return !s.files.loading && len(s.files.entries) == 41 })
	tt.Frame()
	tt.Frame()

	lastIdx := len(s.files.entries) - 1
	if s.files.entries[lastIdx].Name != "zzz_tail.txt" {
		t.Fatalf("expected zzz_tail.txt at index %d, got %q", lastIdx, s.files.entries[lastIdx].Name)
	}
	first, last := s.files.table.Visible()
	if lastIdx < first || lastIdx > last || !tt.HasText("zzz_tail.txt") {
		t.Fatalf("expected zzz_tail.txt (index %d) visible in [%d, %d], hasText=%v", lastIdx, first, last, tt.HasText("zzz_tail.txt"))
	}
}
