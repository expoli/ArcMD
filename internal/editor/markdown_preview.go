package editor

import (
	"github.com/Ciao1019/ArcMD/internal/document"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MarkdownPreview draws a non-interactive document in its parent's scroll view.
// A positive height limit clips the laid-out content, not the Markdown source.
func MarkdownPreview(doc *document.Document, options Options, maxHeight float32) ui.Element {
	ed := newReadOnlySection(doc)
	ui.OnCleanup(ed.ClearImages)
	layout := func(width float32) float32 {
		options.Width = width + 2*sectionInsetX
		options.FullWidth = true
		ed.layout(options)
		return ed.previewBottom(maxHeight) - sectionInsetY
	}
	el := ui.Box().Style(s.AlignSelf(s.Stretch), s.MinWidth(0), s.Overflow(s.Clip))
	el.Measure(func(width, _ float32) (float32, float32) {
		height := layout(width)
		if maxHeight > 0 {
			height = min(height, maxHeight)
		}
		return width, height
	})
	el.Draw(func(p *ui.Painter, rect ui.Rect) {
		height := layout(rect.W)
		if height <= 0 || rect.Empty() {
			return
		}
		origin := rect
		rect.X -= sectionInsetX
		rect.W += 2 * sectionInsetX
		draw := func() { ed.PaintPage(p, rect, sectionInsetY, sectionInsetY+height, options.Theme) }
		if height > origin.H {
			// Fit a first line or formula taller than the entire excerpt.
			scale := origin.H / height
			p.Transform(ui.Scaling(scale, scale).Around(origin.X+origin.W/2, origin.Y), draw)
		} else {
			draw()
		}
	})
	return el
}

// A tile can end between lines, including lines that contain inline formulas.
// Keep the first line whole even if it needs scaling; the detail has no limit.
func (e *Editor) previewBottom(height float32) float32 {
	if height <= 0 || e.contentEnd <= sectionInsetY+height {
		return e.contentEnd
	}
	bottom := sectionInsetY + height
	cut := func(top, lineHeight float32, first bool) float32 {
		if top < bottom && top+lineHeight > bottom {
			if first {
				return top + lineHeight
			}
			return top
		}
		return bottom
	}
	for i := range e.rowSpace.between(bottom, bottom) {
		r := e.indexedRow(i)
		if r.math != nil && r.mathHidden {
			return cut(r.rect.Y+r.mathTop, (r.math.Ascent+r.math.Descent)*r.mathScale, i == 0)
		}
		if r.layout != nil {
			for j, ln := range r.layout.Lines() {
				if end := cut(r.y+ln.Rect.Y, ln.Rect.H, i == 0 && j == 0); end != bottom {
					return end
				}
			}
		}
	}
	return bottom
}
