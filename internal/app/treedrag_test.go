package app

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Follow the painted title, including the first lift and the handoff on drop.
// The window's system appearance can be the opposite of the sidebar's space.
func TestSidebarDragFrames(t *testing.T) {
	for _, appearance := range []string{space.AppearanceLight, space.AppearanceDark} {
		t.Run(appearance, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1000, 680)
			tt.SetDark(appearance == space.AppearanceLight)
			sp := a.state.ActiveSpace()
			sp.SetTheme(space.Theme{Colors: []string{"#ef8992"}, Intensity: .85, Appearance: appearance})
			a.state.Favorites = nil
			sp.Pin("Journal", 0)
			const title = "File label"
			const rel = "📝 " + title + ".md"
			if err := os.WriteFile(filepath.Join(sp.Root, rel), []byte("body"), 0o644); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			settle(tt)
			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			// Count glyph pixels against the empty part of the same row. A label
			// can be present in the tree and still paint white on a pale card.
			titleAt := func(stage string) ui.Point {
				t.Helper()
				r := bounds(title)
				img := tt.Image()
				pixel := func(x, y int) style.Color {
					c := img.RGBAAt(x, y)
					return style.RGB(c.R, c.G, c.B)
				}
				bg := pixel(int(r.X)+82, int(r.Center().Y))
				ink := 0
				for y := int(r.Y); y < int(r.Y+r.H); y++ {
					for x := int(r.X); x < int(r.X)+60; x++ {
						if contrastRatio(pixel(x, y), bg) >= 3 {
							ink++
						}
					}
				}
				if ink < 15 {
					t.Fatalf("%s: painted title lost contrast (%d ink pixels)", stage, ink)
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && stage != "" {
					writePNG(t, filepath.Join(dir, "row-"+appearance+"-"+stage+".png"), img)
				}
				return ui.Point{X: r.X, Y: r.Y}
			}
			distance := func(p, q ui.Point) float64 { return math.Hypot(float64(p.X-q.X), float64(p.Y-q.Y)) }
			row, label := bounds("📝 "+title), bounds(title)
			press := ui.Point{X: row.X + 100, Y: row.Y + 9}
			tt.Press(press, 0)
			move := ui.Point{X: press.X + 18, Y: press.Y - 11}
			tt.MoveTo(move)
			if p := titleAt("lift"); distance(p, ui.Point{X: label.X + 18, Y: label.Y - 11}) > 1 {
				t.Fatalf("title jumped when picked up: %v", p)
			}
			if appearance == space.AppearanceLight {
				tt.Advance(dragLiftDur)
				titleAt("held")
			}
			move = ui.Point{X: press.X + 28, Y: bounds("Welcome").Y + 3}
			tt.MoveTo(move)
			at := titleAt("moving")
			if distance(at, ui.Point{X: label.X + move.X - press.X, Y: label.Y + move.Y - press.Y}) > 1 {
				t.Fatalf("floating title lost its grab offset: %v", at)
			}
			lift := a.dragPose.Peek().lift
			tt.Release(move)
			if p := titleAt("release"); distance(at, p) > 1 || a.dragPose.Peek().lift != lift {
				t.Fatalf("discontinuous release: %v (lift %g) to %v (lift %g)", at, lift, p, a.dragPose.Peek().lift)
			}
			var frames []ui.Point
			for range 16 {
				tt.Frame()
				frames = append(frames, titleAt(""))
			}
			end := titleAt("landed")
			row = bounds("📝 " + title)
			if a.dragSettle.active || !row.Contains(end) || distance(at, end) < 10 || distance(frames[1], end) < 1 {
				t.Fatalf("expected a glide from %v into %v, got %v", at, row, frames)
			}
			gap := distance(at, end)
			for _, p := range frames {
				next := distance(p, end)
				if next > gap+0.75 {
					t.Fatalf("title moved away from the destination: %v", frames)
				}
				gap = next
			}
		})
	}
}

func TestSidebarDragHighlightedAndSiblingSlide(t *testing.T) {
	for _, tc := range []struct {
		name        string
		highlighted bool
	}{
		{name: "highlighted", highlighted: true},
		{name: "plain", highlighted: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1000, 680)
			tt.SetDark(true)
			sp := a.state.ActiveSpace()
			sp.SetTheme(space.Theme{Colors: []string{"#ef8992"}, Intensity: .85, Appearance: space.AppearanceLight})
			sp.Pin("Journal", 0)
			a.state.Favorites = nil
			const title = "Drag target"
			const rel = title + ".md"
			if err := os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# Alpha\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sp.Root, rel), []byte("# Target\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			if tc.highlighted {
				a.open(rel)
			} else {
				a.open("Welcome.md")
			}
			settle(tt)

			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			checkCard := func(stage string) {
				t.Helper()
				r := bounds(title)
				img := tt.Image()
				at := func(x, y int) style.Color {
					c := img.RGBAAt(x, y)
					return style.RGB(c.R, c.G, c.B)
				}
				bg := at(int(r.X)+90, int(r.Center().Y))
				ink := 0
				for y := int(r.Y); y < int(r.Y+r.H); y++ {
					for x := int(r.X); x < int(r.X)+70; x++ {
						if contrastRatio(at(x, y), bg) >= 3 {
							ink++
						}
					}
				}
				if ink < 15 {
					t.Fatalf("%s: painted card title lost contrast (%d ink pixels)", stage, ink)
				}
				if stage == "lift" {
					// Sample pure sidebar chrome right below the lifted card's row.
					chrome := at(int(r.X)+90, int(r.Y+r.H)+12)
					dr := int(bg.R) - int(chrome.R)
					dg := int(bg.G) - int(chrome.G)
					db := int(bg.B) - int(chrome.B)
					if dr*dr+dg*dg+db*db < 150 {
						t.Fatalf("lift card fill is nearly transparent (card=%v, chrome=%v)", bg, chrome)
					}
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && stage != "" {
					writePNG(t, filepath.Join(dir, "drag-"+tc.name+"-"+stage+".png"), img)
				}
			}

			alphaBefore := bounds("Alpha")
			row := bounds(title)
			press := ui.Point{X: row.X + 70, Y: row.Y + row.H/2}
			tt.Press(press, 0)
			// Move > dragStart vertically while staying close so lift starts at ~0.
			tt.MoveTo(ui.Point{X: press.X, Y: press.Y - 6})
			if !a.dragGrab.active || a.dragGrab.rel != rel {
				t.Fatalf("expected active drag for %s, got %+v", rel, a.dragGrab)
			}
			checkCard("lift")

			// Drag across Alpha.md's top edge so Alpha slides down smoothly rather than snapping.
			tt.MoveTo(ui.Point{X: press.X, Y: alphaBefore.Y + 2})
			tt.Advance(64 * time.Millisecond)
			tt.Frame()
			alphaMid := bounds("Alpha")
			targetY := alphaBefore.Y + a.sidebarRowHeight() + rowGap
			if alphaMid.Y <= alphaBefore.Y+0.5 || alphaMid.Y >= targetY-0.5 {
				t.Fatalf("expected sibling Alpha to glide smoothly between %.1f and %.1f, got %.1f", alphaBefore.Y, targetY, alphaMid.Y)
			}
			tt.Advance(listAnim.Duration)
			tt.Frame()
			alphaDone := bounds("Alpha")
			if math.Abs(float64(alphaDone.Y-targetY)) > 1 {
				t.Fatalf("expected sibling Alpha at %.1f after settle, got %.1f", targetY, alphaDone.Y)
			}
			checkCard("moving")

			// Drag pointer out into the right document pane; card must keep following.
			outside := ui.Point{X: 520, Y: alphaBefore.Y + 20}
			tt.MoveTo(outside)
			if math.Abs(float64(a.dragGrab.x+a.dragGrab.grabX-outside.X)) > 1 || math.Abs(float64(a.dragGrab.y+a.dragGrab.grabY-outside.Y)) > 1 {
				t.Fatalf("card stalled outside sidebar: grab=(%g,%g) offset=(%g,%g) pointer=%v", a.dragGrab.x, a.dragGrab.y, a.dragGrab.grabX, a.dragGrab.grabY, outside)
			}

			// Return over Alpha's top and release.
			dropPt := ui.Point{X: press.X, Y: alphaBefore.Y + 2}
			tt.MoveTo(dropPt)
			tt.Release(dropPt)
			checkCard("release")

			tt.Advance(dragSettleDur + 30*time.Millisecond)
			tt.Frame()
			if a.dragSettle.active {
				t.Fatal("dragSettle did not finish")
			}
			checkCard("landed")
		})
	}
}

// rootNames is the active space's root as the sidebar shows it.
func rootNames(a *App) []string {
	var out []string
	for _, n := range a.tree {
		out = append(out, n.Name)
	}
	return out
}

// dragTo presses the list's row of from, starts dragging it, then moves
// over the row of to at the fraction f of its height, where it is once the
// drag opened the pinned section's placeholder, runs over there, and lets
// go.
func dragTo(a *App, tt *ui.Tester, from, to string, f float32, over func()) {
	row := func(rel string) ui.Rect {
		for _, r := range a.rows {
			if r.rel == rel {
				return r.r
			}
		}
		panic("no row " + rel)
	}
	s := row(from)
	x0, y0 := s.X+20, s.Y+s.H/2
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0, Y: y0 + 6})
	tt.Frame()
	tt.Advance(time.Second) // the rows make room for the placeholder
	tt.Frame()
	tt.Frame()
	g := row(to)
	x1, y1 := g.X+20, g.Y+g.H*f
	for i := 1; i <= 6; i++ {
		k := float32(i) / 6
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*k, Y: y0 + 6 + (y1-y0-6)*k})
		tt.Frame()
	}
	g = row(to)
	x1, y1 = g.X+20, g.Y+g.H*f
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	tt.Frame()
	if over != nil {
		over()
	}
	tt.Release(ui.Point{X: x1, Y: y1})
	tt.Frame()
}

// The row dragged over the top of another lifts onto its floating card while
// a dashed slot opens before that row, and letting go glides it into place.
func TestListReorder(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.state.Favorites = nil
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	a.refreshTree()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if got := rootNames(a); !slices.Equal(got, []string{"Journal", "Alpha.md", "Welcome.md"}) {
		t.Fatalf("before: %v", got)
	}
	dragTo(a, tt, "Welcome.md", "Alpha.md", 0.2, func() {
		d := a.listDrop
		if d == nil || d.kind != dropInsert || d.parent != "" || d.index != 1 {
			t.Fatalf("drop = %+v", d)
		}
		if !a.dragGrab.active || a.dragGrab.rel != "Welcome.md" {
			t.Fatalf("floating drag card not active: %+v", a.dragGrab)
		}
		var slot *rowFrame
		for i := range a.rows {
			if a.rows[i].slot {
				slot = &a.rows[i]
			}
		}
		if slot == nil || slot.parent != "" || slot.index != 1 || slot.slotSelf {
			t.Fatalf("slot = %+v", slot)
		}
	})
	if got := rootNames(a); !slices.Equal(got, []string{"Journal", "Welcome.md", "Alpha.md"}) {
		t.Fatalf("after: %v", got)
	}
	if a.listDrop != nil {
		t.Fatal("the drop state stayed")
	}
	if !a.dragSettle.active || a.dragSettle.rel != "Welcome.md" {
		t.Fatalf("release did not start settle glide: %+v", a.dragSettle)
	}
	tt.Advance(dragSettleDur + 20*time.Millisecond)
	tt.Frame()
	if a.dragSettle.active {
		t.Fatal("settle glide did not finish")
	}
	// The order is the space's, saved.
	st, err := a.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Spaces[0].Order[""]; !slices.Equal(got, []string{"Journal", "Welcome.md", "Alpha.md"}) {
		t.Fatalf("saved order %v", got)
	}
}

func TestReorderedFolderShowsTitleAfterLanding(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.state.Favorites = nil
	const folder = "📚 Archive"
	if err := os.Mkdir(filepath.Join(sp.Root, folder), 0o755); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	settle(tt)

	dragTo(a, tt, folder, "Welcome.md", 0.8, nil)
	if got := rootNames(a); !slices.Equal(got, []string{"Journal", "Welcome.md", folder}) {
		t.Fatalf("folder did not move after Welcome: %v", got)
	}
	tt.Advance(dragSettleDur + time.Second/60)
	tt.Frame()
	// The row's accessible label includes the emoji. Only the visible
	// title uses the short name after the floating card has gone.
	title, ok := tt.Find("Archive")
	if !ok || a.dragSettle.active || !rowRect(a, folder).Contains(title.Center()) {
		t.Fatalf("landed row does not show the folder title: %v", title)
	}
}

// Over the middle of a folder the folder takes the row, saying so; a closed
// folder held over opens.
func TestListIntoFolder(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.open("Journal/Ideas.md")
	a.state.Favorites = []space.Favorite{{Space: sp.ID, Path: "Journal/Ideas.md"}}
	sp.SetExpanded("Journal", false)
	tt.Frame()
	tt.Advance(time.Second) // the rows slide up
	tt.Frame()
	dragTo(a, tt, "Welcome.md", "Journal", 0.5, func() {
		d := a.listDrop
		if d == nil || d.kind != dropInto || d.parent != "Journal" {
			t.Fatalf("drop = %+v", d)
		}
		if !tt.HasText("移到文件夹") {
			t.Error("no badge")
		}
		tt.Advance(springDelay + time.Millisecond)
		tt.Frame()
		if !sp.IsExpanded("Journal") {
			t.Error("the folder held over did not open")
		}
	})
	if _, err := os.Stat(filepath.Join(sp.Root, "Journal", "Welcome.md")); err != nil {
		t.Fatalf("not moved: %v", err)
	}
	if a.state.IsFavorite(sp.ID, "Journal/Welcome.md") {
		t.Fatalf("pins changed: %v", a.state.Favorites)
	}
}

// Dropping a row next to itself, or a folder into itself, changes nothing.
func TestListDropNoop(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	tt.Frame()
	before := rootNames(a)
	dragTo(a, tt, "Journal", "Journal/Ideas.md", 0.5, func() {
		if a.listDrop != nil {
			t.Errorf("a folder into itself: %+v", a.listDrop)
		}
	})
	if got := rootNames(a); !slices.Equal(got, before) {
		t.Fatalf("changed to %v", got)
	}
}

// Clicking the sidebar "+ 新建" row below the divider opens the creation modal
// and creates a document while arming the creation pulse for the new row.
func TestNewDocSlidesButton(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	if _, ok := tt.Find("快速新建"); ok {
		t.Fatal("unexpected quick-new button in space header")
	}
	beforeCount := len(a.docs)
	if err := tt.Click("新建"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.newModal.open {
		t.Fatal("expected newModal open after clicking 新建")
	}
	if err := tt.Click("新建文档"); err != nil {
		t.Fatal(err)
	}
	if a.newDocPulse.IsZero() {
		t.Fatal("newDocPulse was not armed on creation")
	}
	for range 20 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if len(a.docs) != beforeCount+1 {
		t.Fatalf("expected %d docs after creation, got %d", beforeCount+1, len(a.docs))
	}
}

// Resting the pointer between sidebar root items must NOT pop open an inline
// "+ 新建文档" slot, and the sidebar's single "新建" row remains available.
func TestSidebarSeamHoverDoesNotOpenInlineNewDoc(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	sp.SetExpanded("Journal", false)
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	a.refreshTree()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	var alpha ui.Rect
	for _, r := range a.rows {
		if r.rel == "Alpha.md" {
			alpha = r.r
		}
	}
	tt.MoveTo(ui.Point{X: alpha.X + 40, Y: alpha.Y + alpha.H + float32(rowGap)/2})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("在此处新建文档"); ok {
		t.Fatal("unexpected inline new-doc slot opened on seam hover")
	}
	if _, ok := tt.Find("快速新建"); ok {
		t.Fatal("unexpected quick-new button in space header")
	}
	if _, ok := tt.Find("新建"); !ok {
		t.Fatal("sidebar 新建 row missing")
	}
}

// Dragging across multiple siblings slides the dashed slot monotonically
// without oscillation, Escape cancels back to the original place with a settle
// glide, and ReduceMotion skips spatial settle.
func TestListDragLiveSlotAndEscapeCancel(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	sp.SetExpanded("Journal", false)
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	os.WriteFile(filepath.Join(sp.Root, "Beta.md"), []byte("# B\n"), 0o644)
	a.refreshTree()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	want := []string{"Journal", "Alpha.md", "Beta.md", "Welcome.md"}
	if got := rootNames(a); !slices.Equal(got, want) {
		t.Fatalf("before: %v", got)
	}
	var start ui.Rect
	for _, r := range a.rows {
		if r.rel == "Welcome.md" {
			start = r.r
		}
	}
	x0, y0 := start.X+30, start.Y+start.H/2
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0, Y: y0 - 6})
	tt.Advance(240 * time.Millisecond)
	tt.Frame()
	var curY, goalY float32
	for _, r := range a.rows {
		if r.slot {
			curY = r.r.Y + r.r.H/2
		}
		if r.rel == "Alpha.md" {
			goalY = r.r.Y + r.r.H*0.25
		}
	}
	prevIdx := 3
	for i := 1; i <= 12; i++ {
		k := float32(i) / 12
		tt.MoveTo(ui.Point{X: x0, Y: curY + (goalY-curY)*k})
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		for _, r := range a.rows {
			if r.slot {
				if r.index > prevIdx {
					t.Fatalf("slot oscillated backward from %d to %d on step %d", prevIdx, r.index, i)
				}
				prevIdx = r.index
			}
		}
	}
	// Hold steady while the transition runs to make sure the slot stays locked at index 1.
	for range 8 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if a.slot.index != 1 || !a.slot.active {
			t.Fatalf("slot drifted while holding pointer still: %+v", a.slot)
		}
	}
	// Escape cancels the drag, keeps original order, and starts settle glide.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := rootNames(a); !slices.Equal(got, want) {
		t.Fatalf("after Escape: %v", got)
	}
	if !a.dragSettle.active || a.dragSettle.rel != "Welcome.md" {
		t.Fatalf("Escape did not start settle back: %+v", a.dragSettle)
	}
	tt.Advance(dragSettleDur + 20*time.Millisecond)
	tt.Frame()
	if a.dragSettle.active {
		t.Fatal("Escape settle did not finish")
	}

	// With ReduceMotion on, dropping finishes immediately with no spatial settle.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	dragTo(a, tt, "Welcome.md", "Alpha.md", 0.2, nil)
	if a.dragSettle.active {
		t.Fatal("ReduceMotion should skip spatial settle")
	}
}

// TestDragSnapshot renders a row dragged between rows, settling into its slot,
// over a folder, over the favorites, and the empty favorites card, for review.
func TestDragSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the drags")
	hold := func(name string, setup func(a *App), from, to string, f float32) {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(900, 560)
			sp := a.state.ActiveSpace()
			os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
			os.WriteFile(filepath.Join(sp.Root, "Roadmap.md"), []byte("# R\n"), 0o644)
			a.state.ToggleFavorite(sp.ID, "Roadmap.md")
			if setup != nil {
				setup(a)
			}
			a.refreshTree()
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			if from == "" {
				writePNG(t, filepath.Join(dir, name+".png"), tt.Image())
				return
			}
			var s ui.Rect
			for _, r := range a.rows {
				if r.rel == from {
					s = r.r
				}
			}
			x0, y0 := s.X+30, s.Y+s.H/2
			tt.Press(ui.Point{X: x0, Y: y0}, 0)
			tt.MoveTo(ui.Point{X: x0, Y: y0 - 6})
			tt.Advance(260 * time.Millisecond)
			tt.Frame()
			var g ui.Rect
			for _, r := range a.rows {
				if r.rel == to {
					g = r.r
				}
			}
			if to == "favorites" {
				b, _ := tt.Find("收藏")
				g = ui.Rect{X: b.X + 4, Y: b.Y, W: b.W, H: 47}
			}
			x1, y1 := g.X+38, g.Y+g.H*f
			for i := 1; i <= 6; i++ {
				k := float32(i) / 6
				tt.MoveTo(ui.Point{X: x0 + (x1-x0)*k, Y: (y0 - 6) + (y1-(y0-6))*k})
				tt.Frame()
			}
			tt.Advance(260 * time.Millisecond)
			tt.Frame()
			writePNG(t, filepath.Join(dir, name+".png"), tt.Image())
			tt.Release(ui.Point{X: x1, Y: y1})
		})
	}
	hold("drag-between", func(a *App) { a.state.Favorites = nil; a.state.ActiveSpace().SetExpanded("Journal", false) }, "Welcome.md", "Alpha.md", 0.15)
	hold("drag-into", func(a *App) { a.state.ActiveSpace().SetExpanded("Journal", false) }, "Alpha.md", "Journal", 0.5)
	hold("drag-favorites", nil, "Alpha.md", "favorites", 0.5)
	hold("favorites-empty", func(a *App) { a.state.Favorites = nil }, "", "", 0)
}
