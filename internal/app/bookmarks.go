package app

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

type openDirDialog struct {
	open     bool
	sess     *Session
	path     string
	tab      int // 0: site, 1: shared
	selected int
	list     ui.ListState
}

// openOpenDirDialog opens the Open Directory / Bookmarks modal for session s.
func (a *App) openOpenDirDialog(s *Session) {
	if s == nil || s.sftp == nil {
		return
	}
	f := &s.files
	d := &openDirDialog{
		open:     true,
		sess:     s,
		path:     f.cwd,
		tab:      0,
		selected: -1,
	}
	if s.Host == nil {
		d.tab = 1
	}
	a.openDirDlg = d
}

// siteBookmarks returns the host's bookmarks for session s.
func (a *App) siteBookmarks(s *Session) []config.Bookmark {
	if s != nil && s.Host != nil {
		return s.Host.Bookmarks
	}
	return nil
}

// sharedBookmarks returns the global shared bookmarks.
func (a *App) sharedBookmarks() []config.Bookmark {
	return a.settings.GetSharedBookmarks()
}

// allBookmarks returns site bookmarks followed by shared bookmarks.
func (a *App) allBookmarks(s *Session) []config.Bookmark {
	var list []config.Bookmark
	list = append(list, a.siteBookmarks(s)...)
	for _, b := range a.sharedBookmarks() {
		if !slices.ContainsFunc(list, func(x config.Bookmark) bool { return x.Path == b.Path }) {
			list = append(list, b)
		}
	}
	return list
}

// findBookmarkByShortcut finds a bookmark matching the given shortcut string (e.g. "Ctrl+1").
func (a *App) findBookmarkByShortcut(s *Session, sc string) *config.Bookmark {
	for _, b := range a.allBookmarks(s) {
		if strings.EqualFold(b.Shortcut, sc) {
			return &b
		}
	}
	return nil
}

// nextAvailableShortcut finds the first unused shortcut from Ctrl+1 to Ctrl+9.
func nextAvailableShortcut(existing []config.Bookmark) string {
	used := make(map[string]bool)
	for _, b := range existing {
		if b.Shortcut != "" {
			used[strings.ToUpper(b.Shortcut)] = true
		}
	}
	for i := 1; i <= 9; i++ {
		sc := fmt.Sprintf("Ctrl+%d", i)
		if !used[strings.ToUpper(sc)] {
			return sc
		}
	}
	return ""
}

// parseShortcutKey converts a "Ctrl+N" shortcut string into modifiers and Key.
func parseShortcutKey(sc string) (ui.Modifiers, ui.Key, bool) {
	sc = strings.TrimSpace(strings.ToUpper(sc))
	if strings.HasPrefix(sc, "CTRL+") {
		num := strings.TrimPrefix(sc, "CTRL+")
		if len(num) == 1 && num[0] >= '1' && num[0] <= '9' {
			return ui.Ctrl, ui.Key(int(ui.Key1) + int(num[0]-'1')), true
		}
	}
	return 0, 0, false
}

// addBookmark adds dir to the session's site bookmarks or shared bookmarks.
func (a *App) addBookmark(s *Session, dir string) {
	if dir == "" {
		return
	}
	dir = path.Clean(dir)
	if s != nil && s.Host != nil {
		if slices.ContainsFunc(s.Host.Bookmarks, func(b config.Bookmark) bool { return b.Path == dir }) {
			return
		}
		sc := nextAvailableShortcut(s.Host.Bookmarks)
		s.Host.Bookmarks = append(s.Host.Bookmarks, config.Bookmark{Path: dir, Shortcut: sc})
		a.saveHosts(a.hosts)
	} else {
		shared := a.settings.GetSharedBookmarks()
		if slices.ContainsFunc(shared, func(b config.Bookmark) bool { return b.Path == dir }) {
			return
		}
		sc := nextAvailableShortcut(shared)
		shared = append(shared, config.Bookmark{Path: dir, Shortcut: sc})
		a.settings.SetSharedBookmarks(shared)
		a.saveSettings(a.settings)
	}
}

// bookmarksMenu builds the dropdown menu for bookmarked directories.
func (a *App) bookmarksMenu(m *ui.Menu, s *Session) {
	if m.Item(locales.OpenDirectoryOrBookmarks()).Shortcut(ui.Ctrl, ui.KeyO).Chosen() {
		a.openOpenDirDialog(s)
	}
	m.Separator()
	bms := a.allBookmarks(s)
	for _, bm := range bms {
		b := bm
		item := m.Item(b.Path)
		if b.Shortcut != "" {
			if mods, key, ok := parseShortcutKey(b.Shortcut); ok {
				item.Shortcut(mods, key)
			} else {
				item.Trailing(b.Shortcut)
			}
		}
		if item.Chosen() {
			a.openDir(s, b.Path)
		}
	}
	if len(bms) > 0 {
		m.Separator()
	}
	f := &s.files
	targetDir := f.cwd
	if len(f.chosenNames()) == 1 {
		if e, ok := f.entry(f.chosenNames()); ok && e.IsDir() {
			targetDir = path.Join(f.cwd, e.Name)
		}
	}
	if m.Item(locales.AddPathToBookmarks()).Shortcut(ui.Ctrl, ui.KeyB).Disabled(targetDir == "").Chosen() {
		a.addBookmark(s, targetDir)
	}
}

// openDirDialogView renders the modal dialog to open a directory or manage bookmarks.
func (a *App) openDirDialogView(c *ui.Context, d *openDirDialog) {
	s := d.sess
	if s == nil || s.sftp == nil {
		d.open = false
		return
	}

	ui.Column(c).Width(480).Gap(12).Children(func() {
		// Title
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icons.Get("folder")).FontSize(18).TextColor(theme.Accent)
			ui.Text(c, locales.OpenDirTitle()).FontSize(16).Bold()
		})

		// Path input
		var submit bool
		ui.Column(c).Gap(4).Children(func() {
			widgets.Muted(c, locales.OpenDirPathLabel())
			in := ui.TextInput(c, &d.path).AutoFocus()
			submit = in.Submitted()
		})

		// Tabs: 站点书签 / 共享书签
		ui.Row(c).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(colors.line).Children(func() {
			siteTab := ui.Box(c).Padding(6, 14).Radius(4).Role(ui.RoleTab)
			if d.tab == 0 {
				siteTab.Background(theme.Accent.Alpha(0.12)).TextColor(theme.Accent)
			} else {
				siteTab.TextColor(theme.TextMuted)
			}
			if siteTab.Clicked() && s.Host != nil {
				d.tab = 0
				d.selected = -1
			}
			siteTab.Children(func() {
				t := ui.Text(c, locales.SiteBookmarks())
				if d.tab == 0 {
					t.Bold()
				}
			})

			sharedTab := ui.Box(c).Padding(6, 14).Radius(4).Role(ui.RoleTab)
			if d.tab == 1 {
				sharedTab.Background(theme.Accent.Alpha(0.12)).TextColor(theme.Accent)
			} else {
				sharedTab.TextColor(theme.TextMuted)
			}
			if sharedTab.Clicked() {
				d.tab = 1
				d.selected = -1
			}
			sharedTab.Children(func() {
				t := ui.Text(c, locales.SharedBookmarks())
				if d.tab == 1 {
					t.Bold()
				}
			})
		})

		// Bookmarks slice
		var bms *[]config.Bookmark
		isSite := d.tab == 0 && s.Host != nil
		var sharedCopy []config.Bookmark
		if isSite {
			bms = &s.Host.Bookmarks
		} else {
			sharedCopy = a.settings.GetSharedBookmarks()
			bms = &sharedCopy
		}
		items := *bms

		// Bookmarks List + Side action buttons
		ui.Row(c).Gap(10).Grow(1).Children(func() {
			d.list.Selected = &d.selected
			d.list.Key = func(i int) any {
				if i >= 0 && i < len(items) {
					return items[i].Path + "|" + items[i].Shortcut
				}
				return i
			}
			d.list.Label = func(i int) string {
				if i >= 0 && i < len(items) {
					s := items[i].Path
					if items[i].Shortcut != "" {
						s += " (" + items[i].Shortcut + ")"
					}
					return s
				}
				return ""
			}

			box := ui.Column(c).Grow(1).Height(180).Border(1, theme.Border).Radius(4).Background(theme.Surface).Clip()
			box.Children(func() {
				lst := ui.List(c, &d.list, len(items), func(i int) {
					bm := items[i]
					chosen := i == d.selected
					row := ui.Row(c).Padding(4, 8).AlignItems(ui.Center).Gap(6)
					if chosen {
						row.Background(theme.Accent.Alpha(0.16))
					}
					row.Children(func() {
						ui.Icon(c, icons.Get("folder")).FontSize(14).TextColor(theme.TextMuted)
						textCol := theme.Text
						if chosen {
							textCol = theme.AccentText
						}
						ui.Text(c, bm.Path).SingleLine().TextColor(textCol).Grow(1).MinWidth(0)
						if bm.Shortcut != "" {
							widgets.Muted(c, "("+bm.Shortcut+")").FontSize(12).Shrink(0)
						}
					})
				}).Grow(1)
				if lst.Changed() && d.selected >= 0 && d.selected < len(items) {
					d.path = items[d.selected].Path
				}
				if lst.Submitted() && d.selected >= 0 && d.selected < len(items) {
					a.openDir(s, items[d.selected].Path)
					d.open = false
				}
			})

			// Action buttons
			ui.Column(c).Width(92).Gap(6).Children(func() {
				// 添加(A)
				addDisabled := strings.TrimSpace(d.path) == ""
				if ui.Button(c, locales.BookmarkAdd()).Disabled(addDisabled).Clicked() && !addDisabled {
					p := strings.TrimSpace(d.path)
					if !slices.ContainsFunc(*bms, func(b config.Bookmark) bool { return b.Path == p }) {
						sc := nextAvailableShortcut(*bms)
						*bms = append(*bms, config.Bookmark{Path: p, Shortcut: sc})
						d.selected = len(*bms) - 1
						if isSite {
							a.saveHosts(a.hosts)
						} else {
							a.settings.SetSharedBookmarks(*bms)
							a.saveSettings(a.settings)
						}
					}
				}

				// 移除(R)
				hasSel := d.selected >= 0 && d.selected < len(*bms)
				if ui.Button(c, locales.BookmarkRemove()).Disabled(!hasSel).Clicked() && hasSel {
					*bms = slices.Delete(*bms, d.selected, d.selected+1)
					if d.selected >= len(*bms) {
						d.selected = len(*bms) - 1
					}
					if d.selected >= 0 {
						d.path = (*bms)[d.selected].Path
					}
					if isSite {
						a.saveHosts(a.hosts)
					} else {
						a.settings.SetSharedBookmarks(*bms)
						a.saveSettings(a.settings)
					}
				}

				// 快捷方式(S)...
				scBtn := ui.Button(c, locales.BookmarkShortcut()).Disabled(!hasSel)
				scBtn.Menu(func(m *ui.Menu) {
					if d.selected < 0 || d.selected >= len(*bms) {
						return
					}
					cur := (*bms)[d.selected].Shortcut
					if m.Item(locales.ShortcutNone()).Radio(cur == "").Chosen() {
						(*bms)[d.selected].Shortcut = ""
						if isSite {
							a.saveHosts(a.hosts)
						} else {
							a.settings.SetSharedBookmarks(*bms)
							a.saveSettings(a.settings)
						}
					}
					m.Separator()
					for i := 1; i <= 9; i++ {
						scName := fmt.Sprintf("Ctrl+%d", i)
						if m.Item(scName).Radio(strings.EqualFold(cur, scName)).Chosen() {
							for j := range *bms {
								if j != d.selected && strings.EqualFold((*bms)[j].Shortcut, scName) {
									(*bms)[j].Shortcut = ""
								}
							}
							(*bms)[d.selected].Shortcut = scName
							if isSite {
								a.saveHosts(a.hosts)
							} else {
								a.settings.SetSharedBookmarks(*bms)
								a.saveSettings(a.settings)
							}
						}
					}
				})

				ui.Box(c).Height(8)

				// 上移(U)
				canUp := d.selected > 0 && d.selected < len(*bms)
				if ui.Button(c, locales.BookmarkMoveUp()).Disabled(!canUp).Clicked() && canUp {
					(*bms)[d.selected], (*bms)[d.selected-1] = (*bms)[d.selected-1], (*bms)[d.selected]
					d.selected--
					if isSite {
						a.saveHosts(a.hosts)
					} else {
						a.settings.SetSharedBookmarks(*bms)
						a.saveSettings(a.settings)
					}
				}

				// 下移(D)
				canDown := d.selected >= 0 && d.selected < len(*bms)-1
				if ui.Button(c, locales.BookmarkMoveDown()).Disabled(!canDown).Clicked() && canDown {
					(*bms)[d.selected], (*bms)[d.selected+1] = (*bms)[d.selected+1], (*bms)[d.selected]
					d.selected++
					if isSite {
						a.saveHosts(a.hosts)
					} else {
						a.settings.SetSharedBookmarks(*bms)
						a.saveSettings(a.settings)
					}
				}
			})
		})

		// Bottom row: 取消 / 确定
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Cancel()).Clicked() {
				d.open = false
			}
			okDisabled := strings.TrimSpace(d.path) == ""
			if ui.PrimaryButton(c, locales.Ok()).Disabled(okDisabled).Clicked() || (submit && !okDisabled) {
				a.openDir(s, strings.TrimSpace(d.path))
				d.open = false
			}
		})
	})
}
