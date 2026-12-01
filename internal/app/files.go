package app

import (
	"cmp"
	"fmt"
	"path"
	"runtime"
	"slices"
	"strings"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

const maxFileHistory = 100

// fileState is the file panel of a session.
type fileState struct {
	cwd        string
	pathEdit   string
	entries    []remotefs.Entry
	shown      []remotefs.Entry
	search     fileSearch
	focusTable bool // 文件列表绘制后重新取得键盘焦点
	loading    bool
	err        error
	table      ui.ListState
	chosen     ui.Selection[string] // names in cwd
	row        int
	sort       ui.SortOrder
	sortedBy   ui.SortOrder

	// reveal holds entry names to choose and scroll into view once cwd is
	// read again: a file just renamed, made, or uploaded.
	reveal  []string
	listSeq uint64

	// Navigation history of visited directories (oldest first).
	history           []string
	historyIdx        int
	historyPending    bool
	pendingHistoryIdx int

	tree     ui.OutlineState[string]
	treeRow  int
	subdirs  map[string][]string // the directories in each loaded directory
	treeBusy map[string]bool
}

type sftpError struct{ err error }

func (e *sftpError) Error() string { return "sftp: " + e.err.Error() }

type dirError struct {
	dir string
	err error
}

func (e *dirError) Error() string { return e.dir + ": " + e.err.Error() }

func fileErrorText(err error) string {
	switch e := err.(type) {
	case *sftpError:
		return locales.SftpUnavailable(e.err.Error())
	case *dirError:
		return locales.CannotOpenFolder(e.dir, e.err.Error())
	}
	return err.Error()
}

func (f *fileState) init() {
	f.subdirs = map[string][]string{}
	f.treeBusy = map[string]bool{}
	f.row = -1
	f.treeRow = -1
	f.history = nil
	f.historyIdx = -1
	f.historyPending = false
	f.pendingHistoryIdx = 0
	f.tree.Open.Add("/")
	f.sort = ui.SortOrder{}
	f.sortedBy = f.sort
}

// navBaseIdx returns the effective history index for the next back/forward
// step, accounting for an in-flight history navigation so rapid side-button
// clicks step through multiple folders smoothly.
func (f *fileState) navBaseIdx() int {
	if f.loading && f.historyPending && f.pendingHistoryIdx >= 0 && f.pendingHistoryIdx < len(f.history) {
		return f.pendingHistoryIdx
	}
	if f.historyIdx >= 0 && f.historyIdx < len(f.history) {
		return f.historyIdx
	}
	return -1
}

func (f *fileState) canGoBack() bool {
	return f.navBaseIdx() > 0
}

func (f *fileState) canGoForward() bool {
	idx := f.navBaseIdx()
	return idx >= 0 && idx < len(f.history)-1
}

// recordHistory appends dir after the current history position, dropping any
// forward entries, as a browser or file manager does.
func (f *fileState) recordHistory(dir string) {
	if dir == "" {
		return
	}
	if len(f.history) == 0 {
		f.history = []string{dir}
		f.historyIdx = 0
		return
	}
	if f.historyIdx < 0 || f.historyIdx >= len(f.history) {
		f.historyIdx = len(f.history) - 1
	}
	if f.history[f.historyIdx] == dir {
		return
	}
	f.history = append(f.history[:f.historyIdx+1], dir)
	if len(f.history) > maxFileHistory {
		drop := len(f.history) - maxFileHistory
		f.history = append([]string(nil), f.history[drop:]...)
	}
	f.historyIdx = len(f.history) - 1
}

// rewriteHistory updates visited paths under from to to, or removes them when
// to is "", collapsing any adjacent duplicates that result.
func (f *fileState) rewriteHistory(from, to string) {
	if len(f.history) == 0 || from == "" {
		return
	}
	cur := f.historyIdx
	out := make([]string, 0, len(f.history))
	newCur := -1
	for i, p := range f.history {
		np := p
		if within(p, from) {
			if to == "" {
				if i == cur && len(out) > 0 {
					newCur = len(out) - 1
				}
				continue
			}
			np = to + strings.TrimPrefix(p, from)
		}
		if len(out) > 0 && out[len(out)-1] == np {
			if i == cur {
				newCur = len(out) - 1
			}
			continue
		}
		if i == cur {
			newCur = len(out)
		}
		out = append(out, np)
	}
	f.history = out
	if len(out) == 0 {
		f.historyIdx = -1
	} else if newCur >= 0 {
		f.historyIdx = newCur
	} else {
		f.historyIdx = min(max(cur, 0), len(out)-1)
	}
	f.historyPending = false
}

// chosenNames are the names of the rows chosen in the table, in the
// order it shows them.
func (f *fileState) chosenNames() []string {
	var names []string
	for _, e := range f.rows() {
		if f.chosen.Has(e.Name) {
			names = append(names, e.Name)
		}
	}
	return names
}

// openDir lists dir in the table and makes it the current directory.
func (a *App) openDir(s *Session, dir string) { a.listDir(s, dir, false) }

// listDir is openDir; quiet leaves the panel as it was, with no error,
// when dir can't be read, as when it follows the shell into a folder
// SFTP can't open.
func (a *App) listDir(s *Session, dir string, quiet bool) {
	a.listDirMode(s, dir, quiet, false)
}

// listDirMode is listDir; fallbackHome retries the SFTP client's working
// directory when dir cannot be read (for example after switching from sudo
// mode out of /root back to a normal user).
func (a *App) listDirMode(s *Session, dir string, quiet, fallbackHome bool) {
	a.listDirNav(s, dir, quiet, fallbackHome, -1)
}

// goBack opens the previous directory in s's file navigation history.
func (a *App) goBack(s *Session) bool {
	if s == nil || s.sftp == nil {
		return false
	}
	idx := s.files.navBaseIdx()
	if idx <= 0 {
		return false
	}
	target := idx - 1
	a.listDirNav(s, s.files.history[target], false, false, target)
	return true
}

// goForward opens the next directory in s's file navigation history.
func (a *App) goForward(s *Session) bool {
	if s == nil || s.sftp == nil {
		return false
	}
	idx := s.files.navBaseIdx()
	if idx < 0 || idx >= len(s.files.history)-1 {
		return false
	}
	target := idx + 1
	a.listDirNav(s, s.files.history[target], false, false, target)
	return true
}

func (a *App) listDirNav(s *Session, dir string, quiet, fallbackHome bool, historyTarget int) {
	if s.sftp == nil {
		return
	}
	dir = path.Clean(dir)
	f := &s.files
	f.listSeq++
	seq := f.listSeq
	f.loading = true
	if historyTarget >= 0 {
		f.historyPending = true
		f.pendingHistoryIdx = historyTarget
	} else {
		f.historyPending = false
	}
	if !quiet {
		f.err = nil
		f.pathEdit = dir
	}
	sc := s.sftp
	go func() {
		entries, err := remotefs.ReadDir(sc, dir)
		home := ""
		if err != nil {
			home, _ = sc.Getwd()
		}
		a.post(func() {
			if sc != s.sftp || seq != f.listSeq {
				return
			}
			f.loading = false
			f.historyPending = false
			if err != nil {
				if (fallbackHome || (s.Host != nil && s.Host.LastDir == dir)) && home != "" && home != dir {
					if s.Host != nil && s.Host.LastDir == dir {
						s.Host.LastDir = home
						if a.saveHosts != nil {
							a.saveHosts(a.hosts)
						}
					}
					a.openDir(s, home)
					return
				}
				if !quiet {
					f.err = &dirError{dir, err}
					f.pathEdit = f.cwd
					f.reveal = nil
				}
				return
			}
			f.err = nil
			selectedName, previousRow := f.cursorName(), f.row
			if dir != f.cwd {
				f.chosen.Clear()
				f.closeSearch()
				selectedName, previousRow = "", -1
				f.reveal = nil
				f.table.ScrollTo(0, ui.Start)
			}
			f.cwd, f.pathEdit, f.entries = dir, dir, entries
			if historyTarget >= 0 && historyTarget < len(f.history) && f.history[historyTarget] == dir {
				f.historyIdx = historyTarget
			} else {
				f.recordHistory(dir)
			}
			if f.sort.Column == "" {
				f.sort = a.fileSort()
			}
			f.sortEntries()
			f.deriveRows(selectedName)
			if f.row < 0 && f.search.filter == "" {
				f.row = min(previousRow, len(f.shown)-1)
			}
			f.subdirs[dir] = dirNames(dir, f.entries)
			if s.Host != nil && s.Host.LastDir != dir {
				s.Host.LastDir = dir
				if a.saveHosts != nil {
					a.saveHosts(a.hosts)
				}
			}
			if len(f.reveal) > 0 {
				first := -1
				var matched []string
				for i, e := range f.shown {
					if slices.Contains(f.reveal, e.Name) {
						if first < 0 {
							first = i
						}
						matched = append(matched, e.Name)
					}
				}
				if first < 0 {
					for i, e := range f.shown {
						if slices.ContainsFunc(f.reveal, func(name string) bool { return strings.EqualFold(e.Name, name) }) {
							if first < 0 {
								first = i
							}
							matched = append(matched, e.Name)
						}
					}
				}
				if first >= 0 {
					f.chosen.Clear()
					for _, name := range matched {
						f.chosen.Add(name)
					}
					f.row = first
					f.table.ScrollIntoView(first)
				}
				f.reveal = nil
			}
			// Open the tree down to the directory.
			for p := dir; ; p = path.Dir(p) {
				f.tree.Open.Add(p)
				if p == "/" || p == "." || path.Dir(p) == p {
					break
				}
			}
			for p := path.Dir(dir); p != "/" && p != "." && path.Dir(p) != p && f.subdirs[p] == nil; p = path.Dir(p) {
				a.loadSubdirs(s, p)
			}
			if dir != "/" && f.subdirs["/"] == nil {
				a.loadSubdirs(s, "/")
			}
		})
	}()
}

// refreshIfShowing lists dir again when the session shows it, revealing any
// given entry names once the refreshed listing arrives.
func (a *App) refreshIfShowing(s *Session, dir string, reveal ...string) {
	dir = path.Clean(dir)
	if s.files.cwd == dir {
		for _, name := range reveal {
			if name != "" && !slices.Contains(s.files.reveal, name) {
				s.files.reveal = append(s.files.reveal, name)
			}
		}
		a.openDir(s, dir)
	}
	delete(s.files.subdirs, dir)
}

// loadSubdirs reads the directories in dir, for the tree.
func (a *App) loadSubdirs(s *Session, dir string) {
	f := &s.files
	if s.sftp == nil || f.treeBusy[dir] {
		return
	}
	f.treeBusy[dir] = true
	sc := s.sftp
	go func() {
		entries, err := remotefs.ReadDir(sc, dir)
		a.post(func() {
			if sc != s.sftp {
				return
			}
			delete(f.treeBusy, dir)
			if err != nil {
				f.subdirs[dir] = []string{}
				return
			}
			f.subdirs[dir] = dirNames(dir, entries)
		})
	}()
}

func dirNames(dir string, entries []remotefs.Entry) []string {
	names := []string{}
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, path.Join(dir, e.Name))
		}
	}
	return names
}

func entryKind(e remotefs.Entry) string {
	switch {
	case e.IsDir():
		return locales.KindFolder()
	case e.Broken:
		return locales.KindBrokenLink()
	case e.Link:
		return locales.KindLink()
	}
	if ext := path.Ext(e.Name); len(ext) > 1 && len(ext) <= 8 && strings.Trim(ext[1:], "0123456789") != "" {
		return locales.KindExtFile(strings.ToUpper(ext[1:]))
	}
	return locales.KindFile()
}

func fileColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.ColName(), MinWidth: 160, Sortable: true},
		{ID: "modified", Title: locales.ColModified(), Width: 140, Sortable: true},
		{ID: "size", Title: locales.ColSize(), Width: 90, Align: ui.End, Sortable: true},
		{ID: "type", Title: locales.ColType(), Width: 90, Sortable: true},
		{ID: "perms", Title: locales.ColPermissions(), Width: 100, Sortable: true},
		{ID: "owner", Title: locales.ColOwner(), Width: 96, Sortable: true},
	}
}

// sortEntries sorts f.entries according to f.sort. Directories always appear
// before regular files.
func (f *fileState) sortEntries() {
	if f.sort.Column == "" {
		f.sort = ui.SortOrder{Column: "name"}
	}
	by := f.sort
	slices.SortStableFunc(f.entries, func(x, y remotefs.Entry) int {
		if x.IsDir() != y.IsDir() {
			if x.IsDir() {
				return -1
			}
			return 1
		}
		var r int
		switch by.Column {
		case "name":
			r = cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
			if r == 0 {
				r = cmp.Compare(x.Name, y.Name)
			}
		case "size":
			r = cmp.Compare(x.Size, y.Size)
		case "type":
			r = cmp.Compare(strings.ToLower(entryKind(x)), strings.ToLower(entryKind(y)))
		case "modified":
			r = cmp.Compare(x.ModTime.UnixNano(), y.ModTime.UnixNano())
		case "perms":
			r = cmp.Compare(x.Mode.Perm(), y.Mode.Perm())
		case "owner":
			r = cmp.Compare(x.UID, y.UID)
			if r == 0 {
				r = cmp.Compare(x.GID, y.GID)
			}
		}
		if by.Descending {
			r = -r
		}
		if r == 0 {
			r = cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
			if r == 0 {
				r = cmp.Compare(x.Name, y.Name)
			}
		}
		return r
	})
	f.sortedBy = f.sort
}

// fileSort returns the last chosen file sort order from settings.
func (a *App) fileSort() ui.SortOrder {
	col := a.settings.FileSortColumn
	if col == "" {
		col = "name"
	}
	return ui.SortOrder{
		Column:     col,
		Descending: a.settings.FileSortDescending,
	}
}

// sortFiles sorts the session's file entries and preserves the row index
// of the chosen entry. It also saves the sort order in settings.
func (a *App) sortFiles(s *Session) {
	f := &s.files
	selectedName := f.cursorName()
	f.sortEntries()
	f.deriveRows(selectedName)
	if a.settings.FileSortColumn != f.sort.Column || a.settings.FileSortDescending != f.sort.Descending {
		a.settings.FileSortColumn = f.sort.Column
		a.settings.FileSortDescending = f.sort.Descending
		if a.saveSettings != nil {
			a.saveSettings(a.settings)
		}
	}
}

// sortMenu builds the sort submenu in the context menu or toolbar button.
func (a *App) sortMenu(m *ui.Menu, s *Session) {
	f := &s.files
	if f.sort.Column == "" {
		f.sort = a.fileSort()
	}
	for _, col := range fileColumns() {
		c := col
		if m.Item(c.Title).Radio(f.sort.Column == c.ID).Chosen() {
			if f.sort.Column == c.ID {
				f.sort.Descending = !f.sort.Descending
			} else {
				f.sort = ui.SortOrder{Column: c.ID}
			}
			a.sortFiles(s)
		}
	}
	m.Separator()
	if m.Item(locales.SortAscending()).Radio(!f.sort.Descending).Chosen() {
		f.sort.Descending = false
		a.sortFiles(s)
	}
	if m.Item(locales.SortDescending()).Radio(f.sort.Descending).Chosen() {
		f.sort.Descending = true
		a.sortFiles(s)
	}
}

// filePanel browses the active session's server over SFTP.
func (a *App) filePanel(c *ui.Context) {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable(c)
		return
	}
	f := &s.files
	pasteKey := ui.Ctrl
	if runtime.GOOS == "darwin" {
		pasteKey = ui.Super
	}
	panel := ui.Column(c.Key(s.ID)).Grow(1)
	panel.Children(func() {
		ui.Row(c).Padding(4, 8).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(colors.line).Children(func() {
			a.sftpModeButton(c, s)
			if ui.TextInput(c, &f.pathEdit).Grow(filePathGrow).MinWidth(80).Submitted() {
				a.openDir(s, f.pathEdit)
			}
			a.fileSearchField(c, s)
			ui.Row(c).Gap(1).Children(func() {
				openBtn := widgets.IconButton(c, "folder-open-star", locales.OpenDirectory()+" (Ctrl+O)")
				openBtn.ContextMenu(func(m *ui.Menu) { a.bookmarksMenu(m, s) })
				if openBtn.Clicked() {
					a.openOpenDirDialog(s)
				}
				arrowBtn := widgets.IconButton(c, "chevron-down", locales.Bookmarks()).Width(16)
				arrowBtn.Menu(func(m *ui.Menu) { a.bookmarksMenu(m, s) })
			})
			if widgets.IconButton(c, "arrow-up", locales.ParentFolder()).Clicked() && f.cwd != "" {
				a.openDir(s, path.Dir(f.cwd))
			}
			if widgets.IconButtonBusy(c, "refresh-cw", locales.Refresh()+" (F5)", f.loading || s.sftpSwitching).Clicked() && f.cwd != "" {
				a.openDir(s, f.cwd)
			}
			if widgets.IconButton(c, "house", locales.HomeFolder()).Clicked() && s.sftp != nil {
				if home, err := s.sftp.Getwd(); err == nil {
					a.openDir(s, home)
				}
			}
			widgets.IconButton(c, "arrow-down-up", locales.SortBy()).Menu(func(m *ui.Menu) { a.sortMenu(m, s) })
			a.followButton(c, s)
			ui.Box(c).Size(1, 16).Background(colors.line).Margin(0, 4)
			// Their context menus also have the archive transfers.
			uploadMenu := func(m *ui.Menu) { a.uploadMenuItems(m, s, f.cwd) }
			if widgets.IconButton(c, "upload", locales.UploadFiles()).ContextMenu(uploadMenu).Clicked() {
				a.pickAndUpload(s, f.cwd, false)
			}
			if widgets.IconButton(c, "folder-up", locales.UploadFolder()).ContextMenu(uploadMenu).Clicked() {
				a.pickAndUpload(s, f.cwd, true)
			}
			names := f.chosenNames()
			dl := widgets.IconButton(c, "download", locales.Download())
			dl.ContextMenu(func(m *ui.Menu) { a.downloadMenuItems(m, s, f.chosenNames()) })
			if len(names) == 0 {
				dl.Opacity(0.4)
			}
			if dl.Clicked() && len(names) > 0 {
				a.download(s, names, "")
			}
			ui.Box(c).Size(1, 16).Background(colors.line).Margin(0, 4)
			a.downloadsButton(c)
		})
		if f.err != nil {
			ui.Text(c, fileErrorText(f.err)).TextColor(theme.Danger).Padding(4, 10)
		}
		split := ui.Split(c, &a.treeWidth, func() { a.dirTree(c, s) }, func() { a.fileTable(c, s) }).SplitReset(defaultTreeWidth).Grow(1)
		a.splitMoved(c, split, &a.treeWidth, treeLimits)
	})
	if panel.Shortcut(pasteKey, ui.KeyV) && f.cwd != "" {
		a.pasteFiles(c, s, f.cwd)
	}
	if panel.Shortcut(ui.Ctrl, ui.KeyO) {
		a.openOpenDirDialog(s)
	}
	if panel.Shortcut(ui.Ctrl, ui.KeyB) && f.cwd != "" {
		a.addBookmark(s, f.cwd)
	}
	if panel.Shortcut(0, ui.KeyF5) && !c.ShortcutRepeated() && f.cwd != "" {
		a.openDir(s, f.cwd)
	}
	// Mouse side buttons (Back/Forward) navigate history when the file panel
	// has focus, or when the pointer hovers over it even if focus is still in
	// the terminal above.
	hovered := panel.Hovered()
	navBack := panel.Shortcut(0, ui.KeyBack)
	navFwd := panel.Shortcut(0, ui.KeyForward)
	if hovered {
		navBack = c.Shortcut(0, ui.KeyBack) || navBack
		navFwd = c.Shortcut(0, ui.KeyForward) || navFwd
	}
	if navBack && !c.ShortcutRepeated() {
		a.goBack(s)
	}
	if navFwd && !c.ShortcutRepeated() {
		a.goForward(s)
	}
}

// dropZone makes e take files dropped from the system's file manager, to
// upload them into dir, and outlines it while they are over it.
func (a *App) dropZone(e ui.Element, s *Session, dir string) {
	if files := e.DroppedFiles(); len(files) > 0 && dir != "" {
		a.upload(s, files, dir)
	}
	if e.FileDragOver() && dir != "" {
		e.Border(2, theme.Accent).Background(theme.Accent.Alpha(0.06))
	}
}

func (a *App) dirTree(c *ui.Context, s *Session) {
	f := &s.files
	f.tree.List.Selected = &f.treeRow
	tree := ui.Outline(c, &f.tree, []string{"/"}, func(dir string) []string {
		subs, loaded := f.subdirs[dir]
		if !loaded {
			if f.tree.Open.Has(dir) {
				a.loadSubdirs(s, dir)
			}
			return []string{}
		}
		if len(subs) == 0 {
			return nil
		}
		return subs
	}, func(dir string) {
		row := ui.Row(c).Gap(5).Grow(1).Radius(4)
		a.dropZone(row, s, dir)
		menu := func(m *ui.Menu) { a.treeMenu(c, m, s, dir) }
		if a.settings.SFTPQuickDelete {
			row.PopoverMenu(menu)
		} else {
			row.ContextMenu(menu)
		}
		row.Children(func() {
			name := path.Base(dir)
			// "/" is a folder like any other, not a workspace's root,
			// which themes give an icon of its own.
			a.fileIcon(c, name, true, f.tree.Open.Has(dir), false)
			t := ui.Text(c, name).SingleLine()
			if dir == f.cwd {
				t.Bold()
			}
		})
	}).Fill()
	if tree.Changed() {
		if dir := f.tree.Item(f.treeRow); dir != "" && dir != f.cwd {
			a.openDir(s, dir)
		}
	}
	pasteKey := ui.Ctrl
	if runtime.GOOS == "darwin" {
		pasteKey = ui.Super
	}
	if f.tree.List.Shortcut(c, pasteKey, ui.KeyV) {
		targetDir := f.cwd
		if dir := f.tree.Item(f.treeRow); dir != "" {
			targetDir = dir
		}
		a.pasteFiles(c, s, targetDir)
	}
	if f.tree.List.Shortcut(c, 0, ui.KeyF5) && !c.ShortcutRepeated() {
		if dir := f.tree.Item(f.treeRow); dir != "" && dir != f.cwd {
			a.loadSubdirs(s, dir)
		}
		if f.cwd != "" {
			a.openDir(s, f.cwd)
		}
	}
	if f.tree.List.Shortcut(c, 0, ui.KeyBack) && !c.ShortcutRepeated() {
		a.goBack(s)
	}
	if f.tree.List.Shortcut(c, 0, ui.KeyForward) && !c.ShortcutRepeated() {
		a.goForward(s)
	}
}

func (a *App) fileTable(c *ui.Context, s *Session) {
	pasteKey := ui.Ctrl
	if runtime.GOOS == "darwin" {
		pasteKey = ui.Super
	}
	f := &s.files
	if f.sort.Column == "" {
		f.sort = a.fileSort()
	}
	if f.sort != f.sortedBy {
		a.sortFiles(s)
	}
	entries := f.rows()
	f.table.Selected = &f.row
	f.table.Sort = &f.sort
	f.table.Selection = &f.chosen
	f.table.KeepOffset = true
	f.table.Key = func(i int) any { return entries[i].Name }
	f.table.Label = func(i int) string { return entries[i].Name }
	zone := ui.Column(c).Fill()
	a.dropZone(zone, s, f.cwd)
	over := zone.FileDragOver() && f.cwd != ""
	zone.Children(func() {
		t := ui.Table(c, &f.table, fileColumns(), len(entries), func(row, col int) {
			e := entries[row]
			switch col {
			case 0:
				// A chosen row keeps the table's text color, which shows on
				// the accent.
				chosen := f.chosen.Has(e.Name)
				ui.Row(c).Gap(6).Children(func() {
					a.entryIcon(c, e)
					name := ui.Text(c, e.Name).SingleLine()
					if e.Broken && !chosen {
						name.TextColor(theme.Danger)
					}
					if e.Target != "" {
						// As ls -l shows it; cut before the name.
						target := ui.Text(c, "→ "+e.Target).SingleLine().Shrink(1).MinWidth(0)
						if !chosen {
							target.TextColor(theme.TextMuted)
						}
					}
				})
			case 1:
				ui.Text(c, e.ModTime.Format("2006/01/02 15:04")).SingleLine()
			case 2:
				// A broken link has no file to measure.
				if !e.IsDir() && !e.Broken {
					ui.Text(c, formatSize(e.Size))
				}
			case 3:
				ui.Text(c, entryKind(e)).SingleLine()
			case 4:
				ui.Text(c, e.Mode.Perm().String()).Font("monospace")
			case 5:
				ui.Text(c, fmt.Sprintf("%d/%d", e.UID, e.GID))
			}
		}).Grow(1)
		if f.focusTable && f.table.Focus(c) {
			f.focusTable = false
		}
		if len(entries) == 0 && len(f.entries) > 0 {
			// The search hides every row: say so, under the header.
			widgets.Muted(c, locales.NoMatchingFiles()).Attach(ui.AnchorTop, ui.AnchorTop).Top(40)
		}
		// A double click or Enter opens a folder, or a file in the editor.
		if t.Submitted() && f.row >= 0 && f.row < len(entries) {
			if e := entries[f.row]; e.IsDir() {
				a.openDir(s, path.Join(f.cwd, e.Name))
			} else if editable(e) {
				a.openRemoteFile(s, path.Join(f.cwd, e.Name))
			}
		}
		// F2 renames the row chosen; Delete, or Cmd+Backspace as in
		// Finder, deletes those chosen.
		rename := f.table.Shortcut(c, 0, ui.KeyF2)
		del := f.table.Shortcut(c, 0, ui.KeyDelete)
		del = f.table.Shortcut(c, ui.Cmd, ui.KeyBackspace) || del
		if f.table.Shortcut(c, pasteKey, ui.KeyV) && f.cwd != "" {
			a.pasteFiles(c, s, f.cwd)
		}
		if f.table.Shortcut(c, ui.Ctrl, ui.KeyO) {
			a.openOpenDirDialog(s)
		}
		if f.table.Shortcut(c, ui.Ctrl, ui.KeyB) && f.cwd != "" {
			a.addBookmark(s, f.cwd)
		}
		if f.table.Shortcut(c, 0, ui.KeyF5) && !c.ShortcutRepeated() && f.cwd != "" {
			a.openDir(s, f.cwd)
		}
		if f.table.Shortcut(c, 0, ui.KeyBack) && !c.ShortcutRepeated() {
			a.goBack(s)
		}
		if f.table.Shortcut(c, 0, ui.KeyForward) && !c.ShortcutRepeated() {
			a.goForward(s)
		}
		for i := 1; i <= 9; i++ {
			key := ui.Key(int(ui.Key1) + i - 1)
			if f.table.Shortcut(c, ui.Ctrl, key) {
				sc := fmt.Sprintf("Ctrl+%d", i)
				if bm := a.findBookmarkByShortcut(s, sc); bm != nil {
					a.openDir(s, bm.Path)
					break
				}
			}
		}
		if e, ok := f.entry(f.chosenNames()); ok && rename {
			a.askRename(s, path.Join(f.cwd, e.Name), e.IsDir())
		}
		if del && f.chosen.Len() > 0 {
			a.deleteChosen(s, false)
		}
		menu := func(m *ui.Menu) {
			names := f.chosenNames()
			if e, ok := f.entry(names); ok && editable(e) {
				if m.Item(locales.Edit()).Chosen() {
					a.openRemoteFile(s, path.Join(f.cwd, e.Name))
				}
				m.Separator()
			}
			a.downloadMenuItems(m, s, names)
			m.Separator()
			a.uploadMenuItems(m, s, f.cwd)
			if m.Item(locales.Paste()).Shortcut(pasteKey, ui.KeyV).Disabled(f.cwd == "").Chosen() {
				a.pasteFiles(c, s, f.cwd)
			}
			m.Separator()
			if m.Item(locales.NewFolder()).Chosen() {
				a.askNew(s, f.cwd, opMkdir)
			}
			if m.Item(locales.NewFile()).Chosen() {
				a.askNew(s, f.cwd, opCreate)
			}
			m.Separator()
			targetBookmarkDir := f.cwd
			if len(names) == 1 {
				if e, ok := f.entry(names); ok && e.IsDir() {
					targetBookmarkDir = path.Join(f.cwd, e.Name)
				}
			}
			if m.Item(locales.AddPathToBookmarks()).Shortcut(ui.Ctrl, ui.KeyB).Disabled(targetBookmarkDir == "").Chosen() {
				a.addBookmark(s, targetBookmarkDir)
			}
			m.Separator()
			e, one := f.entry(names)
			if m.Item(locales.Rename()).Shortcut(0, ui.KeyF2).Disabled(!one).Chosen() && one {
				a.askRename(s, path.Join(f.cwd, e.Name), e.IsDir())
			}
			canChmod := one && !e.Link
			if m.Item(locales.ChangePermissions()).Disabled(!canChmod).Chosen() && canChmod {
				a.askFilePermissions(s, path.Join(f.cwd, e.Name))
			}
			a.fileDeleteMenu(m, s, len(names) > 0, true, func(quick bool) {
				a.deleteChosen(s, quick)
			})
			m.Separator()
			if m.Item(locales.Refresh()).Shortcut(0, ui.KeyF5).Disabled(f.cwd == "").Chosen() && f.cwd != "" {
				a.openDir(s, f.cwd)
			}
			m.Submenu(locales.SortBy(), func(sm *ui.Menu) { a.sortMenu(sm, s) })
			if len(names) == 1 && m.Item(locales.CopyPath()).Chosen() {
				c.WriteClipboard(path.Join(f.cwd, names[0]))
			}
		}
		if a.settings.SFTPQuickDelete {
			// Use the same style as the tree and show the shortcut on the submenu row.
			t.PopoverMenu(menu)
		} else {
			t.ContextMenu(menu)
		}
		if over {
			ui.Text(c, locales.DropToUpload(f.cwd)).Padding(6, 12).Radius(6).
				Background(theme.Accent).TextColor(theme.AccentText).
				Attach(ui.AnchorBottom, ui.AnchorBottom).Bottom(12)
		}
	})
}
