package app

import (
	"math"
	"sort"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/egoist/mygo/ui"
)

const (
	sourcePadTop         = float32(14)
	sourcePadRight       = float32(24)
	sourcePadBottom      = float32(40)
	sourceSplitPadBottom = editor.PageBottomMargin
	sourcePadLeft        = float32(16)
	sourceScrollbarHitW  = float32(18)
)

type sourceScrollSide uint8

const (
	sourceScrollNone sourceScrollSide = iota
	sourceScrollCode
	sourceScrollPreview
)

// sourceScrollAnchor pairs matching scroll offsets (srcY in source ScrollView,
// prevY in rendered preview Editor) that align the same document anchor on a
// shared horizontal eye-line.
type sourceScrollAnchor struct {
	srcY  float32
	prevY float32
}

type contentAnchorPair struct {
	srcContentY  float32
	prevContentY float32
}

type sourceSyncCacheKey struct {
	sourceMap      *editor.MarkdownSourceMap
	previewVer     uint64
	lineCount      int
	linesH         int32
	srcViewportH   int32
	srcMaxY        int32
	prevViewportH  int32
	prevScrollMax  int32
	prevContentEnd int32
}

func quantizeHalfDIP(v float32) int32 {
	return int32(math.Round(float64(v * 2)))
}

// buildSourceScrollAnchors builds a strictly monotonic, bidirectionally
// invertible piecewise-linear scroll mapping from content anchor pairs.
//
// The reading line moves from the top to the bottom of the preview viewport
// as the preview scrolls through the document. A block at P_k crosses this
// line at fraction t_k = P_k/H_P. Use that fraction in both panes so wrapping
// the Markdown source cannot shift where the preview block crosses the line:
//
//	s_k = clamp(S_k - t_k*V_S, 0, M_S)
//	p_k = clamp(P_k - t_k*V_P, 0, M_P)
//
// Endpoints (0, 0) and (M_S, M_P) are always preserved. Intermediate knots that
// would violate strict monotonicity (for example across a very tall image or a
// long wrapped block) are skipped so scrolling in either pane never reverses
// direction in the other pane and smoothly re-converges on the next block.
func buildSourceScrollAnchors(pairs []contentAnchorPair, srcViewportH, srcMax, prevViewportH, prevMax float32) []sourceScrollAnchor {
	if srcMax <= 0.5 || prevMax <= 0.5 || srcViewportH <= 0 || prevViewportH <= 0 {
		return nil
	}
	prevTotalH := prevViewportH + prevMax
	out := make([]sourceScrollAnchor, 0, len(pairs)+2)
	out = append(out, sourceScrollAnchor{srcY: 0, prevY: 0})
	for _, p := range pairs {
		t := min(max(p.prevContentY/prevTotalH, 0), 1)
		sk := min(max(p.srcContentY-t*srcViewportH, 0), srcMax)
		pk := min(max(p.prevContentY-t*prevViewportH, 0), prevMax)
		last := out[len(out)-1]
		if sk > last.srcY+0.5 && pk > last.prevY+0.5 {
			out = append(out, sourceScrollAnchor{srcY: sk, prevY: pk})
		}
	}
	last := out[len(out)-1]
	if srcMax > last.srcY+0.5 && prevMax > last.prevY+0.5 {
		out = append(out, sourceScrollAnchor{srcY: srcMax, prevY: prevMax})
	} else if len(out) > 1 {
		out[len(out)-1] = sourceScrollAnchor{srcY: srcMax, prevY: prevMax}
	} else {
		out = append(out, sourceScrollAnchor{srcY: srcMax, prevY: prevMax})
	}
	return out
}

func interpSourceToPreview(anchors []sourceScrollAnchor, srcY float32) float32 {
	n := len(anchors)
	if n == 0 {
		return 0
	}
	if srcY <= anchors[0].srcY {
		return anchors[0].prevY
	}
	if srcY >= anchors[n-1].srcY {
		return anchors[n-1].prevY
	}
	i := sort.Search(n, func(idx int) bool { return anchors[idx].srcY >= srcY })
	if i <= 0 {
		return anchors[0].prevY
	}
	a, b := anchors[i-1], anchors[i]
	span := b.srcY - a.srcY
	if span <= 0 {
		return b.prevY
	}
	frac := (srcY - a.srcY) / span
	return a.prevY + frac*(b.prevY-a.prevY)
}

func interpPreviewToSource(anchors []sourceScrollAnchor, prevY float32) float32 {
	n := len(anchors)
	if n == 0 {
		return 0
	}
	if prevY <= anchors[0].prevY {
		return anchors[0].srcY
	}
	if prevY >= anchors[n-1].prevY {
		return anchors[n-1].srcY
	}
	i := sort.Search(n, func(idx int) bool { return anchors[idx].prevY >= prevY })
	if i <= 0 {
		return anchors[0].srcY
	}
	a, b := anchors[i-1], anchors[i]
	span := b.prevY - a.prevY
	if span <= 0 {
		return b.srcY
	}
	frac := (prevY - a.prevY) / span
	return a.srcY + frac*(b.srcY-a.srcY)
}

func (a *App) sourcePadBottomFor(d *document) float32 {
	if d != nil && d.sourceSplit {
		return sourceSplitPadBottom
	}
	return sourcePadBottom
}

// sourceCaretRow returns the text-space bounds of the visual row containing
// the one-based line and rune column reported by lineColAtRune.
func sourceCaretRow(lines ui.TextLines, line, column int) (top, bottom float32) {
	index := max(0, min(line-1, lines.Count()-1))
	var local [8]int
	starts := lines.AppendRows(local[:0], index)
	top, bottom = lines.Top(index), lines.Top(index+1)
	if len(starts) <= 1 {
		return top, bottom
	}
	row := sort.SearchInts(starts, column) - 1 // Row starts are zero-based.
	height := (bottom - top) / float32(len(starts))
	top += float32(max(0, row)) * height
	return top, top + height
}

func (a *App) sourceViewportHeightFor(d *document) float32 {
	if d == nil {
		return 0
	}
	if d.sourceViewportH > 0 {
		return d.sourceViewportH
	}
	if d.sourceViewHeight > 0 {
		return d.sourceViewHeight + sourcePadTop + sourcePadBottom
	}
	return 0
}

func (a *App) sourceMaxScrollY(d *document) float32 {
	if d == nil {
		return 0
	}
	vpH := a.sourceViewportHeightFor(d)
	padBot := a.sourcePadBottomFor(d)
	computed := float32(0)
	if vpH > 0 && d.sourceLines.Count() > 0 {
		totalH := max(vpH, d.sourceLines.Height()+sourcePadTop+padBot)
		computed = max(0, totalH-vpH)
	}
	if computed > 0 {
		if nativeMax := d.previewScroll.MaxY(); nativeMax > 0 && abs32Doc(nativeMax-computed) <= 2 {
			return nativeMax
		}
		return computed
	}
	return d.previewScroll.MaxY()
}

func (a *App) ensureSourceScrollAnchors(d *document) ([]sourceScrollAnchor, float32, float32) {
	if d == nil || !d.sourceSplit || d.sourcePreviewEd == nil || d.sourceLines.Count() <= 0 {
		return nil, 0, 0
	}
	srcVP := a.sourceViewportHeightFor(d)
	srcMax := a.sourceMaxScrollY(d)
	_, prevMax, prevVP, prevContentEnd, _ := d.sourcePreviewEd.ScrollMetrics()
	if srcMax <= 0.5 || prevMax <= 0.5 || srcVP <= 0 || prevVP <= 0 {
		return nil, srcMax, prevMax
	}
	if d.sourcePreviewMap == nil {
		d.sourcePreviewMap = editor.BuildMarkdownSourceMap(d.sourcePreviewText)
	}
	key := sourceSyncCacheKey{
		sourceMap:      d.sourcePreviewMap,
		previewVer:     d.sourcePreviewEd.Version(),
		lineCount:      d.sourceLines.Count(),
		linesH:         quantizeHalfDIP(d.sourceLines.Height()),
		srcViewportH:   quantizeHalfDIP(srcVP),
		srcMaxY:        quantizeHalfDIP(srcMax),
		prevViewportH:  quantizeHalfDIP(prevVP),
		prevScrollMax:  quantizeHalfDIP(prevMax),
		prevContentEnd: quantizeHalfDIP(prevContentEnd),
	}
	if d.sourceSyncCacheValid && d.sourceSyncCacheKey == key {
		return d.sourceSyncAnchors, srcMax, prevMax
	}

	lineCount := d.sourceLines.Count()
	spans := d.sourcePreviewMap.BlockLineSpans(d.sourcePreviewEd.Doc)
	pairs := make([]contentAnchorPair, 0, len(spans)+2)

	if fmEnd := d.sourcePreviewMap.FrontmatterEndLine(); fmEnd >= 0 {
		if fmTop, _, ok := d.sourcePreviewEd.FrontmatterBand(); ok {
			pairs = append(pairs, contentAnchorPair{
				srcContentY:  sourcePadTop + d.sourceLines.Top(0),
				prevContentY: fmTop,
			})
		}
	}

	for _, sp := range spans {
		top, ok := d.sourcePreviewEd.BlockAnchorY(sp.BlockID)
		if !ok {
			continue
		}
		li := max(0, min(sp.StartLine, lineCount-1))
		pairs = append(pairs, contentAnchorPair{
			srcContentY:  sourcePadTop + d.sourceLines.Top(li),
			prevContentY: top,
		})
		for _, row := range sp.Rows {
			if ry, hasRow := d.sourcePreviewEd.LeafTopY(row.LeafID); hasRow {
				rli := max(0, min(row.Line, lineCount-1))
				pairs = append(pairs, contentAnchorPair{
					srcContentY:  sourcePadTop + d.sourceLines.Top(rli),
					prevContentY: ry,
				})
			}
		}
	}

	// Anchor the content bottoms together so trailing content aligns symmetrically
	// when scrolled near the bottom of either pane.
	if prevContentEnd > 0 {
		srcContentEnd := sourcePadTop + d.sourceLines.Height()
		pairs = append(pairs, contentAnchorPair{
			srcContentY:  srcContentEnd,
			prevContentY: prevContentEnd,
		})
	}

	anchors := buildSourceScrollAnchors(pairs, srcVP, srcMax, prevVP, prevMax)
	d.sourceSyncCacheKey = key
	d.sourceSyncCacheValid = true
	d.sourceSyncAnchors = anchors
	return anchors, srcMax, prevMax
}

func (a *App) mapSourceScrollToPreview(d *document, srcY float32) (float32, bool) {
	anchors, srcMax, prevMax := a.ensureSourceScrollAnchors(d)
	if len(anchors) >= 2 {
		return min(max(interpSourceToPreview(anchors, srcY), 0), prevMax), true
	}
	if srcMax > 0.5 && prevMax > 0.5 {
		ratio := min(max(srcY/srcMax, 0), 1)
		return ratio * prevMax, true
	}
	return 0, false
}

func (a *App) mapPreviewScrollToSource(d *document, prevY float32) (float32, bool) {
	anchors, srcMax, prevMax := a.ensureSourceScrollAnchors(d)
	if len(anchors) >= 2 {
		return min(max(interpPreviewToSource(anchors, prevY), 0), srcMax), true
	}
	if srcMax > 0.5 && prevMax > 0.5 {
		ratio := min(max(prevY/prevMax, 0), 1)
		return ratio * srcMax, true
	}
	return 0, false
}

// runeOffsetAtLine returns the rune offset of the start of 0-based lineIdx in text.
func runeOffsetAtLine(text string, lineIdx int) int {
	if lineIdx <= 0 || text == "" {
		return 0
	}
	line := 0
	runes := 0
	for _, r := range text {
		if line == lineIdx {
			return runes
		}
		runes++
		if r == '\n' {
			line++
		}
	}
	return runes
}
