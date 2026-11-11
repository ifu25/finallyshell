package app

import (
	"io/fs"
	"slices"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func sampleFileEntries() []remotefs.Entry {
	t1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t4 := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	return []remotefs.Entry{
		{Name: "zebra.txt", Size: 500, Mode: 0o644, ModTime: t1, UID: 1001, GID: 1001},
		{Name: "docs", Mode: fs.ModeDir | 0o755, ModTime: t3, UID: 1000, GID: 1000},
		{Name: "apple.png", Size: 2000, Mode: 0o600, ModTime: t4, UID: 1000, GID: 1000},
		{Name: "bin", Mode: fs.ModeDir | 0o700, ModTime: t2, UID: 1000, GID: 1000},
		{Name: "middle.log", Size: 100, Mode: 0o666, ModTime: t2, UID: 1002, GID: 1002},
	}
}

func entryNames(entries []remotefs.Entry) []string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}

func TestFileSortByName(t *testing.T) {
	var f fileState
	f.init()
	f.entries = sampleFileEntries()

	// Name ascending (default)
	f.sort = ui.SortOrder{Column: "name", Descending: false}
	f.sortEntries()
	got := entryNames(f.entries)
	want := []string{"bin", "docs", "apple.png", "middle.log", "zebra.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("name asc got %v, want %v", got, want)
	}

	// Name descending: directories still first, but Z to A
	f.sort = ui.SortOrder{Column: "name", Descending: true}
	f.sortEntries()
	got = entryNames(f.entries)
	want = []string{"docs", "bin", "zebra.txt", "middle.log", "apple.png"}
	if !slices.Equal(got, want) {
		t.Fatalf("name desc got %v, want %v", got, want)
	}
}

func TestFileSortBySize(t *testing.T) {
	var f fileState
	f.init()
	f.entries = sampleFileEntries()

	// Size ascending
	f.sort = ui.SortOrder{Column: "size", Descending: false}
	f.sortEntries()
	got := entryNames(f.entries)
	// Directories first (bin, docs), then smallest file (middle.log: 100), zebra.txt (500), apple.png (2000)
	want := []string{"bin", "docs", "middle.log", "zebra.txt", "apple.png"}
	if !slices.Equal(got, want) {
		t.Fatalf("size asc got %v, want %v", got, want)
	}

	// Size descending
	f.sort = ui.SortOrder{Column: "size", Descending: true}
	f.sortEntries()
	got = entryNames(f.entries)
	// Directories first, then largest file (apple.png: 2000), zebra.txt (500), middle.log (100)
	want = []string{"bin", "docs", "apple.png", "zebra.txt", "middle.log"}
	if !slices.Equal(got, want) {
		t.Fatalf("size desc got %v, want %v", got, want)
	}
}

func TestFileSortByModified(t *testing.T) {
	var f fileState
	f.init()
	f.entries = sampleFileEntries()

	// Modified ascending (oldest first)
	f.sort = ui.SortOrder{Column: "modified", Descending: false}
	f.sortEntries()
	got := entryNames(f.entries)
	// Directories: bin (t2), docs (t3). Files: zebra.txt (t1), middle.log (t2), apple.png (t4)
	want := []string{"bin", "docs", "zebra.txt", "middle.log", "apple.png"}
	if !slices.Equal(got, want) {
		t.Fatalf("modified asc got %v, want %v", got, want)
	}

	// Modified descending (newest first)
	f.sort = ui.SortOrder{Column: "modified", Descending: true}
	f.sortEntries()
	got = entryNames(f.entries)
	// Directories: docs (t3), bin (t2). Files: apple.png (t4), middle.log (t2), zebra.txt (t1)
	want = []string{"docs", "bin", "apple.png", "middle.log", "zebra.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("modified desc got %v, want %v", got, want)
	}
}

func TestFileSortPreservesSelection(t *testing.T) {
	a := &App{}
	s := &Session{}
	s.files.init()
	s.files.entries = sampleFileEntries()
	s.files.sort = ui.SortOrder{Column: "name", Descending: false}
	a.sortFiles(s)

	// In name asc: ["bin", "docs", "apple.png", "middle.log", "zebra.txt"]
	// Select "apple.png" (index 2)
	s.files.row = 2
	if s.files.entries[s.files.row].Name != "apple.png" {
		t.Fatalf("expected apple.png at index 2")
	}

	// Sort by name desc: ["docs", "bin", "zebra.txt", "middle.log", "apple.png"] -> index 4
	s.files.sort = ui.SortOrder{Column: "name", Descending: true}
	a.sortFiles(s)

	if s.files.row != 4 || s.files.entries[s.files.row].Name != "apple.png" {
		t.Fatalf("expected selection to stay with apple.png at index 4, got row %d (%s)", s.files.row, s.files.entries[s.files.row].Name)
	}
}

func TestFileSortUI(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "srv", "1.2.3.4")
	s.files.init()
	s.files.cwd = "/"
	s.files.entries = sampleFileEntries()
	a.active = len(a.sessions) - 1

	tt := ui.NewTester(a.View, 1280, 1000)
	p.tt = tt
	tt.Frame()

	// Initial sort is name ascending
	if s.files.sort.Column != "name" || s.files.sort.Descending {
		t.Fatalf("initial sort: %v", s.files.sort)
	}

	// Click Size header
	tt.Click(locales.ColSize())
	tt.Frame()

	if s.files.sort.Column != "size" {
		t.Fatalf("after clicking size: %v", s.files.sort)
	}
	want := []string{"bin", "docs", "middle.log", "zebra.txt", "apple.png"}
	if got := entryNames(s.files.entries); !slices.Equal(got, want) {
		t.Fatalf("entries after clicking size got %v, want %v", got, want)
	}

	// Click Size header again to toggle descending
	tt.Click(locales.ColSize())
	tt.Frame()

	if s.files.sort.Column != "size" || !s.files.sort.Descending {
		t.Fatalf("after clicking size again: %v", s.files.sort)
	}
	wantDesc := []string{"bin", "docs", "apple.png", "zebra.txt", "middle.log"}
	if got := entryNames(s.files.entries); !slices.Equal(got, wantDesc) {
		t.Fatalf("entries after clicking size desc got %v, want %v", got, wantDesc)
	}
}

func TestFileSortToolbarMenu(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "srv", "1.2.3.4")
	s.files.init()
	s.files.cwd = "/"
	s.files.entries = sampleFileEntries()
	a.active = len(a.sessions) - 1

	tt := ui.NewTester(a.View, 1280, 1000)
	p.tt = tt
	tt.Frame()

	// Click sort toolbar button
	if err := tt.Click(locales.SortBy()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	menu := tt.Menu()
	if !slices.Contains(menu, locales.ColSize()) || !slices.Contains(menu, locales.SortDescending()) {
		t.Fatalf("sort menu missing items: %v", menu)
	}

	// Choose Size
	if err := tt.ChooseMenuItem(locales.ColSize()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if s.files.sort.Column != "size" {
		t.Fatalf("expected sort column to be size, got %s", s.files.sort.Column)
	}
}

func TestFileSortPersistence(t *testing.T) {
	a, p := testApp(t)
	savedSettings := 0
	a.saveSettings = func(config.Settings) error {
		savedSettings++
		return nil
	}

	// 1. First session: sort by size descending
	s1 := demoSession(a, "srv1", "1.2.3.4")
	s1.files.init()
	s1.files.cwd = "/"
	s1.files.entries = sampleFileEntries()
	a.active = len(a.sessions) - 1

	tt := ui.NewTester(a.View, 1280, 1000)
	p.tt = tt
	tt.Frame()

	// Click Size header to sort by size ascending
	tt.Click(locales.ColSize())
	tt.Frame()

	if a.settings.FileSortColumn != "size" || a.settings.FileSortDescending {
		t.Fatalf("settings sort got col=%q desc=%v, want size/false", a.settings.FileSortColumn, a.settings.FileSortDescending)
	}

	// Click Size header again to toggle descending
	tt.Click(locales.ColSize())
	tt.Frame()

	if a.settings.FileSortColumn != "size" || !a.settings.FileSortDescending {
		t.Fatalf("settings sort got col=%q desc=%v, want size/true", a.settings.FileSortColumn, a.settings.FileSortDescending)
	}
	if savedSettings == 0 {
		t.Fatalf("expected settings to be saved")
	}

	// 2. Open a new session: should automatically inherit the remembered sort order (size descending)
	h2 := &config.Host{ID: "srv2", Name: "Server 2", Addr: "5.6.7.8", User: "root", Auth: config.AuthPassword}
	a.hosts.Add(h2)
	a.passwords[h2.ID] = "secret"
	a.openSession(h2)
	s2 := a.current()
	if s2 == nil || s2 == s1 {
		t.Fatalf("expected new current session")
	}

	if s2.files.sort.Column != "size" || !s2.files.sort.Descending {
		t.Fatalf("new session sort order got %+v, want size/descending", s2.files.sort)
	}

	// Load entries into s2: verify entries get sorted by size descending
	s2.files.cwd = "/"
	s2.files.entries = sampleFileEntries()
	s2.files.sortEntries()
	wantDesc := []string{"bin", "docs", "apple.png", "zebra.txt", "middle.log"}
	if got := entryNames(s2.files.entries); !slices.Equal(got, wantDesc) {
		t.Fatalf("entries in new session got %v, want %v", got, wantDesc)
	}
}
