package app

import (
	"testing"

	"finallyshell/internal/config"
	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"
)

func TestParseShortcutKey(t *testing.T) {
	mods, key, ok := parseShortcutKey("Ctrl+1")
	if !ok || mods != ui.Ctrl || key != ui.Key1 {
		t.Fatalf("parse Ctrl+1 got %v, %v, %v", mods, key, ok)
	}

	mods, key, ok = parseShortcutKey("ctrl+5")
	if !ok || mods != ui.Ctrl || key != ui.Key5 {
		t.Fatalf("parse ctrl+5 got %v, %v, %v", mods, key, ok)
	}

	mods, key, ok = parseShortcutKey("CTRL+9")
	if !ok || mods != ui.Ctrl || key != ui.Key9 {
		t.Fatalf("parse CTRL+9 got %v, %v, %v", mods, key, ok)
	}

	if _, _, ok := parseShortcutKey("Ctrl+0"); ok {
		t.Fatalf("Ctrl+0 should not be valid 1-9 shortcut")
	}

	if _, _, ok := parseShortcutKey("Alt+1"); ok {
		t.Fatalf("Alt+1 should not be valid Ctrl+N shortcut")
	}

	if _, _, ok := parseShortcutKey(""); ok {
		t.Fatalf("empty should not be valid shortcut")
	}
}

func TestBookmarksAddAndShortcuts(t *testing.T) {
	a, _ := testApp(t)
	a.hosts = &config.Store{
		Hosts: []*config.Host{
			{ID: "host-1", Name: "Server 1"},
		},
	}
	a.saveHosts = func(*config.Store) error { return nil }
	a.saveSettings = func(config.Settings) error { return nil }

	s := &Session{Host: a.hosts.Host("host-1")}

	// Add first bookmark
	a.addBookmark(s, "/etc/nginx")
	if len(s.Host.Bookmarks) != 1 {
		t.Fatalf("expected 1 bookmark, got %d", len(s.Host.Bookmarks))
	}
	if s.Host.Bookmarks[0].Path != "/etc/nginx" || s.Host.Bookmarks[0].Shortcut != "Ctrl+1" {
		t.Fatalf("unexpected bookmark: %+v", s.Host.Bookmarks[0])
	}

	// Add second bookmark
	a.addBookmark(s, "/var/log")
	if len(s.Host.Bookmarks) != 2 {
		t.Fatalf("expected 2 bookmarks, got %d", len(s.Host.Bookmarks))
	}
	if s.Host.Bookmarks[1].Path != "/var/log" || s.Host.Bookmarks[1].Shortcut != "Ctrl+2" {
		t.Fatalf("unexpected bookmark: %+v", s.Host.Bookmarks[1])
	}

	// Duplicate should be ignored
	a.addBookmark(s, "/etc/nginx")
	if len(s.Host.Bookmarks) != 2 {
		t.Fatalf("duplicate bookmark should not be added")
	}

	// Find by shortcut
	b1 := a.findBookmarkByShortcut(s, "Ctrl+1")
	if b1 == nil || b1.Path != "/etc/nginx" {
		t.Fatalf("failed to find Ctrl+1 bookmark: %+v", b1)
	}

	b2 := a.findBookmarkByShortcut(s, "ctrl+2")
	if b2 == nil || b2.Path != "/var/log" {
		t.Fatalf("failed to find ctrl+2 bookmark (case-insensitive): %+v", b2)
	}

	b3 := a.findBookmarkByShortcut(s, "Ctrl+3")
	if b3 != nil {
		t.Fatalf("Ctrl+3 should not exist: %+v", b3)
	}
}

func TestSharedBookmarks(t *testing.T) {
	a, _ := testApp(t)
	a.saveSettings = func(config.Settings) error { return nil }

	// Session without a host uses shared bookmarks
	s := &Session{Host: nil}

	a.addBookmark(s, "/opt/data")
	shared := a.sharedBookmarks()
	if len(shared) != 1 || shared[0].Path != "/opt/data" || shared[0].Shortcut != "Ctrl+1" {
		t.Fatalf("unexpected shared bookmark: %+v", shared)
	}

	// Host session merges site bookmarks and shared bookmarks
	host := &config.Host{
		ID:   "h1",
		Name: "H1",
		Bookmarks: []config.Bookmark{
			{Path: "/site/path", Shortcut: "Ctrl+2"},
		},
	}
	sHost := &Session{Host: host}

	all := a.allBookmarks(sHost)
	if len(all) != 2 {
		t.Fatalf("expected 2 merged bookmarks, got %d", len(all))
	}
	if all[0].Path != "/site/path" || all[1].Path != "/opt/data" {
		t.Fatalf("unexpected merged bookmarks: %+v", all)
	}
}

func TestHostLastDirStore(t *testing.T) {
	store := &config.Store{
		Hosts: []*config.Host{
			{ID: "h1", Name: "Server 1", Addr: "192.168.1.1"},
		},
	}

	// Initial LastDir empty
	h := store.Host("h1")
	if h.LastDir != "" {
		t.Fatalf("expected empty LastDir, got %q", h.LastDir)
	}

	// SetLastDir
	changed := store.SetLastDir("h1", "/home/ubuntu/app")
	if !changed {
		t.Fatalf("expected SetLastDir to report true for change")
	}
	if h.LastDir != "/home/ubuntu/app" {
		t.Fatalf("expected LastDir to be updated, got %q", h.LastDir)
	}

	// Setting to same value reports false
	if store.SetLastDir("h1", "/home/ubuntu/app") {
		t.Fatalf("expected SetLastDir to report false for unchanged value")
	}
}

func TestOpenDirDialogInit(t *testing.T) {
	a, _ := testApp(t)
	h := &config.Host{
		ID:      "h1",
		Name:    "H1",
		LastDir: "/home/user",
	}
	s := &Session{Host: h}
	s.files.cwd = "/var/log"
	s.sftp = &sftp.Client{} // mock non-nil sftp

	a.openOpenDirDialog(s)
	if a.openDirDlg == nil {
		t.Fatalf("openDirDlg should not be nil")
	}
	if !a.openDirDlg.open {
		t.Fatalf("openDirDlg should be open")
	}
	if a.openDirDlg.path != "/var/log" {
		t.Fatalf("expected path to be cwd /var/log, got %q", a.openDirDlg.path)
	}
	if a.openDirDlg.tab != 0 {
		t.Fatalf("expected site tab (0), got %d", a.openDirDlg.tab)
	}

	// Session without host defaults to shared bookmarks tab
	sNoHost := &Session{}
	sNoHost.sftp = &sftp.Client{}
	a.openOpenDirDialog(sNoHost)
	if a.openDirDlg.tab != 1 {
		t.Fatalf("expected shared tab (1) for session without host, got %d", a.openDirDlg.tab)
	}
}
