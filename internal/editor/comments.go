package editor

import (
	"slices"

	"github.com/Ciao1019/ArcMD/internal/document"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CommentSpan describes a visible comment highlight range inside a single leaf block.
type CommentSpan struct {
	ThreadID string
	BlockID  string
	Start    int // Leaf-local UTF-16 start offset (inclusive)
	End      int // Leaf-local UTF-16 end offset (exclusive)
	Resolved bool
	Active   bool
}

// CommentSelection captures a single-leaf selection snapshot at the moment
// the user triggers comment creation.
type CommentSelection struct {
	BlockID     string
	Start       int // Leaf-local UTF-16 start offset
	End         int // Leaf-local UTF-16 end offset
	GlobalStart int
	GlobalEnd   int
}

// CanCommentSelection reports whether the active selection can be anchored to
// a new comment (non-empty, single-leaf, not mid-IME or cross-cell).
func (e *Editor) CanCommentSelection() bool {
	_, ok := e.CommentSelectionSnapshot()
	return ok
}

// CommentSelectionSnapshot returns a snapshot of the current selection if it is
// valid for creating a single-leaf comment.
func (e *Editor) CommentSelectionSnapshot() (CommentSelection, bool) {
	if e == nil || e.Engine == nil || e.Doc == nil || e.Composing() || e.dragging {
		return CommentSelection{}, false
	}
	if _, _, across := e.cellRange(); across {
		return CommentSelection{}, false
	}
	if len(e.blocks.ids) > 0 {
		return CommentSelection{}, false
	}
	sel := e.Selection().Range
	a, z := min(sel.Start, sel.End), max(sel.Start, sel.End)
	if a >= z {
		return CommentSelection{}, false
	}
	first := e.Engine.LeafAt(a)
	if first.Block == nil || a < first.Start || z > first.End {
		return CommentSelection{}, false
	}
	return CommentSelection{
		BlockID:     first.Block.ID,
		Start:       a - first.Start,
		End:         z - first.Start,
		GlobalStart: a,
		GlobalEnd:   z,
	}, true
}

// TriggerCommentSelection snapshots the current selection and invokes
// Options.OnCommentSelection when valid.
func (e *Editor) TriggerCommentSelection() bool {
	if e.onCommentSelection == nil {
		return false
	}
	snap, ok := e.CommentSelectionSnapshot()
	if !ok {
		return false
	}
	e.onCommentSelection(snap)
	return true
}

// ScrollToComment unfolds any collapsed ancestors hiding blockID, scrolls the
// target range into view, and flashes the block briefly.
func (e *Editor) ScrollToComment(blockID string, start, end int) bool {
	if e == nil || e.Engine == nil || blockID == "" {
		return false
	}
	e.Engine.Reveal(blockID)
	leaf, ok := e.Engine.LeafByID(blockID)
	if !ok {
		return false
	}
	var frac float32
	if total := leaf.End - leaf.Start; total > 0 && start > 0 {
		frac = min(1, max(0, float32(start)/float32(total)))
	}
	e.LocateBlock(blockID, frac, true)
	return true
}

func (e *Editor) commentSpansForBlock(blockID string) []CommentSpan {
	if len(e.comments) == 0 || blockID == "" {
		return nil
	}
	var out []CommentSpan
	for _, c := range e.comments {
		if c.BlockID == blockID && c.End > c.Start {
			out = append(out, c)
		}
	}
	return out
}

func (e *Editor) commentColor(c CommentSpan) mygostyle.Color {
	switch {
	case c.Active:
		return e.page.CommentActive
	case c.Resolved:
		return e.page.CommentResolved
	default:
		return e.page.CommentFill
	}
}

// paintComments renders comment highlight spans beneath find matches and text.
func (e *Editor) paintComments(p *ui.Painter, bounds ui.Rect) {
	if len(e.comments) == 0 {
		return
	}
	for ri := range e.visibleRows(40) {
		r := *e.indexedRow(ri)
		if r.layout == nil || r.rect.Y+r.rect.H < e.Scroll.Y() || r.rect.Y > e.Scroll.Y()+e.viewport+40 {
			continue
		}
		spans := e.commentSpansForBlock(r.leaf.Block.ID)
		if len(spans) == 0 {
			continue
		}
		leafLen := document.Len(r.leaf.Block.Text())
		dx, dy := e.visualOffset(r)
		_, hClipBox, _, _, scrollX, noWrap := e.codeScrollFor(r)
		_, vClipBox, _, _, scrollY, compact := e.codeVScrollFor(r)
		paintSpans := func(sx, sy float32) {
			for _, sp := range spans {
				s0 := max(0, min(sp.Start, leafLen))
				s1 := max(s0, min(sp.End, leafLen))
				if s0 >= s1 {
					continue
				}
				fill := e.commentColor(sp)
				for _, rect := range r.layout.SelectionRects(ui.TextInputRange{Start: s0, End: s1}) {
					rect.X += bounds.X + r.x + dx - sx
					rect.Y += bounds.Y + r.y + dy - sy
					p.Fill(rect, fill, 2.5)
					if !sp.Resolved {
						line := ui.Rect{X: rect.X, Y: rect.Y + rect.H - 1.5, W: rect.W, H: 1.5}
						p.Fill(line, fill.Alpha(0.45), 0)
					}
				}
			}
		}
		if noWrap || compact {
			var clip ui.Rect
			switch {
			case noWrap && compact:
				clip = intersectRect(hClipBox, vClipBox)
			case noWrap:
				clip = hClipBox
			default:
				clip = vClipBox
			}
			clip.X += bounds.X + dx
			clip.Y += bounds.Y + dy
			p.Clip(clip, 0, func() {
				paintSpans(scrollX, scrollY)
			})
		} else {
			paintSpans(0, 0)
		}
	}
}

// commentAtPoint returns the highest-priority visible comment thread ID under
// local editor surface coordinates (x, y), or "" if none.
func (e *Editor) commentAtPoint(x, y float32) string {
	if len(e.comments) == 0 {
		return ""
	}
	var bestID string
	bestPri := -1
	bestLen := 1 << 30
	for ri := range e.visibleRows(40) {
		r := *e.indexedRow(ri)
		if r.layout == nil {
			continue
		}
		spans := e.commentSpansForBlock(r.leaf.Block.ID)
		if len(spans) == 0 {
			continue
		}
		leafLen := document.Len(r.leaf.Block.Text())
		dx, dy := e.visualOffset(r)
		_, _, _, _, scrollX, noWrap := e.codeScrollFor(r)
		_, _, _, _, scrollY, compact := e.codeVScrollFor(r)
		sx, sy := float32(0), float32(0)
		if noWrap {
			sx = scrollX
		}
		if compact {
			sy = scrollY
		}
		for _, sp := range spans {
			s0 := max(0, min(sp.Start, leafLen))
			s1 := max(s0, min(sp.End, leafLen))
			if s0 >= s1 {
				continue
			}
			for _, rect := range r.layout.SelectionRects(ui.TextInputRange{Start: s0, End: s1}) {
				rect.X += r.x + dx - sx
				rect.Y += r.y + dy - sy
				if x >= rect.X && x <= rect.X+rect.W && y >= rect.Y && y <= rect.Y+rect.H {
					pri := 2
					if sp.Active {
						pri = 3
					} else if sp.Resolved {
						pri = 1
					}
					spanLen := s1 - s0
					if pri > bestPri || (pri == bestPri && spanLen < bestLen) {
						bestPri = pri
						bestLen = spanLen
						bestID = sp.ThreadID
					}
				}
			}
		}
	}
	return bestID
}

func sameCommentSpans(a, b []CommentSpan) bool {
	return slices.Equal(a, b)
}
