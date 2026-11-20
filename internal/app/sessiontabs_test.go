package app

import (
	"fmt"
	"slices"
	"testing"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// TestSessionTabBarLayout verifies that session tabs sit horizontally along
// the top of the main area (right of the sidebar, above the terminal and
// bottom panel), with the Connections tree permanently below the server
// monitor in the sidebar.
func TestSessionTabBarLayout(t *testing.T) {
	a, _ := testApp(t)
	demoSession(a, "alpha", "10.0.0.1")
	demoSession(a, "bravo", "10.0.0.2")
	demoSession(a, "charlie", "10.0.0.3")
	a.active = 0
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()

	ab := tabBounds(t, tt, "alpha")
	bb := tabBounds(t, tt, "bravo")
	cb := tabBounds(t, tt, "charlie")
	if ab.Y != bb.Y || bb.Y != cb.Y || ab.Y > 10 {
		t.Fatalf("tabs not aligned along top: alpha=%+v bravo=%+v charlie=%+v", ab, bb, cb)
	}
	if ab.X < a.sideWidth || !(ab.X < bb.X && bb.X < cb.X) {
		t.Fatalf("tabs not left-to-right in main area (sideWidth=%.1f): alpha=%+v bravo=%+v charlie=%+v", a.sideWidth, ab, bb, cb)
	}

	// Local terminal and "+" buttons follow right after the tabs on the same strip.
	loc, ok := tt.AccessByRole(ui.RoleButton, locales.LocalTerminal())
	if !ok {
		t.Fatal("missing Local terminal button in tab bar")
	}
	add, ok := tt.AccessByRole(ui.RoleButton, locales.NewTab())
	if !ok {
		t.Fatal("missing + button in tab bar")
	}
	if loc.Bounds.Y != add.Bounds.Y || loc.Bounds.X < cb.X+cb.W || add.Bounds.X < loc.Bounds.X+loc.Bounds.W {
		t.Fatalf("tab bar buttons misplaced: cb=%+v loc=%+v add=%+v", cb, loc.Bounds, add.Bounds)
	}

	// Connections panel stays in the left sidebar.
	conn, ok := tt.Find(locales.ConnectionsPage())
	if !ok || conn.X >= a.sideWidth {
		t.Fatalf("Connections panel at %+v (sideWidth=%.1f)", conn, a.sideWidth)
	}
}

// TestSessionTabBarDragAndDoubleClick checks horizontal drag reordering of
// tabs (including dropping on empty tab strip space) and double-clicking
// empty space to open a new tab.
func TestSessionTabBarDragAndDoubleClick(t *testing.T) {
	a, _ := testApp(t)
	demoSession(a, "alpha", "10.0.0.1")
	demoSession(a, "bravo", "10.0.0.2")
	demoSession(a, "charlie", "10.0.0.3")
	a.active = 0
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()

	// Drag alpha past bravo horizontally.
	ax, ay := tabCenter(t, tt, "alpha")
	bx, _ := tabCenter(t, tt, "bravo")
	dragTo(tt, ax, ay, bx+14, ay)
	if got, want := rowNames(a), []string{"bravo", "alpha", "charlie"}; !slices.Equal(got, want) {
		t.Fatalf("after drag right: got %q, want %q", got, want)
	}

	// Drag charlie onto empty tab bar space to move it? Drag bravo onto empty space to move to end.
	bx, _ = tabCenter(t, tt, "bravo")
	dragTo(tt, bx, ay, 1180, ay)
	if got, want := rowNames(a), []string{"alpha", "charlie", "bravo"}; !slices.Equal(got, want) {
		t.Fatalf("after drag to spacer: got %q, want %q", got, want)
	}

	// Double-click empty space in the tab bar opens a new tab.
	tt.ClickAt(1180, ay)
	tt.ClickAt(1180, ay)
	tt.Frame()
	if len(a.sessions) != 4 || !a.sessions[3].isNewTab() || a.active != 3 {
		t.Fatalf("double-click empty tab bar: %d sessions, active %d, newTab=%v", len(a.sessions), a.active, a.current().isNewTab())
	}
}

// TestSessionTabBarOverflowScroll verifies horizontal scrolling and wheel
// scrolling when many tabs overflow the tab strip, keeping "+" reachable.
func TestSessionTabBarOverflowScroll(t *testing.T) {
	a, _ := testApp(t)
	for i := range 15 {
		demoSession(a, fmt.Sprintf("host-%02d", i), fmt.Sprintf("10.0.0.%d", i+1))
	}
	a.active = 0
	tt := ui.NewTester(a.View, 1000, 820)
	tt.Frame()

	if a.sessionTabsScroll.MaxX <= 0 {
		t.Fatalf("expected horizontal overflow for 15 tabs, got MaxX=%.1f", a.sessionTabsScroll.MaxX)
	}
	add, ok := tt.AccessByRole(ui.RoleButton, locales.NewTab())
	if !ok || add.Bounds.X+add.Bounds.W > 1000 {
		t.Fatalf("+ button clipped or missing on overflow: ok=%v bounds=%+v", ok, add.Bounds)
	}

	// Vertical wheel over the tab strip scrolls tabs sideways.
	x, y := tabCenter(t, tt, "host-00")
	tt.Wheel(x, y, 0, 120)
	tt.Frame()
	if a.sessionTabsScroll.X <= 0 {
		t.Fatalf("expected horizontal scroll offset > 0 after wheel, got %.1f", a.sessionTabsScroll.X)
	}
}

// TestSessionTabMiddleClickClose verifies that middle-clicking a session tab
// closes it on release inside the tab, without activating an inactive tab, and
// ignores releases outside the tab or canceled presses.
func TestSessionTabMiddleClickClose(t *testing.T) {
	a, _ := testApp(t)
	demoSession(a, "alpha", "10.0.0.1")
	bravo := demoSession(a, "bravo", "10.0.0.2")
	demoSession(a, "charlie", "10.0.0.3")
	a.active = 1 // bravo is active
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()

	// Middle-clicking an inactive tab (alpha) closes it while keeping bravo active.
	ax, ay := tabCenter(t, tt, "alpha")
	tt.Move(ax, ay)
	tt.PressButton(2, ax, ay)
	tt.Frame()
	tt.ReleaseButton(2, ax, ay)
	tt.Frame()
	if got, want := rowNames(a), []string{"bravo", "charlie"}; !slices.Equal(got, want) {
		t.Fatalf("after middle-click alpha: got %q, want %q", got, want)
	}
	if a.current() != bravo {
		t.Fatalf("active session changed to %v, want bravo", a.current())
	}

	// Releasing outside the tab does not close it.
	cx, cy := tabCenter(t, tt, "charlie")
	tt.Move(cx, cy)
	tt.PressButton(2, cx, cy)
	tt.Frame()
	tt.Move(cx, cy+100)
	tt.ReleaseButton(2, cx, cy+100)
	tt.Frame()
	if got, want := rowNames(a), []string{"bravo", "charlie"}; !slices.Equal(got, want) {
		t.Fatalf("after middle-release outside charlie: got %q, want %q", got, want)
	}

	// Canceling the press does not close it.
	tt.Move(cx, cy)
	tt.PressButton(2, cx, cy)
	tt.Frame()
	tt.CancelPress()
	tt.Frame()
	if got, want := rowNames(a), []string{"bravo", "charlie"}; !slices.Equal(got, want) {
		t.Fatalf("after canceled middle-press: got %q, want %q", got, want)
	}

	// Middle-clicking the active tab closes it too.
	bx, by := tabCenter(t, tt, "bravo")
	tt.Move(bx, by)
	tt.PressButton(2, bx, by)
	tt.Frame()
	tt.ReleaseButton(2, bx, by)
	tt.Frame()
	if got, want := rowNames(a), []string{"charlie"}; !slices.Equal(got, want) {
		t.Fatalf("after middle-click bravo: got %q, want %q", got, want)
	}
}
