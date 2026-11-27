package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestFilePanelMouseBackForwardNavigation(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "files", "127.0.0.1")
	a.active = 0
	root := t.TempDir()
	for _, sub := range []string{"dirA", "dirA/nested", "dirB", "dirC"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "root.txt"), []byte("r"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dirA", "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dirA", "nested", "n.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dirB", "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	rootDir := path.Clean(filepath.ToSlash(root))
	dirA := path.Join(rootDir, "dirA")
	nested := path.Join(dirA, "nested")
	dirB := path.Join(rootDir, "dirB")
	dirC := path.Join(rootDir, "dirC")

	s.sftp = localSFTP(t)
	s.files = fileState{}
	s.files.init()

	conn := &keyConn{done: make(chan struct{})}
	defer close(conn.done)
	opts := a.terminalOptions(s.Host)
	opts.Conn = conn
	term, err := terminal.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	s.setTerm(term)

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt

	openAndWait := func(dir string) {
		t.Helper()
		seq := s.files.listSeq
		a.openDir(s, dir)
		p.until(t, "open "+dir, func() bool {
			return s.files.listSeq > seq && !s.files.loading && s.files.cwd == dir
		})
		tt.Frame()
	}

	// Build a history trail: root -> dirA -> dirA/nested -> dirB.
	openAndWait(rootDir)
	openAndWait(dirA)
	openAndWait(nested)
	openAndWait(dirB)

	if want := []string{rootDir, dirA, nested, dirB}; !slices.Equal(s.files.history, want) || s.files.historyIdx != 3 {
		t.Fatalf("history = %q idx=%d, want %q idx=3", s.files.history, s.files.historyIdx, want)
	}

	// 1. Focus in file table: KeyBack steps back, KeyForward steps forward.
	tt.ClickAt(rowCenter(t, tt, "b.txt"))
	tt.Frame()

	// F5 refresh does not pollute history.
	seq := s.files.listSeq
	tt.Key(0, ui.KeyF5)
	p.until(t, "F5 refresh", func() bool { return s.files.listSeq > seq && !s.files.loading })
	if len(s.files.history) != 4 || s.files.historyIdx != 3 {
		t.Fatalf("F5 changed history: %q idx=%d", s.files.history, s.files.historyIdx)
	}

	pressAndWait := func(key ui.Key, wantDir string) {
		t.Helper()
		seq := s.files.listSeq
		tt.Key(0, key)
		p.until(t, "nav to "+wantDir, func() bool {
			return s.files.listSeq > seq && !s.files.loading && s.files.cwd == wantDir
		})
		tt.Frame()
	}

	pressAndWait(ui.KeyBack, nested)
	pressAndWait(ui.KeyBack, dirA)
	if !s.files.canGoBack() || !s.files.canGoForward() {
		t.Fatalf("expected both back and forward available at idx=%d", s.files.historyIdx)
	}
	pressAndWait(ui.KeyForward, nested)
	pressAndWait(ui.KeyForward, dirB)
	if s.files.canGoForward() {
		t.Fatalf("expected canGoForward=false at end of history")
	}

	// Pressing KeyForward at the end is a no-op.
	seq = s.files.listSeq
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	if s.files.listSeq != seq {
		t.Fatalf("KeyForward at end triggered unexpected listDir")
	}

	// 2. Navigating to a new directory from the middle truncates forward history.
	pressAndWait(ui.KeyBack, nested)
	pressAndWait(ui.KeyBack, dirA)
	openAndWait(dirC)
	if want := []string{rootDir, dirA, dirC}; !slices.Equal(s.files.history, want) || s.files.historyIdx != 2 {
		t.Fatalf("after branch: history = %q idx=%d, want %q idx=2", s.files.history, s.files.historyIdx, want)
	}

	// 3. Focus in Files tab button: KeyBack and KeyForward still work.
	if err := tt.Click(locales.TabFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pressAndWait(ui.KeyBack, dirA)
	pressAndWait(ui.KeyForward, dirC)

	// 4. Focus in terminal, pointer hovering over file panel: mouse Back/Forward
	// still navigates the file panel directly without clicking first.
	tt.ClickAt(760, 260) // focus terminal
	tt.Frame()
	// Move pointer into the file panel (around the refresh button / table area).
	homeBox, ok := tt.Find(locales.HomeFolder())
	if !ok {
		t.Fatal("home button not found")
	}
	tt.Move(homeBox.X+homeBox.W/2, homeBox.Y+homeBox.H/2)
	tt.Frame()
	pressAndWait(ui.KeyBack, dirA)
	pressAndWait(ui.KeyForward, dirC)

	// 5. Focus in terminal AND pointer over terminal: mouse Back/Forward does NOT
	// navigate the file panel.
	tt.Move(760, 260)
	tt.Frame()
	seq = s.files.listSeq
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if s.files.listSeq != seq || s.files.cwd != dirC {
		t.Fatalf("KeyBack while hovering terminal navigated files: cwd=%s", s.files.cwd)
	}

	// 6. If a target history folder was removed externally, going back reports an
	// error without corrupting historyIdx.
	if err := os.RemoveAll(filepath.Join(root, "dirA")); err != nil {
		t.Fatal(err)
	}
	tt.Move(homeBox.X+homeBox.W/2, homeBox.Y+homeBox.H/2)
	tt.Frame()
	seq = s.files.listSeq
	tt.Key(0, ui.KeyBack)
	p.until(t, "failed back navigation", func() bool {
		return s.files.listSeq > seq && !s.files.loading
	})
	tt.Frame()
	if s.files.err == nil || s.files.cwd != dirC || s.files.historyIdx != 2 {
		t.Fatalf("expected error keeping cwd=%s idx=2; got err=%v cwd=%s idx=%d", dirC, s.files.err, s.files.cwd, s.files.historyIdx)
	}
}

func TestFileHistoryRewriteAndCap(t *testing.T) {
	var f fileState
	f.init()

	// Record more than maxFileHistory entries and verify cap.
	for i := range maxFileHistory + 20 {
		f.recordHistory(fmt.Sprintf("/dir/%d", i))
	}
	if len(f.history) != maxFileHistory || f.historyIdx != maxFileHistory-1 {
		t.Fatalf("len=%d idx=%d, want %d/%d", len(f.history), f.historyIdx, maxFileHistory, maxFileHistory-1)
	}
	if f.history[0] != "/dir/20" || f.history[len(f.history)-1] != fmt.Sprintf("/dir/%d", maxFileHistory+19) {
		t.Fatalf("unexpected bounds: first=%s last=%s", f.history[0], f.history[len(f.history)-1])
	}

	// Rename rewrites matching prefix and preserves index.
	f.init()
	for _, d := range []string{"/a", "/a/old", "/a/old/sub", "/b"} {
		f.recordHistory(d)
	}
	f.historyIdx = 2 // /a/old/sub
	f.rewriteHistory("/a/old", "/a/new")
	if want := []string{"/a", "/a/new", "/a/new/sub", "/b"}; !slices.Equal(f.history, want) || f.historyIdx != 2 {
		t.Fatalf("rename rewrite: history=%q idx=%d, want %q idx=2", f.history, f.historyIdx, want)
	}

	// Delete removes matching entries and collapses adjacent duplicates.
	f.init()
	for _, d := range []string{"/a", "/a/del", "/a", "/b"} {
		f.recordHistory(d)
	}
	f.historyIdx = 3 // /b
	f.rewriteHistory("/a/del", "")
	if want := []string{"/a", "/b"}; !slices.Equal(f.history, want) || f.historyIdx != 1 {
		t.Fatalf("delete rewrite: history=%q idx=%d, want %q idx=1", f.history, f.historyIdx, want)
	}
}
