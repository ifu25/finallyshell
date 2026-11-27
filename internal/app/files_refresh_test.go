package app

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestFilePanelF5Refresh(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "files", "127.0.0.1")
	a.active = 0
	remote := t.TempDir()
	remoteDir := path.Clean(filepath.ToSlash(remote))
	if err := os.WriteFile(filepath.Join(remote, "deploy.sh"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "app.yaml"), []byte("port: 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(remote, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.sftp = localSFTP(t)
	s.files = fileState{}
	s.files.init()

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openDir(s, remoteDir)
	p.until(t, "initial listing", func() bool {
		return s.files.cwd == remoteDir && !s.files.loading && len(s.files.treeBusy) == 0 && len(s.files.entries) == 3
	})
	tt.Frame()
	tt.Frame()

	// 1. Focus in file table: F5 refreshes and shows externally added file,
	// while keeping the chosen row aligned with its new index.
	tt.ClickAt(rowCenter(t, tt, "deploy.sh"))
	tt.Frame()
	if got := s.files.chosenNames(); !slices.Equal(got, []string{"deploy.sh"}) {
		t.Fatalf("chosen before refresh = %q", got)
	}
	if err := os.WriteFile(filepath.Join(remote, "00-added.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	seqBefore := s.files.listSeq
	tt.Key(0, ui.KeyF5)
	p.until(t, "F5 refresh in file table", func() bool {
		return s.files.listSeq > seqBefore && !s.files.loading
	})
	tt.Frame()
	if !slices.ContainsFunc(s.files.entries, func(e remotefs.Entry) bool { return e.Name == "00-added.txt" }) {
		t.Fatalf("00-added.txt missing after F5 in file table")
	}
	if got := s.files.chosenNames(); !slices.Equal(got, []string{"deploy.sh"}) {
		t.Fatalf("chosen after refresh = %q, want [deploy.sh]", got)
	}
	if s.files.row < 0 || s.files.row >= len(s.files.entries) || s.files.entries[s.files.row].Name != "deploy.sh" {
		t.Fatalf("row %d does not track deploy.sh after refresh", s.files.row)
	}

	// Removing the chosen file externally and pressing F5 clears stale selection.
	if err := os.Remove(filepath.Join(remote, "deploy.sh")); err != nil {
		t.Fatal(err)
	}
	seqBefore = s.files.listSeq
	tt.Key(0, ui.KeyF5)
	p.until(t, "F5 refresh after external delete", func() bool {
		return s.files.listSeq > seqBefore && !s.files.loading
	})
	tt.Frame()
	if s.files.chosen.Len() != 0 {
		t.Fatalf("stale selection left after external delete: len=%d", s.files.chosen.Len())
	}

	// 2. Focus in folder tree: F5 refreshes the file list and tree subdirs.
	// On Windows remoteDir has a drive prefix (C:/...) outside "/", so attach it
	// under "/" for the folder tree if not already present.
	tree := &s.files.tree
	findInTree := func(target string) int {
		for i := range tree.Rows() {
			if tree.Item(i) == target {
				return i
			}
		}
		return -1
	}
	idx := findInTree(remoteDir)
	if idx < 0 {
		s.files.subdirs["/"] = []string{remoteDir}
		s.files.tree.Open.Add("/")
		tt.Frame()
		tt.Frame()
		idx = findInTree(remoteDir)
	}
	if idx < 0 {
		t.Fatalf("%s not found in folder tree", remoteDir)
	}
	tree.List.ScrollIntoView(idx)
	tt.Frame()
	tt.Frame()
	tt.ClickAt(rowCenter(t, tt, path.Base(remoteDir)))
	tt.Frame()
	if err := os.WriteFile(filepath.Join(remote, "from-tree.txt"), []byte("tree"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(remote, "sub2"), 0o755); err != nil {
		t.Fatal(err)
	}
	seqBefore = s.files.listSeq
	tt.Key(0, ui.KeyF5)
	p.until(t, "F5 refresh in folder tree", func() bool {
		return s.files.listSeq > seqBefore && !s.files.loading
	})
	tt.Frame()
	if !slices.ContainsFunc(s.files.entries, func(e remotefs.Entry) bool { return e.Name == "from-tree.txt" }) {
		t.Fatalf("from-tree.txt missing after F5 in folder tree")
	}
	if !slices.Contains(s.files.subdirs[remoteDir], path.Join(remoteDir, "sub2")) {
		t.Fatalf("sub2 missing from tree subdirs after F5: %q", s.files.subdirs[remoteDir])
	}

	// 3. Focus in the path input inside the file panel toolbar: F5 refreshes.
	if box, ok := tt.Find(remoteDir); ok {
		tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
		tt.Frame()
		if err := os.WriteFile(filepath.Join(remote, "from-path.txt"), []byte("path"), 0o644); err != nil {
			t.Fatal(err)
		}
		seqBefore = s.files.listSeq
		tt.Key(0, ui.KeyF5)
		p.until(t, "F5 refresh from path input", func() bool {
			return s.files.listSeq > seqBefore && !s.files.loading
		})
		tt.Frame()
		if !slices.ContainsFunc(s.files.entries, func(e remotefs.Entry) bool { return e.Name == "from-path.txt" }) {
			t.Fatalf("from-path.txt missing after F5 from path input")
		}
	}

	// 4. Focus in the panel's Files tab button: F5 still refreshes the file list.
	if err := tt.Click(locales.TabFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := os.WriteFile(filepath.Join(remote, "from-tab.txt"), []byte("tab"), 0o644); err != nil {
		t.Fatal(err)
	}
	seqBefore = s.files.listSeq
	tt.Key(0, ui.KeyF5)
	p.until(t, "F5 refresh from Files tab", func() bool {
		return s.files.listSeq > seqBefore && !s.files.loading
	})
	tt.Frame()
	if !slices.ContainsFunc(s.files.entries, func(e remotefs.Entry) bool { return e.Name == "from-tab.txt" }) {
		t.Fatalf("from-tab.txt missing after F5 from Files tab")
	}

	// 5. Loading indicator renders in-place on the refresh button without shifting
	// toolbar buttons (e.g., Home and Download stay at the exact same X coordinate).
	homeBefore, ok := tt.Find(locales.HomeFolder())
	if !ok {
		t.Fatalf("home button not found")
	}
	dlBefore, ok := tt.Find(locales.Download())
	if !ok {
		t.Fatalf("download button not found")
	}
	s.files.loading = true
	tt.Frame()
	homeLoading, ok := tt.Find(locales.HomeFolder())
	if !ok {
		t.Fatalf("home button not found while loading")
	}
	dlLoading, ok := tt.Find(locales.Download())
	if !ok {
		t.Fatalf("download button not found while loading")
	}
	if homeLoading.X != homeBefore.X || dlLoading.X != dlBefore.X {
		t.Fatalf("toolbar shifted during loading: home X %.1f->%.1f, download X %.1f->%.1f",
			homeBefore.X, homeLoading.X, dlBefore.X, dlLoading.X)
	}
	s.files.loading = false
	tt.Frame()
}

func TestF5InTerminalReachesShellAndDoesNotRefreshFiles(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "web-1", "45.56.78.90")
	a.active = 0
	dir := path.Clean(filepath.ToSlash(t.TempDir()))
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
	a.openDir(s, dir)
	p.until(t, "initial dir listing", func() bool { return s.files.cwd == dir && !s.files.loading })
	tt.Frame()

	// Focus the terminal and press F5: the shell must receive F5, and the
	// file panel must not trigger a refresh.
	tt.ClickAt(760, 260)
	conn.sent(t, term)
	seqBefore := s.files.listSeq
	tt.Key(0, ui.KeyF5)
	if got := conn.sent(t, term); got != "\x1b[15~" {
		t.Errorf("F5 in terminal sent %q, want %q", got, "\x1b[15~")
	}
	tt.Frame()
	if s.files.listSeq != seqBefore {
		t.Errorf("F5 in terminal refreshed file list: seq %d -> %d", seqBefore, s.files.listSeq)
	}
}
