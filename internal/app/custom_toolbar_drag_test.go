package app

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func toolbarToolBox(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("missing %q", name)
	}
	return r
}

func TestCustomToolbarHoverPreviewsIconAndSlidesNeighbors(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems([]string{"table", "link", "separator", "image"})
	a.openCustomToolbar()
	settle(tt)
	box := func(name string) ui.Rect { return toolbarToolBox(t, tt, name+"（工具栏预览）") }
	first, link, picture := box("表格"), box("链接"), box("图片")
	from := toolbarToolBox(t, tt, "代码块").Center()
	// Hover in the gap before the link. Do not release the pointer.
	at := ui.Point{X: link.X + 4, Y: link.Center().Y}
	tt.Press(from, 0)
	tt.MoveTo(at)
	tt.Frame()
	incoming := box("代码块")
	if incoming.W != first.W || incoming.H != first.H || math.Abs(float64(incoming.Center().X-at.X)) > 1 || incoming.Y != first.Y {
		t.Fatalf("hovered tool has box %v, want a full icon on the rail at %v", incoming, at)
	}
	tt.Advance(50 * time.Millisecond)
	moving := box("链接")
	stride := first.W + toolbarGap
	if !(moving.X > link.X && moving.X < link.X+stride) {
		t.Fatalf("neighbor did not slide through an intermediate position: %v -> %v", link, moving)
	}
	tt.Advance(listAnim.Duration)
	if math.Abs(float64(box("图片").X-picture.X-stride)) > 1 || box("表格").X != first.X {
		t.Fatal("the wrong tools made room")
	}
	if got := a.activeToolbarItems(); !slices.Equal(got, []string{"table", "link", "separator", "image"}) {
		t.Fatalf("hover saved %v", got)
	}

	// Follow the pointer even within one gap, without displacing the
	// neighbor a second time.
	at.X += 5
	tt.MoveTo(at)
	tt.Frame()
	if dx := box("代码块").Center().X - at.X; math.Abs(float64(dx)) > 1 || box("链接").X != link.X+stride {
		t.Fatalf("held icon lagged the pointer or neighbors jittered, dx=%v", dx)
	}

	// Retarget the same held icon, then leave it stationary long enough to
	// catch any feedback loop between sibling animation and hit testing.
	beforeFirst := ui.Point{X: first.X + 3, Y: at.Y}
	tt.MoveTo(beforeFirst)
	tt.Frame()
	tt.Advance(2 * listAnim.Duration)
	if math.Abs(float64(box("代码块").X-first.X)) > 1 || math.Abs(float64(box("表格").X-first.X-stride)) > 1 {
		t.Fatalf("retargeted icon %v, first sibling %v", box("代码块"), box("表格"))
	}
	tt.Release(beforeFirst)
	tt.Frame()
	if got := a.activeToolbarItems(); !slices.Equal(got, []string{"code-block", "table", "link", "separator", "image"}) {
		t.Fatalf("drop did not match preview: %v", got)
	}

}

func TestCustomToolbarHeldIconTracksPointerAndCancelRestoresOrder(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a, tt := newTestApp(t)
		tt.SetReduceMotion(reduced)
		want := []string{"table", "separator", "link", "image", "separator", "bold"}
		a.setToolbarItems(want)
		a.openCustomToolbar()
		settle(tt)
		first := toolbarToolBox(t, tt, "表格（工具栏预览）").Center()
		last := toolbarToolBox(t, tt, "粗体（工具栏预览）").Center()
		tt.Press(first, 0)
		tt.MoveTo(last)
		tt.Frame()
		held := toolbarToolBox(t, tt, "表格（工具栏预览）").Center()
		if math.Abs(float64(held.X-last.X)) > 1 {
			t.Fatalf("reduced=%v: lifted icon %v lagged behind pointer %v", reduced, held, last)
		}
		displaced := toolbarToolBox(t, tt, "粗体（工具栏预览）").Center().X
		rest := last.X - toolbarButtonWidth - toolbarGap
		if reduced && math.Abs(float64(displaced-rest)) > 1 || !reduced && !(displaced > rest && displaced < last.X) {
			t.Fatalf("reduced=%v: neighbor at %v, moving from %v to %v", reduced, displaced, last.X, rest)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Release(last)
		settle(tt)
		if !a.toolbarModal.open || !slices.Equal(a.activeToolbarItems(), want) || toolbarToolBox(t, tt, "表格（工具栏预览）").Center() != first {
			t.Fatal("canceled reorder did not restore its original slot")
		}
	}
}

func TestCustomToolbarCrossingDividersKeepsTheirPositionsOnDrop(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems([]string{"table", "separator", "link", "separator", "image"})
	a.openCustomToolbar()
	settle(tt)
	box := func(n string) ui.Rect { return toolbarToolBox(t, tt, "工具栏分隔符 "+n+"（工具栏预览）") }
	start := box("2").Center()
	first := toolbarToolBox(t, tt, "表格（工具栏预览）")
	end := ui.Point{X: first.X + toolbarSeparatorWidth/2, Y: start.Y}
	tt.Press(start, 0)
	tt.MoveTo(end)
	tt.Frame()
	tt.Advance(listAnim.Duration)
	held, sibling := box("2"), box("1")
	if math.Abs(float64(held.Center().X-end.X)) > 1 || held.X >= sibling.X {
		t.Fatalf("divider did not reach the first slot before release: %v, %v", held, sibling)
	}
	tt.Release(end)
	tt.Frame()
	// Ordinals change, but neither divider should fly to the other's slot.
	if math.Abs(float64(box("1").X-held.X)) > 1 || math.Abs(float64(box("2").X-sibling.X)) > 1 {
		t.Fatalf("dividers jumped on release: before %v, %v; after %v, %v", held, sibling, box("1"), box("2"))
	}
}

func TestCustomToolbarLiveDragSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the toolbar during a drag")
	a, tt := newTestApp(t)
	a.setToolbarItems([]string{"source", "columns", "separator", "table", "link", "separator", "numbered"})
	a.openCustomToolbar()
	settle(tt)
	target := toolbarToolBox(t, tt, "表格（工具栏预览）")
	tt.Press(toolbarToolBox(t, tt, "代码块").Center(), 0)
	tt.MoveTo(ui.Point{X: target.Center().X - 2, Y: target.Center().Y})
	tt.Frame()
	tt.Advance(listAnim.Duration)
	savePNG(t, filepath.Join(dir, "toolbar-live-drag.png"), tt)
}
