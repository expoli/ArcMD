package app

import (
	"github.com/Ciao1019/ArcMD/internal/uistate"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SetY can be called by a preview, reading-position restore or caret seek.
// Hand off before the next layout so even a click immediately after the seek
// lands on the displayed line. Native wheel offsets only mirror to the bar.
type sourceScrollPosition struct {
	uistate.ScrollPosition
	native *ui.Signal[bool]
}

func (p *sourceScrollPosition) SetY(y float32) {
	if p.native != nil && p.native.Peek() && abs32Doc(y-p.Y()) > 0.5 {
		p.native.Set(false)
	}
	p.ScrollPosition.SetY(y)
}

// A viewport-sized TextArea lays out and paints only the paragraphs on screen.
// The ScrollView around it owns the scrollbar and the saved pixel position.
// Split preview and independent scrollbar seeks can position the full field
// without moving its selection or replacing its native undo/IME session.
type sourceTextViewport struct {
	native       *ui.Signal[bool]
	revealHeight *ui.Signal[float32]
}

func (a *App) bindSourceTextViewport(d *document, field *ui.TextAreaElement, size ui.Reader[ui.Size], lines ui.Reader[ui.TextLines], restoring bool) sourceTextViewport {
	if d.previewScroll.native == nil {
		d.previewScroll.native = ui.NewSignal(!restoring)
	} else {
		d.previewScroll.native.Set(!restoring)
	}
	v := sourceTextViewport{native: d.previewScroll.native, revealHeight: ui.NewSignal(float32(0))}
	windowSize := ui.Current().Size()
	bottomPadding := ui.NewMemo(func() float32 { a.watchModel(); return a.sourcePadBottomFor(d) })
	extent := func() float32 {
		h := lines.Get().Height()
		if h <= 0 {
			h = d.sourceLines.Height()
		}
		return max(size.Get().Height, h+sourcePadTop+bottomPadding.Get())
	}
	field.Style(s.NoShrink(true), s.MinWidth(0), s.Top(0), s.Position(func() s.PositionMode {
		if v.native.Get() {
			return s.Sticky
		}
		return s.Relative
	}), s.Height(func() float32 {
		if v.native.Get() {
			if h := size.Get().Height; h > 0 {
				return h
			}
			return windowSize.Get().Height
		}
		return extent()
	}), s.Padding(sourcePadTop, sourcePadRight, sourcePadBottom, sourcePadLeft), s.PaddingBottom(func() float32 {
		if h := v.revealHeight.Get(); h > 0 {
			return max(0, size.Get().Height-sourcePadTop-h)
		}
		if v.native.Get() {
			return bottomPadding.Get()
		}
		return sourcePadBottom
	}), s.ClipInset(s.Inset{Right: 8})) // the outer viewport paints and handles the scrollbar
	ui.Box().Style(s.NoShrink(true), s.Height(func() float32 {
		if v.native.Get() {
			return max(0, extent()-size.Get().Height)
		}
		return 0
	}))

	// ScrollState publishes after paint. During consecutive wheel events the
	// container can acknowledge the previous field offset a frame later.
	var previousY, mirroredY float32
	ui.Watch(lines.Get, func(l, prev ui.TextLines) {
		if v.native.Peek() && l.ScrollY != prev.ScrollY {
			previousY, mirroredY = mirroredY, l.ScrollY
			if d.sourceSplit && v.revealHeight.Peek() == 0 && !d.sourceClickPending && d.sourceScrollSuppress != sourceScrollCode {
				d.sourceScrollLeader = sourceScrollCode
				d.sourceScrollSuppress = sourceScrollNone
			}
			d.previewScroll.ScrollPosition.SetY(l.ScrollY)
		}
	})
	ui.Watch(func() float32 { return d.previewScroll.Track().Y() }, func(y, old float32) {
		if y == old {
			return
		}
		if v.native.Peek() && abs32Doc(y-mirroredY) > 1.5 && abs32Doc(y-previousY) > 1.5 {
			v.native.Set(false)
		} else if y == 0 && lines.Peek().ScrollY == 0 {
			v.native.Set(true)
		}
	})
	return v
}

// Reveal the caret at its current screen position while handing scrolling back
// to the native field. Its caret reveal aligns to the bottom of its content
// box, so reserve the space below the row for the first paint.
func (v sourceTextViewport) revealAt(d *document, field *ui.TextAreaElement, caret int, rowBottom, scrollY float32) {
	h := rowBottom - scrollY
	if field.Composing() || d.sourceSplit && d.sourceActiveSide == sourceSidePreview || h <= 0 || h > d.sourceViewHeight {
		return
	}
	v.revealHeight.Set(h)
	v.native.Set(true)
	field.SetTextSelection(caret, caret)
}

func (v sourceTextViewport) finishReveal(c *ui.Context) {
	if v.revealHeight.Peek() > 0 {
		c.After(0, func() { v.revealHeight.Set(0) })
	}
}
