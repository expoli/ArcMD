package editor

import (
	"iter"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/tex"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Bookmarks mark reading positions in the document. The
// host keeps them (Options.Bookmarks, ToggleBookmark, LabelBookmark); the
// page shows a mark in its right margin beside each, the outline lists them
// below the headings, and RevealBlock scrolls to one and flashes it.

const (
	// bookmarkMark is the size of the mark beside a bookmarked block.
	bookmarkMark = 20
	// flashHold is how long a revealed block stays marked, and flashFade
	// how long the mark then takes to go.
	flashHold = 400 * time.Millisecond
	flashFade = 800 * time.Millisecond
	// FlashHold and FlashFade expose block flash timing for paired views
	// (such as Markdown source split mode) so both panes fade in unison.
	FlashHold = flashHold
	FlashFade = flashFade
	// frontmatterFlashID identifies the YAML frontmatter region in paintFlash.
	frontmatterFlashID = "__frontmatter__"
	// excerptRunes is how much of a block's text an excerpt keeps.
	excerptRunes = 80
)

var (
	iconBookmark       = lucide(`<path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>`)
	iconBookmarkFilled = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="currentColor" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/></svg>`))
)

// bookmarkState is the page's share of the bookmarks: which blocks have
// one, with the reader's label, and the block being revealed.
type bookmarkState struct {
	marks  map[string]string
	toggle func(id string)
	label  func(id, label string)
	// key is the shortcut that toggles a bookmark, for the mark's tooltip.
	key string
	// ghost is the block whose hollow mark the pointer was on last frame.
	ghost string
	// reveal is the block RevealBlock asked for, scrolled to once laid out;
	// quiet skips moving focus/flashing when syncing reading mode scroll;
	// locate keeps already-visible blocks steady and optionally flashes;
	// flash the block lit up since flashAt.
	reveal        string
	quiet         bool
	locate        bool
	locateAnchor  SourceAnchor
	locateFrac    float32
	locateTargetY float32
	locateFlash   bool
	flash         string
	flashAt       time.Time
	// renaming is the outline entry whose label is being typed.
	renaming, name string
	focused        bool
}

// BlockExcerpt is what a block is called where its bookmark is listed: the
// start of its text on one line, or what kind of block it is when it has
// no text, as an image, a table without words or a rule.
func BlockExcerpt(b *document.Block) string {
	var text strings.Builder
	var walk func(*document.Block)
	walk = func(b *document.Block) {
		if t := b.Text(); t != "" {
			if text.Len() > 0 {
				text.WriteByte(' ')
			}
			text.WriteString(t)
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(b)
	s := strings.Join(strings.FieldsFunc(text.String(), unicode.IsSpace), " ")
	if r := []rune(s); len(r) > excerptRunes {
		s = string(r[:excerptRunes]) + "…"
	}
	if s != "" {
		return s
	}
	switch b.Kind {
	case "image":
		clean, _ := ParsePDFURLPage(b.URL)
		if IsBookURL(b.URL) {
			clean, _, _ = ParseBookURLRef(b.URL)
		}
		if name := clean[strings.LastIndex(clean, "/")+1:]; name != "" {
			if IsPDFURL(clean) {
				return "PDF · " + name
			}
			if IsEPUBURL(clean) {
				return "EPUB · " + name
			}
			if IsHTMLURL(clean) {
				return "HTML · " + name
			}
			return i18n.T("图片 · ") + name
		}
		if IsPDFURL(clean) {
			return "PDF"
		}
		if IsEPUBURL(clean) {
			return "EPUB"
		}
		if IsHTMLURL(clean) {
			return "HTML"
		}
		return i18n.T("图片")
	case "table":
		return i18n.T("表格")
	case "columns":
		return i18n.T("分栏")
	case "rule":
		return i18n.T("分隔线")
	case "math":
		return i18n.T("公式")
	case "code":
		return i18n.T("代码块")
	}
	return i18n.T("空白段落")
}

// BookmarkBlocks yields reading positions in document order. A quote shares
// one margin line while its paragraphs and list items keep their own bookmarks.
func BookmarkBlocks(blocks []*document.Block) iter.Seq[*document.Block] {
	return func(yield func(*document.Block) bool) {
		var walk func([]*document.Block) bool
		walk = func(blocks []*document.Block) bool {
			for _, b := range blocks {
				if b.Kind == "blockquote" {
					if !walk(b.Children) {
						return false
					}
				} else if !yield(b) {
					return false
				}
			}
			return true
		}
		walk(blocks)
	}
}

func firstBookmarkLeaf(b *document.Block) *document.Block {
	for len(b.Children) > 0 {
		b = b.Children[0]
	}
	return b
}

func firstBookmarkBlock(b *document.Block) *document.Block {
	for b.Kind == "blockquote" {
		b = b.Children[0]
	}
	return b
}

// BookmarkTarget is the block a bookmark at the caret marks.
func (e *Editor) BookmarkTarget() *document.Block {
	e.sync()
	if len(e.blocks.ids) > 0 {
		if b := e.blockByID(e.blocks.ids[0]); b != nil {
			return firstBookmarkBlock(b)
		}
	}
	leaf := e.Engine.LeafAt(e.Caret)
	owner := e.blockByID(leaf.Owner)
	if owner != nil && owner.Kind == "blockquote" {
		if leaf.Parent == &owner.Children {
			return leaf.Block
		}
		for b := range BookmarkBlocks(owner.Children) {
			if blockContainsID(b, leaf.Block.ID) {
				return b
			}
		}
	}
	return owner
}

// CaretBlock is the index among the top-level blocks of the caret's.
func (e *Editor) CaretBlock() int {
	id := e.Engine.LeafAt(e.Caret).Owner
	for i, b := range e.Doc.Blocks {
		if b.ID == id {
			return i
		}
	}
	return 0
}

// RevealBlock puts the caret at the start of the block, unfolds
// what hides it, scrolls to it and lights it up for a moment.
func (e *Editor) RevealBlock(id string) {
	defer e.invalidate()
	block := e.blockByID(id)
	if block == nil {
		return
	}
	leaf := firstBookmarkLeaf(block)
	e.Engine.Reveal(id)
	e.Engine.FocusBlock(leaf.ID)
	e.sync()
	e.bookmarks.reveal = id
	e.bookmarks.quiet = false
	e.bookmarks.locate = false
	e.bookmarks.locateAnchor = SourceAnchor{}
	e.bookmarks.locateTargetY = -1
	e.bookmarks.locateFlash = false
	e.Focus()
}

// ScrollToBlock places the top-level block near the top of the viewport once
// laid out, without stealing selection or flashing it.
func (e *Editor) ScrollToBlock(id string) {
	defer e.invalidate()
	if id == "" || e.blockByID(id) == nil {
		return
	}
	e.bookmarks.reveal = id
	e.bookmarks.quiet = true
	e.bookmarks.locate = false
	e.bookmarks.locateAnchor = SourceAnchor{}
	e.bookmarks.locateTargetY = -1
	e.bookmarks.locateFlash = false
}

// LocateBlock brings a top-level block into comfortable view when clipped or
// off-screen (without stealing selection or focus), keeping the scroll steady
// when the block is already visible, and optionally flashes it briefly.
func (e *Editor) LocateBlock(id string, relFrac float32, flash bool) {
	e.locateBlockInternal(SourceAnchor{BlockID: id}, relFrac, -1, flash)
}

// LocateBlockAt aligns a top-level block to targetViewportY inside the editor
// viewport once laid out (without stealing selection or focus), and optionally
// flashes it briefly. A negative targetViewportY falls back to LocateBlock.
func (e *Editor) LocateBlockAt(id string, relFrac, targetViewportY float32, flash bool) {
	e.locateBlockInternal(SourceAnchor{BlockID: id}, relFrac, targetViewportY, flash)
}

// LocateAnchorAt aligns anchor (resolving to its exact leaf/caret line such as
// a specific table row, code line, or heading text when available) to
// targetViewportY inside the editor viewport once laid out, without stealing
// selection or focus, and optionally flashes the owning top-level block.
func (e *Editor) LocateAnchorAt(anchor SourceAnchor, relFrac, targetViewportY float32, flash bool) {
	e.locateBlockInternal(anchor, relFrac, targetViewportY, flash)
}

func (e *Editor) locateBlockInternal(anchor SourceAnchor, relFrac, targetViewportY float32, flash bool) {
	defer e.invalidate()
	if anchor.BlockID == "" || e.blockByID(anchor.BlockID) == nil {
		return
	}
	e.bookmarks.reveal = anchor.BlockID
	e.bookmarks.quiet = true
	e.bookmarks.locate = true
	e.bookmarks.locateAnchor = anchor
	e.bookmarks.locateFrac = min(max(relFrac, 0), 1)
	e.bookmarks.locateTargetY = targetViewportY
	e.bookmarks.locateFlash = flash
}

// LocateFrontmatter scrolls to the YAML frontmatter region at the top of the
// page when off-screen and optionally flashes it briefly.
func (e *Editor) LocateFrontmatter(flash bool) {
	defer e.invalidate()
	e.bookmarks.reveal = frontmatterFlashID
	e.bookmarks.quiet = true
	e.bookmarks.locate = true
	e.bookmarks.locateAnchor = SourceAnchor{}
	e.bookmarks.locateFrac = 0
	e.bookmarks.locateTargetY = -1
	e.bookmarks.locateFlash = flash
}

// ScrollMetrics returns the current vertical scroll geometry of the editor.
func (e *Editor) ScrollMetrics() (scrollY, scrollMax, viewport, contentEnd, contentHeight float32) {
	if e == nil {
		return 0, 0, 0, 0, 0
	}
	scrollY = e.Scroll.Y()
	scrollMax = max(0, e.outlineState.scrollMax)
	viewport = e.viewport
	contentEnd = e.contentEnd
	contentHeight = max(e.height, viewport)
	if scrollMax > 0 && viewport > 0 {
		contentHeight = viewport + scrollMax
	}
	return scrollY, scrollMax, viewport, contentEnd, contentHeight
}

// BlockBand returns the laid-out vertical [top, bottom] range of top-level
// block id in document content coordinates. When id is hidden under a folded
// heading or toggle, it resolves to the nearest preceding visible block.
func (e *Editor) BlockBand(id string) (top, bottom float32, ok bool) {
	if e == nil || id == "" {
		return 0, 0, false
	}
	hi, found := e.visibleHandleIndex(id)
	if !found {
		return 0, 0, false
	}
	h := e.indexedHandle(hi)
	bottom = e.contentEnd
	if hi+1 < len(e.handles) {
		bottom = e.indexedHandle(hi + 1).top
	}
	if bottom < h.top {
		bottom = h.top
	}
	return h.top, bottom, true
}

// FrontmatterBand returns the vertical [top, bottom] band of the rendered YAML
// frontmatter card when visible.
func (e *Editor) FrontmatterBand() (top, bottom float32, ok bool) {
	if e == nil || e.Doc == nil || e.Doc.Frontmatter == "" || e.hideFrontmatter {
		return 0, 0, false
	}
	r, ok := e.blockSpan(frontmatterFlashID)
	if !ok {
		return 0, 0, false
	}
	return r.Y, r.Y + r.H, true
}

func (e *Editor) leafContentY(leafID string, utf16Off int) (float32, bool) {
	if e == nil || leafID == "" {
		return 0, false
	}
	if _, hasRow := e.rowIDs[leafID]; !hasRow {
		return 0, false
	}
	leaf, ok := e.Engine.LeafByID(leafID)
	if !ok {
		return 0, false
	}
	pos := min(max(leaf.Start+utf16Off, leaf.Start), leaf.End)
	rect, _, ok := e.BoundsForRange(ui.TextInputRange{Start: pos, End: pos})
	if !ok {
		return 0, false
	}
	return rect.Y, true
}

// AnchorContentY returns the vertical content-space Y of anchor inside the
// rendered editor, resolving to the exact leaf/caret line (such as a specific
// table row, code line, heading text line, or nested block) when available,
// and falling back to the top-level block or frontmatter band.
func (e *Editor) AnchorContentY(anchor SourceAnchor) (float32, bool) {
	if e == nil {
		return 0, false
	}
	if anchor.BlockID == "" {
		top, _, ok := e.FrontmatterBand()
		return top, ok
	}
	if anchor.FromCaret && anchor.LeafID != "" {
		if y, ok := e.leafContentY(anchor.LeafID, anchor.UTF16Off); ok {
			return y, true
		}
	}
	top, _, ok := e.BlockBand(anchor.BlockID)
	return top, ok
}

// BlockAnchorY returns the top of a visible block for scroll synchronization.
// A folded section contributes only its heading. Hidden blocks have no
// position of their own, and resolving each one would rescan the document.
func (e *Editor) BlockAnchorY(id string) (float32, bool) {
	if e == nil || id == "" {
		return 0, false
	}
	hi, visible := e.handleIDs[id]
	if !visible {
		return 0, false
	}
	if b := e.blockByID(id); b != nil && b.Kind == "heading" {
		if ri, ok := e.rowIDs[id]; ok {
			return e.indexedRow(ri).y, true
		}
	}
	return e.indexedHandle(hi).top, true
}

// LeafTopY returns the laid-out content-space vertical top of leafID in O(1)
// without forcing offscreen text shaping, or false when leafID has no visible row.
func (e *Editor) LeafTopY(leafID string) (float32, bool) {
	if e == nil || leafID == "" {
		return 0, false
	}
	if ri, ok := e.rowIDs[leafID]; ok {
		return e.indexedRow(ri).y, true
	}
	return 0, false
}

// SetScrollYImmediate sets the vertical scroll directly to y (clamped to
// [0, scrollMax] once laid out) and cancels any active glide or pending reveal.
func (e *Editor) SetScrollYImmediate(y float32) {
	if e == nil {
		return
	}
	if y < 0 {
		y = 0
	}
	if e.viewport > 0 && y > e.outlineState.scrollMax {
		y = e.outlineState.scrollMax
	}
	e.scrollGlide = scrollGlideState{}
	e.outlineState.jump = outlineJump{}
	e.bookmarks.reveal = ""
	e.bookmarks.locate = false
	e.bookmarks.locateAnchor = SourceAnchor{}
	e.bookmarks.locateTargetY = -1
	if abs32(e.Scroll.Y()-y) <= 0.5 {
		return
	}
	e.Scroll.SetY(y)
	e.updateAfter(0)
}

func (e *Editor) visibleHandleIndex(id string) (int, bool) {
	if hi, ok := e.handleIDs[id]; ok {
		return hi, true
	}
	for i, blk := range e.Doc.Blocks {
		if blk.ID == id {
			for k := i - 1; k >= 0; k-- {
				if prev, has := e.handleIDs[e.Doc.Blocks[k].ID]; has {
					return prev, true
				}
			}
			break
		}
	}
	return 0, false
}

// FlashingBlock returns the ID of the block currently highlighted by a flash
// animation, or "" when no flash is active.
func (e *Editor) FlashingBlock() string {
	return e.bookmarks.flash
}

// SourceAnchor describes the user's current position in the rich editor for
// locating the corresponding line and offset in Markdown source mode.
type SourceAnchor struct {
	BlockID   string
	LeafID    string
	UTF16Off  int
	FromCaret bool
}

// CaretSourceAnchor returns the active block selection or caret position in the
// rich editor without falling back to the viewport top when scrolled away.
func (e *Editor) CaretSourceAnchor() SourceAnchor {
	if len(e.blocks.ids) > 0 {
		id := e.blocks.ids[0]
		if e.blockByID(id) != nil {
			return SourceAnchor{BlockID: id}
		}
	}
	leaf := e.Engine.LeafAt(e.Caret)
	owner := leaf.Owner
	leafID := ""
	if leaf.Block != nil {
		leafID = leaf.Block.ID
	}
	if owner != "" {
		return SourceAnchor{
			BlockID:   owner,
			LeafID:    leafID,
			UTF16Off:  max(0, e.Caret-leaf.Start),
			FromCaret: true,
		}
	}
	if len(e.Doc.Blocks) > 0 {
		return SourceAnchor{BlockID: e.Doc.Blocks[0].ID}
	}
	return SourceAnchor{}
}

// ResolveClickAnchor resolves the most recent primary pointer press in the
// editor (updating *seenSeq when a surface press occurred) to a SourceAnchor,
// including YAML frontmatter and side-margin or handle clicks.
func (e *Editor) ResolveClickAnchor(seenSeq *uint64) SourceAnchor {
	ca := e.CaretSourceAnchor()
	if seenSeq != nil && e.clickSeq != *seenSeq {
		*seenSeq = e.clickSeq
		py := e.clickPoint.Y
		if len(e.handles) > 0 && py < e.indexedHandle(0).top-8 && e.Doc.Frontmatter != "" && !e.hideFrontmatter {
			return SourceAnchor{}
		}
		if hi := sort.Search(len(e.handles), func(i int) bool { return e.indexedHandle(i).top > py+4 }) - 1; hi >= 0 {
			hid := e.indexedHandle(hi).id
			if ca.BlockID == hid {
				return ca
			}
			return SourceAnchor{BlockID: hid}
		}
		return ca
	}
	if e.Doc.Frontmatter != "" && !e.hideFrontmatter && e.Scroll.Y() < 48 && len(e.handles) > 0 && !e.focused {
		return SourceAnchor{}
	}
	return ca
}

// SourceAnchor returns the active reading or editing position in the rich
// editor: the selected block when block selection is in view, the caret's leaf
// and UTF-16 offset when the caret is in view, or else the topmost visible
// top-level block in the viewport.
func (e *Editor) SourceAnchor() SourceAnchor {
	viewY := e.Scroll.Y()
	if e.scrollGlide.active {
		viewY = e.scrollGlide.to
	}
	if e.outlineState.jump.id != "" {
		viewY = e.outlineState.jump.to
	}
	if e.bookmarks.reveal != "" {
		if hi, ok := e.handleIDs[e.bookmarks.reveal]; ok {
			viewY = max(0, e.indexedHandle(hi).top-24)
		}
	}
	inView := func(id string) bool {
		if id == "" {
			return false
		}
		if len(e.handles) == 0 {
			return true
		}
		if e.viewport <= 0 {
			return false
		}
		span, ok := e.blockSpan(id)
		return ok && span.Y+span.H >= viewY-32 && span.Y <= viewY+e.viewport+32
	}
	if len(e.blocks.ids) > 0 {
		id := e.blocks.ids[0]
		if e.blockByID(id) != nil && (len(e.handles) == 0 || viewY == 0 || inView(id)) {
			return SourceAnchor{BlockID: id}
		}
	}
	leaf := e.Engine.LeafAt(e.Caret)
	owner := leaf.Owner
	leafID := ""
	if leaf.Block != nil {
		leafID = leaf.Block.ID
	}
	caretAnchor := SourceAnchor{
		BlockID:   owner,
		LeafID:    leafID,
		UTF16Off:  max(0, e.Caret-leaf.Start),
		FromCaret: owner != "",
	}
	if len(e.handles) == 0 {
		if owner != "" {
			return caretAnchor
		}
		if len(e.Doc.Blocks) > 0 {
			return SourceAnchor{BlockID: e.Doc.Blocks[0].ID}
		}
		return SourceAnchor{}
	}
	if owner != "" && e.Caret > 0 && viewY == 0 {
		return caretAnchor
	}
	if owner != "" && inView(owner) {
		// For tall blocks (such as long code blocks or tables) whose top is
		// scrolled above the viewport, confirm the caret row itself is in view
		// before preferring the caret over the topmost visible block.
		if leafID != "" && e.viewport > 0 {
			if ri, ok := e.rowIDs[leafID]; ok {
				r := e.indexedRow(ri)
				caretY, caretH := r.y, max(r.rect.H, 20)
				if r.layout != nil {
					c := r.layout.Caret(max(0, e.Caret-leaf.Start))
					caretY, caretH = r.y+c.Y, max(c.H, 20)
				}
				if caretY+caretH >= viewY-32 && caretY <= viewY+e.viewport+32 {
					return caretAnchor
				}
				// Caret is scrolled off-screen inside a tall block; fall
				// through to the topmost visible block.
			} else {
				return caretAnchor
			}
		} else {
			return caretAnchor
		}
	}
	for j := range e.handles {
		h := *e.indexedHandle(j)
		bottom := e.contentEnd
		if j+1 < len(e.handles) {
			bottom = e.indexedHandle(j + 1).top
		}
		if bottom >= viewY+16 {
			return SourceAnchor{BlockID: h.id}
		}
	}
	return SourceAnchor{BlockID: e.handles[len(e.handles)-1].id}
}

// ActiveOrTopBlockID returns the top-level block owning the caret when it is
// currently in view, or else the topmost block visible in the viewport.
func (e *Editor) ActiveOrTopBlockID() string {
	return e.SourceAnchor().BlockID
}

// revealPending scrolls to the block RevealBlock asked for, once the page
// is laid out for it.
func (e *Editor) revealPending() {
	c := ui.Current()
	b := &e.bookmarks
	if b.reveal == "" {
		return
	}
	id, quiet, locate, locateAnchor, locateFrac, locateTargetY, locateFlash := b.reveal, b.quiet, b.locate, b.locateAnchor, b.locateFrac, b.locateTargetY, b.locateFlash
	b.reveal, b.quiet, b.locate, b.locateAnchor, b.locateFrac, b.locateTargetY, b.locateFlash = "", false, false, SourceAnchor{}, 0, -1, false
	if id == frontmatterFlashID {
		if e.Scroll.Y() > 24 {
			e.scrollGlide = scrollGlideState{}
			e.outlineState.jump = outlineJump{}
			e.Scroll.SetY(0)
			e.updateAfter(0)
		}
		if locateFlash && e.Doc.Frontmatter != "" && !e.hideFrontmatter {
			b.flash, b.flashAt = frontmatterFlashID, c.Now()
			e.updateAfter(0)
		}
		return
	}
	hi, ok := e.handleIDs[id]
	if !ok && !quiet {
		if r, found := e.blockSpan(id); found {
			e.jumpTo(id, r.Y)
			b.flash, b.flashAt = id, c.Now()
			e.updateAfter(0)
			return
		}
	}
	if !ok && quiet {
		// Hidden under a folded heading or toggle: scroll to the nearest preceding visible block.
		hi, ok = e.visibleHandleIndex(id)
	}
	if ok {
		h := *e.indexedHandle(hi)
		if locate {
			bottom := e.contentEnd
			if hi+1 < len(e.handles) {
				bottom = e.indexedHandle(hi + 1).top
			}
			bh := max(24, bottom-h.top)
			vp := e.viewport
			if locateTargetY >= 0 && vp > 96 {
				targetY := h.top
				if locateAnchor.FromCaret && locateAnchor.LeafID != "" {
					if ay, hasLeaf := e.leafContentY(locateAnchor.LeafID, locateAnchor.UTF16Off); hasLeaf {
						targetY = ay
					}
				} else if bh > 40 && locateFrac > 0 {
					targetY = h.top + locateFrac*max(0, bh-26)
				}
				clampedTarget := min(max(locateTargetY, 0), vp-32)
				want := min(e.outlineState.scrollMax, max(0, targetY-clampedTarget))
				if abs32(e.Scroll.Y()-want) > 1.5 {
					e.scrollGlide = scrollGlideState{}
					e.outlineState.jump = outlineJump{}
					e.Scroll.SetY(want)
					e.updateAfter(0)
				}
			} else if vp <= 96 {
				e.scrollGlide = scrollGlideState{}
				e.outlineState.jump = outlineJump{}
				e.Scroll.SetY(max(0, h.top-48))
				e.updateAfter(0)
			} else if bh <= vp-48 {
				if h.top < e.Scroll.Y()+24 || bottom > e.Scroll.Y()+vp-24 {
					pad := min(120, vp*0.24)
					e.scrollGlide = scrollGlideState{}
					e.outlineState.jump = outlineJump{}
					e.Scroll.SetY(min(e.outlineState.scrollMax, max(0, h.top-pad)))
					e.updateAfter(0)
				}
			} else {
				targetY := h.top + locateFrac*bh
				if targetY < e.Scroll.Y()+32 || targetY > e.Scroll.Y()+vp-48 {
					e.scrollGlide = scrollGlideState{}
					e.outlineState.jump = outlineJump{}
					e.Scroll.SetY(min(e.outlineState.scrollMax, max(0, targetY-vp*0.28)))
					e.updateAfter(0)
				}
			}
			if locateFlash {
				b.flash, b.flashAt = h.id, c.Now()
				e.updateAfter(0)
			}
			return
		}
		if quiet {
			e.scrollGlide = scrollGlideState{}
			e.outlineState.jump = outlineJump{}
			e.Scroll.SetY(max(0, h.top-48))
			e.updateAfter(0)
			return
		}
		e.jumpTo(id, h.top)
		b.flash, b.flashAt = id, c.Now()
		e.updateAfter(0)
		return
	}
}

// blockSpan is the band of the page a top-level block takes, from its top
// to the next block's.
func (e *Editor) blockSpan(id string) (ui.Rect, bool) {
	if id == frontmatterFlashID {
		if e.Doc.Frontmatter == "" || e.hideFrontmatter {
			return ui.Rect{}, false
		}
		bottom := e.contentEnd
		if len(e.handles) > 0 {
			bottom = e.indexedHandle(0).top
		}
		if bottom <= 16 {
			return ui.Rect{}, false
		}
		return ui.Rect{X: e.padding - 8, Y: 12, W: e.bodyWidth() + 16, H: max(28, bottom-20)}, true
	}
	if j, ok := e.handleIDs[id]; ok {
		h := *e.indexedHandle(j)
		bottom := e.contentEnd
		if j+1 < len(e.handles) {
			bottom = e.indexedHandle(j + 1).top
		}
		bx, bw := e.padding, e.bodyWidth()
		if d, ok := e.tableDecoration(id); ok {
			bx = min(bx, d.rect.X)
			bw = max(bw, d.rect.W)
		}
		return ui.Rect{X: bx - 8, Y: h.top - 4, W: bw + 16, H: bottom - h.top}, true
	}
	if b := e.blockByID(id); b != nil {
		if i, ok := e.rowIDs[firstBookmarkLeaf(b).ID]; ok {
			if r := e.indexedRow(i); r.quoteItem != nil && r.quoteItem.ID == id {
				if d, found := e.tableDecoration(id); found {
					return d.rect, true
				}
				return r.rect, true
			}
		}
	}
	return ui.Rect{}, false
}

func (e *Editor) flashBlock(id string) {
	if id == "" {
		return
	}
	e.bookmarks.flash = id
	e.bookmarks.flashAt = time.Time{}
}

// paintFlash lights up the block just revealed, as a find match is lit,
// then lets it fade.
func (e *Editor) paintFlash(p *ui.Painter, bounds ui.Rect) {
	b := &e.bookmarks
	if b.flash == "" {
		return
	}
	if b.flashAt.IsZero() {
		b.flashAt = p.Now()
	}
	since := p.Now().Sub(b.flashAt)
	if since >= flashHold+flashFade {
		b.flash = ""
		return
	}
	r, ok := e.blockSpan(b.flash)
	if !ok {
		return
	}
	k := float32(1)
	if since > flashHold {
		k = 1 - float32(since-flashHold)/float32(flashFade)
	}
	color := e.page.FindMatch
	r.X += bounds.X
	r.Y += bounds.Y + e.ownerVisualDY(b.flash)
	p.Fill(r, color.Alpha(float32(color.A)/255*k*.7), 6)
	p.RepaintNext()
}

type bookmarkButton struct {
	id, label, tip string
	x, y           float32
	marked         bool
}

func (e *Editor) hoveredBookmarkID() string {
	if e.bookmarks.toggle != nil {
		if b := e.blockByID(e.hoverID); b != nil && b.Kind == "blockquote" {
			if i := e.rowSpace.nearest(e.pointer); i >= 0 {
				if r := &e.rows[i]; r.leaf.Owner == b.ID && r.quoteItem != nil {
					return r.quoteItem.ID
				}
			}
			return ""
		}
	}
	return e.hoverID
}

func (e *Editor) visibleBookmarkButtons() []bookmarkButton {
	b := &e.bookmarks
	if b.toggle == nil {
		b.ghost = ""
		return nil
	}
	if len(b.marks) == 0 && e.hoverID == "" && b.ghost == "" {
		return nil
	}

	x := e.width - e.rightPadding + 12
	scrollY := ui.Untrack(func() float32 { return e.Scroll.Y() })
	winTop := scrollY - 1200
	winBottom := scrollY + max(e.viewport, 900) + 64
	hs, he := e.visibleHandleRange(winTop, winBottom)
	hoverID := e.hoveredBookmarkID()
	var buttons []bookmarkButton
	add := func(block *document.Block, handleY, blockTop float32) {
		id := block.ID
		_, marked := b.marks[id]
		// The hollow mark stays while the pointer is on it, though the
		// pointer has left the block for the margin.
		hover := !marked && e.dragID == "" && (id == hoverID || id == b.ghost)
		if !marked && !hover {
			return
		}
		if handleY+bookmarkMark < scrollY-600 || handleY > scrollY+e.viewport+600 {
			return
		}
		top := handleY + 2
		markX := x
		if block.Kind == "table" {
			// A table's handle sits by its column bar; the mark goes by its
			// first row.
			top = blockTop + 32
			if d, ok := e.tableDecoration(id); ok {
				top = d.rect.Y + 10
				markX = max(markX, d.rect.X+d.rect.W+12)
			}
		}
		label, tip := i18n.T("移除书签"), e.bookmarkTip(i18n.T("书签 · 点击移除"))
		if !marked {
			label, tip = i18n.T("添加书签"), e.bookmarkTip(i18n.T("添加书签"))
		}
		buttons = append(buttons, bookmarkButton{id: id, label: label, tip: tip, x: markX, y: top, marked: marked})
	}
	for hi := hs; hi < he; hi++ {
		h := e.indexedHandle(hi)
		block := e.blockByID(h.id)
		if block == nil {
			continue
		}
		if block.Kind != "blockquote" {
			add(block, h.rect.Y, h.top)
			continue
		}
		bottom := scrollY + e.viewport + 600
		if hi+1 < len(e.handles) {
			bottom = min(bottom, e.indexedHandle(hi+1).top)
		}
		for i := range e.rowSpace.between(max(h.top, scrollY-600), bottom) {
			r := e.indexedRow(i)
			if r.leaf.Owner == block.ID && r.quoteItem != nil && r.leaf.Block.ID == firstBookmarkLeaf(r.quoteItem).ID {
				add(r.quoteItem, e.blockHandleY(r.rect.Y, *r), r.rect.Y)
			}
		}
	}
	return buttons
}

// Keep each margin button mounted across layout refreshes so a release in
// a later frame still reaches the button that received the press.
func (e *Editor) bookmarkMarks(layoutUpdate, bookmarkScroll *ui.Signal[uint64]) {
	ui.ForStore(func() []bookmarkButton {
		layoutUpdate.Get()
		bookmarkScroll.Get()
		return e.visibleBookmarkButtons()
	}, func(b bookmarkButton) string { return b.id }, func(button *ui.Store[bookmarkButton]) {
		id := button.Peek().id
		mark := ui.ButtonBase().Key("bookmark-mark:"+id).KeepFocus().
			Label(func() string { return button.Get().label }).Tooltip(func() string { return button.Get().tip }).
			Style(style.Position(style.Absolute), style.Left(func() float32 { return button.Get().x }), style.Top(func() float32 { return button.Get().y }),
				style.Width(bookmarkMark), style.Height(bookmarkMark), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer))
		markHover := hoverSignal(mark)
		mark.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.06))))
		ui.Effect(func() {
			if markHover.Get() {
				e.bookmarks.ghost = id
			} else if e.bookmarks.ghost == id {
				e.bookmarks.ghost = ""
			}
		})
		mark.Children(func() {
			ui.Icon(func() *ui.SVG {
				if button.Get().marked {
					return iconBookmarkFilled
				}
				return iconBookmark
			}).Style(style.FontSize(14), style.TextColor(func() style.Color {
				if markHover.Get() {
					return style.Palette.Accent
				}
				if button.Get().marked {
					return style.Palette.Accent.Alpha(.75)
				}
				return style.Palette.Text.Alpha(.3)
			}))
		})
		mark.OnClick(func() {
			e.bookmarks.toggle(id)
		})
	})
}

// bookmarkTip is a mark's tooltip, with the key that does the same.
func (e *Editor) bookmarkTip(tip string) string {
	if e.bookmarks.key != "" {
		tip += " (" + e.bookmarks.key + ")"
	}
	return tip
}

// bookmarkSection lists the page's bookmarks below the outline's headings,
// in the order of the page: a click goes to one, its × or its menu takes
// it away, and its menu names it.
func (e *Editor) bookmarkSection() {
	c := ui.Current()
	b := &e.bookmarks
	if len(b.marks) == 0 {
		return
	}
	var blocks []*document.Block
	for block := range BookmarkBlocks(e.Doc.Blocks) {
		if _, ok := b.marks[block.ID]; ok {
			blocks = append(blocks, block)
		}
	}
	if len(blocks) == 0 {
		return
	}
	m := e.outlineMetrics()
	t := c.Theme()
	ui.Row().Key("outline-bookmarks").Style(style.Height(m.row), style.Padding(0, 8, 0, 8), style.Margin(12, 0, 0, 0), style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("书签 · ")+itoa(len(blocks))).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(.5)))
	})
	for _, block := range blocks {
		id := block.ID
		title := b.marks[id]
		var formula *tex.Box
		height := m.row
		if title == "" {
			title = BlockExcerpt(block)
			if block.Kind == "math" && strings.TrimSpace(block.Text()) != "" {
				// The excerpt is for searching and recovering the bookmark;
				// render from the complete source, never its shortened text.
				s := e.formulaWidth("bookmark:"+id, strings.TrimSpace(block.Text()), 0)
				if s.err == nil && s.box.W > 0 {
					formula = &s.box
					height = max(height, min(64, (s.box.Ascent+s.box.Descent)*14/mathSize+8))
				}
			}
		}
		if b.renaming == id {
			finish := func() { b.renaming = ""; e.invalidate() }
			input := uimenu.InlineInput(&b.name, func() { b.label(id, strings.TrimSpace(b.name)); finish() }, finish, nil)
			input.Placeholder(BlockExcerpt(block)).AutoFocus().Label(i18n.T("书签名称")).Style(style.FontSize(14), style.Padding(4, 8))
			continue
		}
		row := ui.ButtonBase().Key("outline-bookmark:"+id).Style(style.Height(height), style.Radius(m.radius), style.Padding(0, 4, 0, 8), style.Cursor(style.CursorPointer)).Label(i18n.T("跳到书签 ") + title).Tooltip(title).KeepFocus()
		hovered := hoverSignal(row)
		row.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.05))))
		glassContextMenu(row, c.Theme(), e.page, func(m *PopupMenu) {
			GlassMenuItem(m, iconPencil, i18n.T("重命名…")).OnClick(func() {
				// A context menu on a floating outline lives in its own layer.
				// Keep the outline visible while its inline field takes focus.
				if e.outlineState.mode == outlineFloating {
					e.outlineState.floating = true
				}
				b.renaming, b.name, b.focused = id, b.marks[id], false
				e.invalidate()
			})
			GlassDangerMenuItem(m, iconTrash, i18n.T("移除书签")).OnClick(func() {
				b.toggle(id)
			})
		})

		row.Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Icon(iconBookmark).Style(style.FontSize(13), style.TextColor(style.Palette.Accent.Alpha(.8)))
				if formula != nil {
					ui.Box().Key("bookmark-formula:"+id).Style(style.Height(height), style.MinWidth(0), style.Shrink(1), style.Grow(1)).
						Draw(func(p *ui.Painter, r ui.Rect) { e.paintBookmarkFormula(p, r, *formula, t) })
				} else {
					ui.Text(title).Style(style.FontSize(m.fontSize), style.TextColor(style.Palette.Text.Alpha(.72)), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.Grow(1))
				}
				ui.Show(hovered, func() {
					x := ui.ButtonBase().Key("outline-bookmark-remove:"+id).Style(style.Width(20), style.Height(20)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("移除书签")).Tooltip(i18n.T("移除书签")).KeepFocus()
					hover := hoverSignal(x)
					x.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.08))))
					color := func() style.Color {
						if hover.Get() {
							return style.Palette.Text.Alpha(.85)
						}
						return style.Palette.Text.Alpha(.45)
					}
					x.Children(func() {
						ui.Icon(iconClose).Style(style.FontSize(12), style.TextColor(color))
					})
					x.OnClick(func() {
						b.toggle(id)
						e.invalidate()
					})
				})
			})
		})
		row.OnClick(func() { e.RevealBlock(id); e.invalidate() })
	}
}

// paintBookmarkFormula keeps the formula readable in the outline. Tall
// formulas fit the row; wide ones end in an ellipsis instead of shrinking
// every symbol to fit. Clipping also leaves room for the remove button.
func (e *Editor) paintBookmarkFormula(p *ui.Painter, r ui.Rect, box tex.Box, theme *ui.Theme) {
	if r.W <= 0 || r.H <= 8 {
		return
	}
	t := *theme
	t.Text = t.Text.Alpha(.72)
	scale := min(14/mathSize, (r.H-8)/max(1, box.Ascent+box.Descent))
	y := r.Y + (r.H-(box.Ascent+box.Descent)*scale)/2
	clip := r

	var ellipsis *textlayout.TextLayout
	if box.W*scale > r.W {
		ellipsis = textlayout.ShapeText("…", style.Of(style.Font("system-ui"), style.FontSize(14)), 0)
		w, _ := ellipsis.Size()
		clip.W = max(0, clip.W-w-2)
	}
	p.Clip(clip, 0, func() {
		p.Transform(ui.Scaling(scale, scale).Around(r.X, y), func() {
			e.paintFormula(p, box, r.X, y+box.Ascent, &t)
		})
	})
	if ellipsis != nil {
		w, h := ellipsis.Size()
		p.Clip(r, 0, func() { ellipsis.Draw(p, r.X+r.W-w, r.Y+(r.H-h)/2, t.Text) })
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
