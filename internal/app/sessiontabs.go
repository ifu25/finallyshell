package app

import (
	"slices"

	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// sessionTabMaxWidth is the widest a session tab grows in the top bar
// before truncating its name; overflow tabs scroll horizontally.
const sessionTabMaxWidth = 220

// sessionTabBar is the browser-style horizontal strip of open session
// tabs at the top of the main area, with the Local terminal and New tab
// buttons right after the tabs.
func (a *App) sessionTabBar(c *ui.Context) {
	cur := a.current()
	curChanged := cur != a.lastActiveTab
	a.lastActiveTab = cur

	var closing *Session
	moveFrom, moveTo := -1, -1
	var tabsList ui.Element

	ui.Row(c).Background(colors.sidebar).BorderWidth(0, 0, 1, 0).BorderColor(colors.line).
		PaddingX(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		if len(a.sessions) == 0 {
			widgets.Muted(c, locales.NoSessions()).FontSize(12).Padding(6, 8).Shrink(0)
		} else {
			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Scrollbars(false).
				TrackScroll(&a.sessionTabsScroll).HandleInput(a.sessionTabsWheel).Children(func() {
				tabs := ui.TabsBase(c, &a.active, len(a.sessions))
				tabsList = tabs.List
				tabs.List.Role(ui.RoleList).Label(locales.SessionsTitle(len(a.sessions))).AlignItems(ui.Stretch).Children(func() {
					for i, s := range a.sessions {
						if a.sessionTab(c, tabs, i, s, i == a.active, curChanged, &moveFrom, &moveTo) {
							closing = s
						}
					}
				})
			})
		}
		ui.Row(c).Gap(2).Padding(3, 2, 3, 4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if widgets.IconButton(c, "square-terminal", locales.LocalTerminal()).Clicked() {
				a.openLocal(nil)
			}
			if widgets.IconButton(c, "plus", locales.NewTab()).Clicked() {
				a.NewTab()
			}
		})
		spacer := ui.Spacer(c).AlignSelf(ui.Stretch)
		if spacer.DoubleClicked() {
			a.NewTab()
		}
		if dragged, ok := ui.Drop[*Session](spacer); ok {
			if src := slices.Index(a.sessions, dragged); src >= 0 {
				moveFrom, moveTo = src, len(a.sessions)
			}
		}
	})

	a.renameKey(c, tabsList)
	if moveFrom >= 0 {
		a.moveSessions([]int{moveFrom}, moveTo)
	}
	if closing != nil {
		a.closeSession(closing)
	}
}

// sessionTab is a single tab in the top session tab bar. It reports
// whether the user asked to close it.
func (a *App) sessionTab(c *ui.Context, tabs ui.TabsParts, i int, s *Session, active, curChanged bool, moveFrom, moveTo *int) (closed bool) {
	tabLabel := listLabel(s)
	if s.isNewTab() && !s.isPanelTab() {
		tabLabel = locales.NewTab()
	}
	tab := tabs.Tab(i).Row().Role(ui.RoleListItem).Label(tabLabel).Gap(6).AlignItems(ui.Center).
		Padding(7, 6, 6, 10).MinWidth(0).MaxWidth(sessionTabMaxWidth).
		BorderWidth(0, 1, 0, 0).BorderColor(colors.line)
	if active {
		tab.Background(theme.Background).BorderWidth(2, 1, 0, 0).BorderColor(colors.line).
			Padding(5, 6, 6, 10)
		if curChanged {
			tab.ScrollIntoView()
		}
	} else if tab.Hovered() {
		tab.Background(theme.SurfaceHover)
	}

	hovered := tab.Hovered()
	renaming := a.renaming(s)
	if !s.isPanelTab() && !renaming {
		tab.Drag(s)
	}
	// Middle-clicking a tab closes it on release inside the tab, without
	// activating or dragging it.
	b := tab.Bounds()
	tab.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button == 2 {
				a.midCloseTab = s
				return true
			}
		case ui.InputPointerUp:
			if ev.Button == 2 {
				target := a.midCloseTab
				a.midCloseTab = nil
				if !ev.Canceled && target == s && ev.X >= 0 && ev.Y >= 0 && ev.X < b.W && ev.Y < b.H {
					a.closeSession(s)
				}
				return true
			}
		}
		return false
	})

	var dropSide int // -1 left, +1 right
	if dragged, ok := ui.DragOver[*Session](tab); ok && dragged != s {
		if src := slices.Index(a.sessions, dragged); src >= 0 {
			if src > i {
				dropSide = -1
			} else {
				dropSide = 1
			}
		}
	}
	if dragged, ok := ui.Drop[*Session](tab); ok && dragged != s {
		if src := slices.Index(a.sessions, dragged); src >= 0 {
			*moveFrom, *moveTo = src, i
			if src < i {
				*moveTo = i + 1
			}
		}
	}

	switch {
	case s.isPanelTab():
		tab.Tooltip(panelLabel(s))
		tab.ContextMenu(func(m *ui.Menu) {
			if m.Item(locales.BackToTerminal()).Chosen() {
				a.backToTerminal(s)
			}
			m.Separator()
			if m.Item(locales.Close()).Danger().Chosen() {
				closed = true
			}
		})
	case s.isNewTab():
		tab.ContextMenu(func(m *ui.Menu) {
			if m.Item(locales.Close()).Danger().Chosen() {
				closed = true
			}
		})
	default:
		if !renaming {
			if tip := sessionTabTooltip(s); tip != "" {
				tab.Tooltip(tip)
			}
		}
		if tab.DoubleClicked() && !renaming && s.status != statusConnected && s.status != statusConnecting {
			a.reconnect(s)
		}
		tab.ContextMenu(func(m *ui.Menu) {
			if m.Item(locales.Reconnect()).Chosen() {
				a.reconnect(s)
			}
			if m.Item(locales.DuplicateSession()).Chosen() {
				if s.isLocal() {
					a.openLocal(nil)
				} else {
					a.openSessionIn(nil, s.Host)
				}
			}
			if m.Item(locales.Disconnect()).Disabled(s.status != statusConnected && s.status != statusConnecting).Chosen() {
				a.transfers.cancelSession(s)
				s.stopConnection(true)
				s.status, s.err = statusClosed, nil
			}
			m.Separator()
			a.paneMenu(m, s)
			m.Separator()
			a.renameMenu(m, s)
			m.Separator()
			if m.Item(locales.Close()).Danger().Chosen() {
				closed = true
			}
		})
	}

	tab.Children(func() {
		if active {
			ui.Box(c).Absolute().Top(-2).Left(0).Right(0).Height(2).Background(theme.Accent)
		}
		switch dropSide {
		case -1:
			ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(2).Background(theme.Accent)
		case 1:
			ui.Box(c).Absolute().Top(0).Bottom(0).Right(0).Width(2).Background(theme.Accent)
		}

		switch {
		case s.isPanelTab():
			icon := "app-window"
			if s.panelTab >= 0 && s.panelTab < len(panelTabIcons) {
				icon = panelTabIcons[s.panelTab]
			}
			ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(tabLabelColor(active)).Shrink(0)
			name := ui.Text(c, panelLabel(s)).SingleLine().MinWidth(0).Shrink(1).TextColor(tabLabelColor(active))
			if active {
				name.Bold()
			}
			if tabSessionCloseButton(c, hovered || active, locales.Close()) {
				closed = true
			}
		case s.isNewTab():
			ui.Icon(c, icons.Get("app-window")).FontSize(13).TextColor(theme.TextMuted).Shrink(0)
			name := ui.Text(c, locales.NewTab()).SingleLine().MinWidth(0).Shrink(1).TextColor(tabLabelColor(active))
			if active {
				name.Bold()
			}
			if tabSessionCloseButton(c, hovered || active, locales.CloseSession()) {
				closed = true
			}
		default:
			sessionMark(c, s, active)
			if renaming {
				a.renameField(c, active, tab)
			} else {
				a.sessionName(c, s, active)
			}
			if tabSessionCloseButton(c, hovered || active, locales.CloseSession()) {
				closed = true
			}
		}
	})
	return closed
}

func tabLabelColor(active bool) ui.Color {
	if active {
		return theme.Text
	}
	return theme.TextMuted
}

func sessionTabTooltip(s *Session) string {
	if s.name != "" {
		return renamedTooltip(s)
	}
	if s.isLocal() {
		if title := s.programTitle(); title != "" {
			return title
		}
		if s.status != statusConnected {
			return s.statusText()
		}
		return ""
	}
	tip := s.target()
	if s.status != statusConnected {
		tip += "\n" + s.statusText()
	}
	return tip
}

func tabSessionCloseButton(c *ui.Context, show bool, label string) bool {
	b := ui.Box(c.Key("close")).Size(18, 18).Center().Radius(4).Role(ui.RoleButton).Label(label).Shrink(0)
	if b.Hovered() {
		b.Background(theme.Text.Alpha(0.08))
	}
	if !show && !b.Hovered() {
		b.Invisible()
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("x")).FontSize(12).TextColor(theme.TextMuted)
	})
	return b.Clicked()
}

// sessionTabsWheel scrolls overflowing session tabs sideways with a
// vertical mouse wheel, matching panelTabRow.
func (a *App) sessionTabsWheel(ev ui.InputEvent) bool {
	s := &a.sessionTabsScroll
	if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 || s.MaxX <= 0 || ev.Mods&ui.Ctrl != 0 {
		return false
	}
	s.X = min(max(s.X+ev.DY, 0), s.MaxX)
	return true
}
