package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func parseChapterLocator(loc string) (ch0 int, anchor string, ok bool) {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return 0, "", false
	}
	main, frag, _ := strings.Cut(loc, "#")
	for _, prefix := range []string{"chapter=", "ch="} {
		if rest, found := strings.CutPrefix(main, prefix); found {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n >= 1 {
				return n - 1, strings.TrimSpace(frag), true
			}
		}
	}
	return 0, strings.TrimSpace(frag), false
}

func parsePageLocator(loc string) (page0 int, ok bool) {
	loc = strings.TrimSpace(loc)
	for _, prefix := range []string{"page=", "p="} {
		if rest, found := strings.CutPrefix(loc, prefix); found {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n >= 1 {
				return n - 1, true
			}
		}
	}
	return 0, false
}

func (v *BookViewer) relatedCardsListView(t *ui.Theme, pg Page, items []RelatedCardItem, opts BookOptions) {
	if len(items) == 0 {
		ui.Column().Key("book-cards-empty").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(18), s.Gap(6)).Children(func() {
			ui.Icon(iconLayers).Style(s.FontSize(20), s.TextColor(t.TextMuted.Alpha(0.6)))
			ui.Text(i18n.T("暂无关联知识卡片")).Style(s.FontSize(12.5), s.FontWeight(550), s.TextColor(t.TextMuted))
			ui.Text(i18n.T("选中书中文字右键「创建知识卡片」即可关联到本书")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted.Alpha(0.75)), s.TextAlign(s.Center))
		})
		return
	}
	ui.ScrollView().Key("book-cards-scroll").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(8), s.Gap(8)).Children(func() {
			for _, item := range items {
				item := item
				chIdx, anchor, hasCh := parseChapterLocator(item.Locator)
				active := hasCh && chIdx == v.CurrentChapter
				card := ui.Column().Key("book-card:"+item.key()).
					Style(s.Padding(9, 10), s.Radius(9), s.Gap(4), s.BorderWidth(1), s.Cursor(s.CursorPointer)).
					Label(item.Title).Tooltip(item.Title)
				if active {
					card.Style(s.Background(t.Accent.Alpha(0.09)), s.BorderColor(t.Accent.Alpha(0.45)))
				} else {
					card.Style(s.Background(pg.Hover.Alpha(0.5)), s.BorderColor(pg.TableLine), s.Hover(s.Background(pg.Hover)))
				}
				card.Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(item.Title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						if opts.OpenRelatedCard != nil {
							edit := ui.ButtonBase().Key("book-card-edit:"+item.key()).Style(s.Width(20), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true)).
								Style(s.Hover(s.Background(pg.Hover))).Label(i18n.T("编辑卡片")).Tooltip(i18n.T("编辑卡片"))
							edit.Children(func() {
								ui.Icon(iconPencil).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
							})
							edit.OnClick(func() {
								opts.OpenRelatedCard(item)
							})
						}
					})
					if item.Excerpt != "" {
						ui.Text(item.Excerpt).Style(s.FontSize(11.5), s.LineHeight(1.42), s.TextColor(t.TextMuted), s.MaxLines(3))
					}
					if hasCh {
						ui.Text(fmt.Sprintf(i18n.T("第 %d 章"), chIdx+1)).Style(s.FontSize(10.5), s.TextColor(t.Accent))
					}
				})
				card.OnClick(func() {
					if hasCh {
						v.GoToChapterAnchor(chIdx, anchor, false)
					} else if opts.OpenRelatedCard != nil {
						opts.OpenRelatedCard(item)
					}
				})
			}
		})
	})
}

func (v *PDFViewer) relatedCardsListView(t *ui.Theme, pg Page, items []RelatedCardItem, opts PDFOptions) {
	if len(items) == 0 {
		ui.Column().Key("pdf-cards-empty").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(18), s.Gap(6)).Children(func() {
			ui.Icon(iconLayers).Style(s.FontSize(20), s.TextColor(t.TextMuted.Alpha(0.6)))
			ui.Text(i18n.T("暂无关联知识卡片")).Style(s.FontSize(12.5), s.FontWeight(550), s.TextColor(t.TextMuted))
			ui.Text(i18n.T("点击底部「框选摘录」按钮在页面上框选区域即可创建卡片")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted.Alpha(0.75)), s.TextAlign(s.Center))
		})
		return
	}
	ui.ScrollView().Key("pdf-cards-scroll").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(8), s.Gap(8)).Children(func() {
			for _, item := range items {
				item := item
				pageIdx, hasPage := parsePageLocator(item.Locator)
				active := hasPage && pageIdx == v.CurrentPage
				card := ui.Column().Key("pdf-card:"+item.key()).
					Style(s.Padding(9, 10), s.Radius(9), s.Gap(4), s.BorderWidth(1), s.Cursor(s.CursorPointer)).
					Label(item.Title).Tooltip(item.Title)
				if active {
					card.Style(s.Background(t.Accent.Alpha(0.09)), s.BorderColor(t.Accent.Alpha(0.45)))
				} else {
					card.Style(s.Background(pg.Hover.Alpha(0.5)), s.BorderColor(pg.TableLine), s.Hover(s.Background(pg.Hover)))
				}
				card.Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(item.Title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						if opts.OpenRelatedCard != nil {
							edit := ui.ButtonBase().Key("pdf-card-edit:"+item.key()).Style(s.Width(20), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true)).
								Style(s.Hover(s.Background(pg.Hover))).Label(i18n.T("编辑卡片")).Tooltip(i18n.T("编辑卡片"))
							edit.Children(func() {
								ui.Icon(iconPencil).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
							})
							edit.OnClick(func() {
								opts.OpenRelatedCard(item)
							})
						}
					})
					if item.Excerpt != "" {
						ui.Text(item.Excerpt).Style(s.FontSize(11.5), s.LineHeight(1.42), s.TextColor(t.TextMuted), s.MaxLines(3))
					}
					if hasPage {
						ui.Text(fmt.Sprintf(i18n.T("第 %d 页"), pageIdx+1)).Style(s.FontSize(10.5), s.TextColor(t.Accent))
					}
				})
				card.OnClick(func() {
					if hasPage {
						v.GoToPage(pageIdx, false)
					} else if opts.OpenRelatedCard != nil {
						opts.OpenRelatedCard(item)
					}
				})
			}
		})
	})
}

func (v *PDFViewer) cropRectCanvas() (ui.Rect, bool) {
	if !v.cropDragging {
		return ui.Rect{}, false
	}
	x0 := min(v.cropStart.X, v.cropCurr.X)
	y0 := min(v.cropStart.Y, v.cropCurr.Y)
	w := float32(math.Abs(float64(v.cropCurr.X - v.cropStart.X)))
	h := float32(math.Abs(float64(v.cropCurr.Y - v.cropStart.Y)))
	return ui.Rect{X: x0, Y: y0, W: w, H: h}, w >= 8 && h >= 8
}

func (v *PDFViewer) paintCropOverlay(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	if !v.CropMode {
		return
	}
	scrim := s.RGBA(0, 0, 0, 0.28)
	sel, valid := v.cropRectCanvas()
	if !valid {
		// Subtle full-canvas dim hint while waiting for drag.
		p.Fill(bounds, s.RGBA(0, 0, 0, 0.14), 0)
		return
	}
	screenSel := ui.Rect{
		X: bounds.X + sel.X,
		Y: bounds.Y + sel.Y,
		W: sel.W,
		H: sel.H,
	}
	// Dim four strips around selection so the selected region stays crystal clear.
	p.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, W: bounds.W, H: max(0, screenSel.Y-bounds.Y)}, scrim, 0)
	p.Fill(ui.Rect{X: bounds.X, Y: screenSel.Y + screenSel.H, W: bounds.W, H: max(0, bounds.Y+bounds.H-(screenSel.Y+screenSel.H))}, scrim, 0)
	p.Fill(ui.Rect{X: bounds.X, Y: screenSel.Y, W: max(0, screenSel.X-bounds.X), H: screenSel.H}, scrim, 0)
	p.Fill(ui.Rect{X: screenSel.X + screenSel.W, Y: screenSel.Y, W: max(0, bounds.X+bounds.W-(screenSel.X+screenSel.W)), H: screenSel.H}, scrim, 0)

	p.Border(screenSel, t.Accent, 2, 3)

	dimText := fmt.Sprintf("%.0f × %.0f", sel.W, sel.H)
	lbl := textlayout.ShapeText(dimText, s.Of(s.Font("system-ui"), s.FontSize(11), s.FontWeight(s.Semibold)), 120)
	lw, lh := lbl.Size()
	pill := ui.Rect{X: screenSel.X, Y: max(bounds.Y+4, screenSel.Y-24), W: lw + 12, H: 20}
	p.Fill(pill, t.Accent, 5)
	lbl.Draw(p, pill.X+6, pill.Y+(20-lh)/2, s.RGB(255, 255, 255))
}

func (v *PDFViewer) finishPDFCrop(opts PDFOptions) {
	sel, valid := v.cropRectCanvas()
	v.cropDragging = false
	v.CropMode = false
	v.changed()
	if !valid || opts.CreateCardFromCrop == nil || v.Doc == nil {
		return
	}
	// Find the page slot with the largest intersection area.
	bestIdx := -1
	var bestInter ui.Rect
	var bestArea float32
	for i, sl := range v.slots {
		x0 := max(sel.X, sl.rect.X)
		y0 := max(sel.Y, sl.rect.Y)
		x1 := min(sel.X+sel.W, sl.rect.X+sl.rect.W)
		y1 := min(sel.Y+sel.H, sl.rect.Y+sl.rect.H)
		if x1 > x0 && y1 > y0 {
			area := (x1 - x0) * (y1 - y0)
			if area > bestArea {
				bestArea = area
				bestIdx = i
				bestInter = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
			}
		}
	}
	if bestIdx < 0 {
		return
	}
	sl := v.slots[bestIdx]
	nx0 := max(0, min(1, (bestInter.X-sl.rect.X)/max(1, sl.rect.W)))
	ny0 := max(0, min(1, (bestInter.Y-sl.rect.Y)/max(1, sl.rect.H)))
	nx1 := max(0, min(1, (bestInter.X+bestInter.W-sl.rect.X)/max(1, sl.rect.W)))
	ny1 := max(0, min(1, (bestInter.Y+bestInter.H-sl.rect.Y)/max(1, sl.rect.H)))
	if nx1 <= nx0 || ny1 <= ny0 {
		return
	}

	// Render a crisp 2x resolution page bitmap in current visual rotation and crop it.
	renderW := max(1200, int(math.Ceil(float64(sl.rect.W*2))))
	rgba, err := v.Doc.RenderPage(sl.page, renderW, v.ExtraRotate)
	if err != nil || rgba == nil {
		return
	}
	b := rgba.Bounds()
	px0 := b.Min.X + int(math.Floor(float64(nx0)*float64(b.Dx())))
	py0 := b.Min.Y + int(math.Floor(float64(ny0)*float64(b.Dy())))
	px1 := b.Min.X + int(math.Ceil(float64(nx1)*float64(b.Dx())))
	py1 := b.Min.Y + int(math.Ceil(float64(ny1)*float64(b.Dy())))
	cropRect := image.Rect(px0, py0, px1, py1).Intersect(b)
	if cropRect.Empty() {
		return
	}
	cropped := image.NewRGBA(image.Rect(0, 0, cropRect.Dx(), cropRect.Dy()))
	draw.Draw(cropped, cropped.Bounds(), rgba, cropRect.Min, draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, cropped); err != nil {
		return
	}

	area := pdfdoc.NormRect{X: float64(nx0), Y: float64(ny0), W: float64(nx1) - float64(nx0), H: float64(ny1) - float64(ny0)}
	opts.CreateCardFromCrop(buf.Bytes(), v.Doc.TextInRect(sl.page, area, v.ExtraRotate), sl.page)
}
