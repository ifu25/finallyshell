package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The start page is what a new tab shows, as FinalShell's "New tab": the
// hosts connected to last, to connect to again with a click, and under
// them the other hosts, the last added first, so that a host just added
// is there before it has ever connected.
//
// A new tab is a Session without a Host. It is a row of the session list
// as any session is, so it is selected, cycled with Ctrl+Tab, dragged and
// closed the same way; connecting from its page gives it the host, and
// the same row becomes the session. With no row selected, as once the
// last one is closed, the terminal area shows the page too, and
// connecting there opens a tab.

// startState is what a start page keeps: its search and the row chosen.
type startState struct {
	query string
	row   int // in the rows listed, a host's, -1 for none
	list  ui.ListState
}

// recentLimit is how many hosts the start page lists as recent; those
// connected to before them are among the other hosts.
const recentLimit = 30

// isNewTab tells whether s is a new tab, with no host yet: a local
// terminal has none either, and is no new tab.
func (s *Session) isNewTab() bool { return s.Host == nil && !s.local }

// NewTab adds a new tab at the end of the session list and selects it,
// as the "+" button does; the app starts with one.
func (a *App) NewTab() {
	// Closed rather than connecting, the zero status: quitting ends nothing.
	s := newSession(nil)
	s.status = statusClosed
	a.sessions = append(a.sessions, s)
	a.active = len(a.sessions) - 1
}

// selectedNewTab is the selected row when it is a new tab, else nil.
func (a *App) selectedNewTab() *Session {
	if s := a.current(); s != nil && s.isNewTab() && !s.isPanelTab() {
		return s
	}
	return nil
}

// fillTab turns the new tab into h's session, connecting it with the
// password or passphrase, and selects it.
func (a *App) fillTab(tab *Session, h *config.Host, secret string) {
	tab.Host = h
	tab.files.sort = a.fileSort()
	tab.files.sortedBy = tab.files.sort
	a.active = slices.Index(a.sessions, tab)
	a.connect(tab, secret)
}

// startNewConnection opens the connection editor for a new host.
func (a *App) startNewConnection() { a.newConnection() }

// clearRecents empties the recent list, keeping the hosts.
func (a *App) clearRecents() {
	a.hosts.ClearRecents()
	a.saveHosts(a.hosts)
	a.redraw()
}

// quickHosts are the hosts the start page lists, while searching those
// that match: first the recent ones, the last connected first, then the
// other hosts that are not deleted, the last added first, and after them
// those saved before the time a host is added was kept, in the order
// they are kept. recent is how many of them are recent.
func quickHosts(store *config.Store, query string) (hosts []*config.Host, recent int) {
	words := strings.Fields(strings.ToLower(query))
	recents := store.Recent(recentLimit)
	others := slices.DeleteFunc(store.Live(), func(h *config.Host) bool { return slices.Contains(recents, h) })
	// A zero time is the earliest: those hosts go last, in their order.
	slices.SortStableFunc(others, func(a, b *config.Host) int { return b.CreatedAt.Compare(a.CreatedAt) })
	unmatched := func(h *config.Host) bool { return !hostMatches(h, words) }
	recents = slices.DeleteFunc(recents, unmatched)
	others = slices.DeleteFunc(others, unmatched)
	return append(recents, others...), len(recents)
}

// quickHeader is the header of a part of the quick connect list, and its
// key there.
type quickHeader int

const (
	headerRecent quickHeader = iota
	headerOther
)

func (h quickHeader) String() string {
	if h == headerRecent {
		return locales.RecentHosts()
	}
	return locales.OtherHosts()
}

// quickRow is a row of the quick connect list: a host, or for none the
// header of the part under it.
type quickRow struct {
	host   *config.Host
	header quickHeader
}

// quickRows are the rows listing hosts, of which the first recent are
// recent: with a header over each part when there are both.
func quickRows(hosts []*config.Host, recent int) []quickRow {
	headers := recent > 0 && recent < len(hosts)
	rows := make([]quickRow, 0, len(hosts)+2)
	for i, h := range hosts {
		switch {
		case headers && i == 0:
			rows = append(rows, quickRow{header: headerRecent})
		case headers && i == recent:
			rows = append(rows, quickRow{header: headerOther})
		}
		rows = append(rows, quickRow{host: h})
	}
	return rows
}

func (a *App) quickSort() ui.SortOrder {
	col := a.settings.QuickSortColumn
	switch col {
	case "name", "host", "user":
	default:
		return ui.SortOrder{}
	}
	return ui.SortOrder{
		Column:     col,
		Descending: a.settings.QuickSortDescending,
	}
}

func (a *App) setQuickSort(s ui.SortOrder) {
	if a.settings.QuickSortColumn == s.Column && a.settings.QuickSortDescending == s.Descending {
		return
	}
	a.settings.QuickSortColumn = s.Column
	a.settings.QuickSortDescending = s.Descending
	if a.saveSettings != nil {
		a.saveSettings(a.settings)
	}
}

func nextQuickSort(cur ui.SortOrder, col string) ui.SortOrder {
	if cur.Column != col {
		return ui.SortOrder{Column: col}
	}
	if !cur.Descending {
		return ui.SortOrder{Column: col, Descending: true}
	}
	return ui.SortOrder{}
}

func sortQuickHosts(hosts []*config.Host, sort ui.SortOrder) {
	if sort.Column == "" {
		return
	}
	slices.SortStableFunc(hosts, func(x, y *config.Host) int {
		var n int
		switch sort.Column {
		case "name":
			n = strings.Compare(strings.ToLower(x.Title()), strings.ToLower(y.Title()))
		case "host":
			n = strings.Compare(strings.ToLower(x.Addr), strings.ToLower(y.Addr))
			if n == 0 {
				n = cmp.Compare(x.PortOr22(), y.PortOr22())
			}
		case "user":
			n = strings.Compare(strings.ToLower(x.User), strings.ToLower(y.User))
		}
		return sortDir(n, sort)
	})
}

func quickRowsFor(store *config.Store, query string, sort ui.SortOrder) []quickRow {
	hosts, recent := quickHosts(store, query)
	if sort.Column == "" {
		return quickRows(hosts, recent)
	}
	sortQuickHosts(hosts, sort)
	return quickRows(hosts, 0)
}

// hostRows are the indexes of the rows of hosts, past the headers.
func hostRows(rows []quickRow) []int {
	var out []int
	for i, r := range rows {
		if r.host != nil {
			out = append(out, i)
		}
	}
	return out
}

// hostMatches tells whether each of the words, in lower case, is in the
// host's name, address, user or notes.
func hostMatches(h *config.Host, words []string) bool {
	text := strings.ToLower(strings.Join([]string{h.Name, h.Target(), h.Notes}, "\n"))
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// startKey keys the start page of a tab, apart from its terminal.
type startKey struct{ id int64 }

// startPage is the page of the new tab tab, or of no tab for nil.
func (a *App) startPage(c *ui.Context, tab *Session) {
	st, key := &a.start, startKey{}
	if tab != nil {
		st, key = &tab.start, startKey{tab.ID}
	}
	ui.Column(c.Key(key)).Fill().Background(theme.Background).Children(func() {
		if len(a.hosts.Live()) == 0 {
			a.startEmpty(c, tab)
			return
		}
		ui.Column(c).Fill().MaxWidth(820).AlignSelf(ui.Center).Padding(24, 28, 16, 28).Gap(12).Children(func() {
			a.quickConnect(c, tab, st)
		})
	})
}

// startEmpty is the page while there are no hosts at all. The connection
// manager's button is there too, as it is where a new user imports the
// hosts of another client. A local terminal opens from it too, in tab.
func (a *App) startEmpty(c *ui.Context, tab *Session) {
	ui.Column(c).Fill().Center().Gap(12).Children(func() {
		ui.Icon(c, icons.Get("server")).FontSize(40).TextColor(theme.TextMuted)
		ui.Text(c, locales.NoHostsTitle()).FontSize(16)
		widgets.Muted(c, locales.NoHostsBody()).TextAlign(ui.Center).MaxWidth(480)
		ui.Column(c).Gap(8).Width(200).Children(func() {
			if ui.PrimaryButton(c, locales.NewConnection()).AutoFocus().Clicked() {
				a.startNewConnection()
			}
			if ui.Button(c, locales.ConnectionManager()).Clicked() {
				a.showManager(false)
			}
			if localButton(c).Clicked() {
				a.openLocal(tab)
			}
		})
	})
}

// localButton is the start page's button that opens a local terminal.
func localButton(c *ui.Context) ui.Element {
	b := ui.Button(c, "").Label(locales.LocalTerminal()).Tooltip(locales.LocalTerminalTip()).Gap(6).Shrink(0)
	b.Children(func() {
		ui.Icon(c, icons.Get("square-terminal")).FontSize(14)
		ui.Text(c, locales.LocalTerminal()).SingleLine()
	})
	return b
}

// quickConnect is the list of hosts to connect to from tab, with its
// search, and the buttons under it: a local terminal opens from it too.
func (a *App) quickConnect(c *ui.Context, tab *Session, st *startState) {
	sort := a.quickSort()
	rows := quickRowsFor(a.hosts, st.query, sort)
	hostAt := hostRows(rows)
	if st.row >= len(rows) {
		st.row = -1
		if len(hostAt) > 0 {
			st.row = hostAt[len(hostAt)-1]
		}
	}
	if st.row >= 0 && rows[st.row].host == nil {
		st.row++ // a header: the host under it
	}
	var connect *config.Host
	var local bool // Local terminal clicked
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.QuickConnect()).FontSize(16).Bold().Grow(1)
		search := ui.SearchField(c, &st.query).Placeholder(locales.SearchHosts()).Label(locales.SearchHosts()).Width(300).AutoFocus()
		if search.Changed() {
			rows = quickRowsFor(a.hosts, st.query, sort)
			hostAt = hostRows(rows)
			st.row = -1
			if st.query != "" && len(hostAt) > 0 {
				st.row = hostAt[0]
			}
		}
		if len(hostAt) == 0 {
			return
		}
		// Up and Down choose a host from the search, past the headers;
		// Enter connects it, or the first.
		at := slices.Index(hostAt, st.row)
		switch {
		case search.Shortcut(0, ui.KeyDown):
			st.row = hostAt[min(at+1, len(hostAt)-1)]
		case search.Shortcut(0, ui.KeyUp):
			st.row = hostAt[max(at-1, 0)]
		}
		if search.Submitted() {
			connect = rows[hostAt[max(slices.Index(hostAt, st.row), 0)]].host
		}
	})
	ui.Column(c).Grow(1).MinHeight(0).Border(1, theme.Border).Radius(6).Clip().Children(func() {
		// The list pads its rows by 4 more.
		if next, changed := a.quickSortHeader(c, sort); changed {
			var selectedHost *config.Host
			if st.row >= 0 && st.row < len(rows) {
				selectedHost = rows[st.row].host
			}
			a.setQuickSort(next)
			sort = next
			rows = quickRowsFor(a.hosts, st.query, sort)
			hostAt = hostRows(rows)
			st.row = -1
			if selectedHost != nil {
				for _, idx := range hostAt {
					if rows[idx].host == selectedHost {
						st.row = idx
						break
					}
				}
			}
		}
		st.list.Selected = &st.row
		st.list.Key = func(i int) any {
			if rows[i].host == nil {
				return rows[i].header
			}
			return rows[i].host.ID
		}
		st.list.Label = func(i int) string {
			if rows[i].host == nil {
				return rows[i].header.String()
			}
			return rows[i].host.Title()
		}
		st.list.Header = func(i int) bool { return rows[i].host == nil }
		list := ui.List(c, &st.list, len(rows), func(i int) {
			h := rows[i].host
			if h == nil {
				ui.Text(c, rows[i].header.String()).FontSize(12).Bold().TextColor(theme.TextMuted).Padding(8, 12, 4, 12).Background(theme.Background)
				return
			}
			color := theme.Text
			if i == st.row {
				color = theme.AccentText
			}
			row := ui.Row(c).Gap(12).Padding(7, 12).Cursor(ui.CursorPointer).AlignItems(ui.Center)
			if row.Clicked() {
				connect = h
			}
			row.Children(func() {
				ui.Row(c).Gap(8).Grow(3).Basis(0).MinWidth(0).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Get("server")).FontSize(14).TextColor(color.Alpha(0.7))
					ui.Text(c, h.Title()).SingleLine().TextColor(color).Grow(1).MinWidth(0)
				})
				addr := h.Addr
				if h.PortOr22() != 22 {
					addr += ":" + strconv.Itoa(h.PortOr22())
				}
				quickHostColumns(c, color, addr, h.User)
			})
		}).Grow(1).Padding(4).Children(func() {
			// Only a search lists nothing: with no hosts, the page is
			// startEmpty.
			if len(rows) == 0 {
				widgets.Muted(c, locales.NoMatchingHosts()).Padding(12, 10)
			}
		})
		if list.Submitted() && st.row >= 0 && st.row < len(rows) && rows[st.row].host != nil {
			connect = rows[st.row].host
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, locales.ClearRecents()).Disabled(len(a.hosts.Recent(1)) == 0).Clicked() {
			a.clearRecents()
		}
		widgets.Muted(c, locales.WelcomeHint(a.shortcutLabel(scManager))).FontSize(12).Grow(1).TextAlign(ui.End)
		local = localButton(c).Clicked()
		if ui.Button(c, locales.ConnectionManager()).Clicked() {
			a.openManager()
		}
	})
	switch {
	case connect != nil:
		a.openSessionIn(tab, connect)
	case local:
		a.openLocal(tab)
	}
}

func (a *App) quickSortHeader(c *ui.Context, sort ui.SortOrder) (ui.SortOrder, bool) {
	cols := []struct {
		id    string
		title string
		grow  float32
	}{
		{"name", locales.HostColName(), 3},
		{"host", locales.HostColHost(), 3},
		{"user", locales.HostColUser(), 2},
	}
	next, changed := sort, false
	ui.Row(c).Gap(12).Padding(6, 16).Background(colors.tableHead).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
		for _, def := range cols {
			col := ui.Row(c).Grow(def.grow).Basis(0).MinWidth(0).Gap(4).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Role(ui.RoleColumnHeader).Label(def.title)
			dir := ui.SortNone
			if sort.Column == def.id {
				if sort.Descending {
					dir = ui.SortDescending
				} else {
					dir = ui.SortAscending
				}
			}
			col.Sort(dir)
			textColor := theme.TextMuted
			if col.Hovered() || sort.Column == def.id {
				textColor = theme.Text
			}
			if col.Clicked() {
				next = nextQuickSort(sort, def.id)
				changed = true
			}
			col.Children(func() {
				ui.Text(c, def.title).SingleLine().TextColor(textColor).Shrink(1).MinWidth(0)
				if sort.Column == def.id {
					icon := "chevron-up"
					if sort.Descending {
						icon = "chevron-down"
					}
					ui.Icon(c, icons.Get(icon)).FontSize(12).TextColor(theme.TextMuted).Shrink(0)
				}
			})
		}
	})
	return next, changed
}

// quickHostColumns lays out the host and user columns of a quick connect row.
func quickHostColumns(c *ui.Context, color ui.Color, host, user string) {
	ui.Text(c, host).SingleLine().TextColor(color).Grow(3).Basis(0).MinWidth(0)
	ui.Text(c, user).SingleLine().TextColor(color).Grow(2).Basis(0).MinWidth(0)
}
