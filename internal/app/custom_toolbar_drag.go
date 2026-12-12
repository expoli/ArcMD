package app

import (
	"fmt"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const toolbarPreviewInset = 4

type toolbarZone uint8

const (
	toolbarDialogZone toolbarZone = iota + 1
	toolbarCatalogZone
	toolbarPreviewZone
)

// The pointer moves continuously. Only crossing a resting midpoint changes
// the insertion gap, so animated neighbors cannot move the target back.
type toolbarHover struct {
	tool toolbarDrag
	zone toolbarZone
	at   ui.Point
}

type toolbarLanding struct {
	tool toolbarDrag
	gap  int
}

// A divider's identity is independent of its ordinal label. Keep that
// identity when the live slot becomes a saved item, including when one
// divider crosses another. The on-disk format remains a list of item IDs.
type toolbarEntry struct{ id, key string }

func (p *toolbarPicker) nextEntry(id string) toolbarEntry {
	key := id
	if id == prefs.ToolbarSeparator {
		key = fmt.Sprintf("divider-%d", p.dividerSerial+1)
	}
	return toolbarEntry{id, key}
}

func (p *toolbarPicker) syncEntries(items []string) {
	if slices.EqualFunc(p.entries, items, func(e toolbarEntry, id string) bool { return e.id == id }) {
		return
	}
	p.entries = nil
	for _, id := range items {
		p.entries = append(p.entries, p.nextEntry(id))
		if id == prefs.ToolbarSeparator {
			p.dividerSerial++
		}
	}
}

func (p *toolbarPicker) dropTool(d toolbarDrag, gap int) bool {
	items := p.app.activeToolbarItems()
	if !prefs.IsValidToolbarItem(d.id) || gap < -1 || gap > len(items) {
		return false
	}
	p.syncEntries(items)
	next := slices.Clone(p.entries)
	entry := p.nextEntry(d.id)
	if d.from == -1 {
		if gap == -1 || d.id != prefs.ToolbarSeparator && slices.Contains(items, d.id) {
			return false
		}
	} else {
		if d.from < 0 || d.from >= len(items) || items[d.from] != d.id {
			return false
		}
		entry = next[d.from]
		next = slices.Delete(next, d.from, d.from+1)
		if d.from < gap {
			gap--
		}
	}
	if gap >= 0 {
		next = slices.Insert(next, gap, entry)
	}
	if slices.Equal(next, p.entries) {
		return false
	}
	ids := make([]string, len(next))
	for i, e := range next {
		ids[i] = e.id
	}
	// Adjacent dividers are indistinguishable in preferences. Keyboard
	// focus can still move to the next divider without rebuilding the row.
	if slices.Equal(ids, items) {
		return false
	}
	if d.from < 0 && d.id == prefs.ToolbarSeparator {
		p.dividerSerial++
	}
	p.entries = next
	p.app.setToolbarItems(ids)
	return true
}

func (p *toolbarPicker) contentX(at ui.Point) float32 {
	x, _, _ := p.strip.WindowToLocal(at.X, at.Y)
	return x + p.scroll.X() - toolbarPreviewInset
}

func (p *toolbarPicker) gapAt(at ui.Point) int {
	x := p.contentX(at)
	items := p.app.activeToolbarItems()
	for i, id := range items {
		width := toolbarItemWidth(id)
		if x < width/2 {
			return i
		}
		x -= width + toolbarGap
	}
	return len(items)
}

// track keeps native drop hit testing, edge scrolling and Escape cancellation.
// Both release and hover use the unanimated order in preferences.
func (p *toolbarPicker) track(el ui.Element, zone toolbarZone, drop func(toolbarDrag, ui.Point)) {
	el.OnDrop(drop).OnDragMove(func(d toolbarDrag, at ui.Point) {
		p.setHover(toolbarHover{tool: d, zone: zone, at: at})
	}).OnDragOver(func(_ toolbarDrag, in bool) {
		if zone == toolbarCatalogZone {
			el.Repaint()
		}
		if !in && p.hover.Peek().zone == zone {
			p.setHover(toolbarHover{})
		}
	})
}

func (p *toolbarPicker) setHover(next toolbarHover) {
	previous := p.hover.Peek()
	p.hover.Set(next)
	if next.zone != toolbarPreviewZone || previous.zone != toolbarPreviewZone {
		p.body.Repaint()
	}
}

// MyGo copies the drag source under the pointer. A transparent hit area
// lets the picker show one toolbar-sized glyph instead of a second copy
// of the whole catalog tile over the live preview.
func (p *toolbarPicker) dragHandle(el ui.Element, d toolbarDrag) {
	el.Children(func() {
		ui.Box().Key("toolbar-drag-handle").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.ZIndex(1), s.Cursor(s.CursorGrab)).
			Drag(d).OnDragging(func(in bool) {
			if !in && p.hover.Peek().tool == d {
				p.setHover(toolbarHover{})
			}
		})
	})
}

// Resting items have odd orders. The lifted tool can take the even order
// between any two, including the first and last gaps, without remounting them.
func (p *toolbarPicker) arrangeTool(el ui.Element, d toolbarDrag, key string) {
	lifted := func() bool { return p.landing.Get().tool == d }
	match := struct {
		Picker *toolbarPicker
		Tool   string
	}{p, key}
	el.Style(s.Order(func() int {
		if l := p.landing.Get(); l.tool == d {
			return 2 * l.gap
		}
		return 2*d.from + 1
	}), ui.Animate(&ui.Transition{Match: match, Animation: listAnim, Position: true, Pose: true}),
		s.X(func() float32 {
			l := p.landing.Get()
			if l.tool != d {
				return 0
			}
			// The glyph follows the pointer along the rail while its full
			// width is reserved at the insertion position. Blank space past
			// either end keeps it on the first or last slot.
			var left, last float32
			for i, id := range p.app.activeToolbarItems() {
				if i == d.from {
					continue
				}
				stride := toolbarItemWidth(id) + toolbarGap
				if i < l.gap {
					left += stride
				}
				last += stride
			}
			return min(last, max(0, p.contentX(p.hover.Get().at)-toolbarItemWidth(d.id)/2)) - left
		}), s.When(lifted, s.ZIndex(2), s.Radius(8), s.Background(glass(ui.Current().Theme())),
			ui.Animate(&ui.Transition{Match: match, Animation: ui.Animation{Duration: -1}, Position: true, Pose: true})))
	// Returning a tool to the catalog previews its removal as well.
	el.Hidden(func() bool { h := p.hover.Get(); return h.zone == toolbarCatalogZone && h.tool == d && d.from >= 0 })
}

// Outside the strip a compact glyph follows the pointer. Inside it the
// actual tool at the proposed position is the only drag feedback needed.
func (p *toolbarPicker) drawLiftedTool(paint *ui.Painter, r ui.Rect, t *ui.Theme) {
	h := p.hover.Peek()
	if h.tool.id == "" || h.zone == toolbarPreviewZone {
		return
	}
	x, y, ok := p.body.WindowToLocal(h.at.X, h.at.Y)
	if !ok {
		return
	}
	box := ui.Rect{X: r.X + x - toolbarButtonWidth/2, Y: r.Y + y - toolbarButtonWidth/2, W: toolbarButtonWidth, H: toolbarButtonWidth}
	paint.Shadow(box, 8, 0, 2, 5, 0, t.Text.Alpha(.12))
	paint.Fill(box, glass(t), 8)
	if h.tool.id == prefs.ToolbarSeparator {
		paint.Fill(ui.Rect{X: box.Center().X, Y: box.Center().Y - 7, W: 1, H: 14}, t.Text.Alpha(.32), 0)
	} else {
		paint.Icon(toolbarItemByID[h.tool.id].icon, ui.Rect{X: box.Center().X - 8, Y: box.Center().Y - 8, W: 16, H: 16}, t.Text.Alpha(.72))
	}
}
