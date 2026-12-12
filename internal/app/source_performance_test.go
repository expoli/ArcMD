package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func openLongSource(t testing.TB) (*App, *ui.Tester, ui.Rect) {
	t.Helper()
	var raw strings.Builder
	for i := range 1500 {
		fmt.Fprintf(&raw, "第 %d 段，编辑 **Markdown** 源码时仍然可以看到 `code` 和 [链接](example.md)。\n\n", i)
	}
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Long.md", raw.String()); err != nil {
		t.Fatal(err)
	}
	a.open("Long.md")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 3 {
		tt.Frame()
	}
	r, ok := tt.Find("Markdown 源码视口")
	if !ok || a.doc.sourceLines.Count() != 3001 {
		t.Fatal("long note did not open in source mode")
	}
	return a, tt, r
}

func TestLongSourceScrollEditAndLocate(t *testing.T) {
	a, tt, viewport := openLongSource(t)
	d := a.doc
	p := ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}
	checkViewport := func() {
		t.Helper()
		field, ok := tt.Find("Markdown 源码编辑器")
		if !ok || abs32Doc(field.H-viewport.H) > 1 || abs32Doc(field.Y-viewport.Y) > 1 {
			t.Fatalf("source field %+v, want it pinned inside %+v", field, viewport)
		}
		if diff := abs32Doc(d.previewScroll.Y() - d.sourceLines.ScrollY); diff > 1 {
			t.Fatalf("gutter and text scrolled apart by %.1f", diff)
		}
	}

	// Consecutive wheel events can arrive before the outer scrollbar has
	// published the preceding frame. The field must stay viewport-sized.
	tt.Scroll(p, 0, d.previewScroll.MaxY()*.8)
	for range 40 {
		tt.Scroll(p, 0, 39)
	}
	tt.Frame()
	checkViewport()
	before := d.preview
	wantLine := d.sourceLines.At(p.Y - viewport.Y + d.sourceLines.ScrollY - sourcePadTop)
	if wantLine < 2000 {
		t.Fatalf("scroll stayed at line %d", wantLine)
	}
	tt.ClickAt(p)
	tt.Compose("ceshi", 5)
	tt.Frame()
	if d.preview != before || !d.sourceComposing {
		t.Fatal("composition was committed before the input method finished")
	}
	tt.Type("测试")
	idx := strings.Index(d.preview, "测试")
	if idx < 0 || strings.Count(d.preview[:idx], "\n") != wantLine {
		t.Fatalf("edit missed visible line %d", wantLine+1)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.preview != before {
		t.Fatal("undo did not restore the source")
	}

	// A scrollbar jump is independent of the caret. Clicking its new
	// location must preserve the eye-line and resume viewport-sized editing.
	tt.MoveTo(ui.Point{X: viewport.X + viewport.W - 3, Y: p.Y})
	tt.Frame()
	y := d.previewScroll.Y()
	thumb := ui.Point{X: viewport.X + viewport.W - 3, Y: viewport.Y + (viewport.H-24)*y/d.previewScroll.MaxY() + 12}
	tt.Drag(thumb, ui.Point{X: thumb.X, Y: viewport.Y + viewport.H*.3})
	for range 3 {
		tt.Frame()
	}
	afterDrag := d.previewScroll.Y()
	if afterDrag >= y*.7 || afterDrag < 100 {
		t.Fatalf("scrollbar drag went from %.1f to %.1f", y, afterDrag)
	}
	wantLine = d.sourceLines.At(p.Y - viewport.Y + afterDrag - sourcePadTop)
	tt.ClickAt(p)
	for range 3 {
		tt.Frame()
	}
	checkViewport()
	if abs32Doc(d.previewScroll.Y()-afterDrag) > 2 {
		t.Fatalf("click moved the viewport from %.1f to %.1f", afterDrag, d.previewScroll.Y())
	}
	tt.Type("拖动")
	idx = strings.Index(d.preview, "拖动")
	if idx < 0 || strings.Count(d.preview[:idx], "\n") != wantLine {
		t.Fatalf("edit missed dragged-to line %d", wantLine+1)
	}

	tt.Key(ui.Ctrl, ui.KeyEnd)
	tt.Type("文末")
	if !strings.HasSuffix(d.preview, "文末") || d.sourceCaret != utf8.RuneCountInString(d.preview) {
		t.Fatal("keyboard navigation missed the end of the document")
	}
	tt.Frame()
	checkViewport()

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("链接")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	f := &d.sourceFind
	if len(f.matches) != 1500 || f.current != len(f.matches)-1 {
		t.Fatalf("search wrapped to match %d of %d", f.current+1, len(f.matches))
	}
	if sel := [2]int{d.sourceSelStart, d.sourceSelEnd}; sel != f.matches[f.current] || d.previewScroll.Y() < d.previewScroll.MaxY()*.95 {
		t.Fatalf("find did not select and reveal the final match: %v at %.1f", sel, d.previewScroll.Y())
	}
}

func TestLongSourceDeepCaretAndSplit(t *testing.T) {
	a, tt, viewport := openLongSource(t)
	d := a.doc
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	target := d.ed.Doc.Blocks[1300]
	leaf, ok := d.ed.Engine.LeafByID(target.ID)
	if !ok {
		t.Fatal("missing paragraph in rich text")
	}
	d.ed.SetSelection(leaf.Start, leaf.Start)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 4 {
		tt.Frame()
	}
	field, ok := tt.Find("Markdown 源码编辑器")
	row := d.sourceLines.Top(2600) - d.previewScroll.Y()
	if !ok || abs32Doc(field.H-viewport.H) > 1 || row < 0 || row > viewport.H*.6 {
		t.Fatalf("opening at a deep caret: field height %.1f, row at %.1f of %.1f", field.H, row, viewport.H)
	}
	tt.Type("起点")
	if !strings.Contains(d.preview, "起点第 1300 段") {
		t.Fatal("source input missed the rich text caret")
	}

	a.toggleSourceSplit(d)
	for range 4 {
		tt.Frame()
	}
	if d.sourcePreviewEd == nil || d.sourcePreviewEd.Scroll.Y() <= 0 {
		t.Fatal("rendered preview did not locate the deep caret")
	}
	src, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing split source viewport")
	}
	p := ui.Point{X: src.X + src.W/2, Y: src.Y + src.H/2}
	tt.ClickAt(p)
	for range 3 {
		tt.Frame()
	}
	prev := d.sourcePreviewEd.Scroll.Y()
	for range 20 {
		tt.Scroll(p, 0, 40)
	}
	tt.Frame()
	field, _ = tt.Find("Markdown 源码编辑器")
	if abs32Doc(field.H-src.H) > 1 || d.sourcePreviewEd.Scroll.Y() <= prev {
		t.Fatalf("source-led split scroll: field height %.1f of %.1f, preview %.1f -> %.1f", field.H, src.H, prev, d.sourcePreviewEd.Scroll.Y())
	}
	// Scroll over the rendered pane, away from the source selection.
	// Its pixel seek must take ownership without disturbing that selection.
	beforeY, beforeCaret := d.previewScroll.Y(), d.sourceCaret
	previewPoint := ui.Point{X: src.X - 100, Y: p.Y}
	for range 8 {
		tt.Scroll(previewPoint, 0, -110)
	}
	for range 3 {
		tt.Frame()
	}
	if d.previewScroll.Y() >= beforeY || d.sourceCaret != beforeCaret {
		t.Fatalf("preview-led scroll: source %.1f -> %.1f, caret %d -> %d", beforeY, d.previewScroll.Y(), beforeCaret, d.sourceCaret)
	}
	a.toggleSourceSplit(d)
	for range 3 {
		tt.Frame()
	}
	y := d.previewScroll.Y()
	if y < viewport.H || d.sourceCaret == 0 {
		t.Fatal("closing split preview lost the reading position or caret")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if strings.Contains(d.preview, "起点") {
		t.Fatal("split transition lost the native undo history")
	}
}

func TestLongSourceSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the long source viewport")
	a, tt, r := openLongSource(t)
	p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Scroll(p, 0, a.doc.previewScroll.MaxY()*.85)
	tt.ClickAt(p)
	tt.Frame()
	writePNG(t, filepath.Join(dir, "source-long-document.png"), tt.Image())
}

func BenchmarkLongMarkdownSource(b *testing.B) {
	for _, location := range []string{"Start", "Deep", "SplitDeep"} {
		for _, op := range []string{"Scroll", "Type"} {
			b.Run(location+"/"+op, func(b *testing.B) {
				a, tt, r := openLongSource(b)
				if location == "SplitDeep" {
					a.toggleSourceSplit(a.doc)
					for range 4 {
						tt.Frame()
					}
					r, _ = tt.Find("Markdown 源码视口")
				}
				p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
				if location != "Start" {
					tt.Scroll(p, 0, a.doc.previewScroll.MaxY()*.85)
					tt.Frame()
					if a.doc.previewScroll.Y() < a.doc.previewScroll.MaxY()*.8 {
						b.Fatal("failed to reach deep scroll position")
					}
				}
				tt.ClickAt(p)
				origLen := len(a.doc.preview)
				startY := a.doc.previewScroll.Y()
				var moved bool
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					if op == "Type" {
						tt.Type("字")
					} else {
						dy := float32(40)
						if i%80 >= 40 {
							dy = -dy
						}
						tt.Scroll(p, 0, dy)
						moved = moved || a.doc.previewScroll.Y() != startY
					}
				}
				if op == "Scroll" && !moved || op == "Type" && len(a.doc.preview) != origLen+b.N*len("字") {
					b.Fatal("input did not reach the source editor")
				}
			})
		}
	}
}
