package app

import (
	"fmt"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A catalog item has no source index. A preview item records its position so
// that two identical separators can be moved and removed independently.
type toolbarDrag struct {
	id   string
	from int
}

// toolbarPicker lives only while the dialog is open. The two scroll containers
// stay mounted as their items change so adding tools keeps the catalog in place.
type toolbarPicker struct {
	app           *App
	tools         []ui.Element
	entries       []toolbarEntry
	dividerSerial int
	focusNext     int
	separatorTile ui.Element
	body, strip   ui.Element
	scroll        *ui.ScrollState
	hover         *ui.Signal[toolbarHover]
	landing       *ui.Memo[toolbarLanding]
}

func (a *App) customToolbarView() {
	size := ui.Current().Size()
	width := func() float32 { return min(576, max(0, size.Get().Width-80)) }
	height := func() float32 { return min(592, max(0, size.Get().Height-96)) }
	a.spaceModal("custom-toolbar", &a.toolbarModal.open, func(t *ui.Theme) {
		p := &toolbarPicker{app: a, focusNext: -1, hover: ui.NewSignal(toolbarHover{}), scroll: ui.NewScrollState()}
		p.landing = ui.NewMemo(func() toolbarLanding {
			h := p.hover.Get()
			if h.zone != toolbarPreviewZone {
				return toolbarLanding{}
			}
			return toolbarLanding{tool: h.tool, gap: p.gapAt(h.at)}
		})
		p.body = ui.Column().Key("custom-toolbar-body").Style(s.Width(width), s.Height(height), s.Gap(12))
		p.track(p.body, toolbarDialogZone, func(toolbarDrag, ui.Point) {})
		p.body.DrawOver(func(paint *ui.Painter, r ui.Rect) { p.drawLiftedTool(paint, r, t) })
		p.body.Children(func() {
			ui.Column().Style(s.Gap(5)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(i18n.T("自定义工具栏")).Style(s.FontSize(17), s.FontWeight(600), s.Grow(1))
					a.button("toolbar-preset-common", i18n.T("常用写作工具"), sbtnSecondary, false).OnClick(func() {
						a.setToolbarItems(toolbarCommonPreset)
					})
					modelView(a, func() bool { return len(a.activeToolbarItems()) == 0 }, func() {
						a.button("toolbar-clear", i18n.T("清空"), sbtnSecondary, len(a.activeToolbarItems()) == 0).OnClick(func() {
							a.setToolbarItems(nil)
						})
					})
				})
				ui.Text(i18n.T("从下方拖入工具，在预览中拖动排序，拖回下方移除。")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			p.preview(t)
			p.catalog(t, width)
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				a.button("toolbar-done", i18n.T("完成"), sbtnPrimary, false).OnClick(func() { a.toolbarModal.open = false })
			})
		})
	})
}

func (p *toolbarPicker) preview(t *ui.Theme) {
	a := p.app
	panel := ui.Column().Key("toolbar-active-strip").Style(s.Radius(10), s.Background(t.Text.Alpha(0.04)),
		s.BorderWidth(1), s.BorderColor(t.Text.Alpha(0.09)), s.Padding(8, 10), s.Gap(4))
	p.track(panel, toolbarPreviewZone, func(d toolbarDrag, at ui.Point) { p.dropTool(d, p.gapAt(at)) })

	panel.Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("工具栏预览")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.TextMuted), s.Grow(1))
			ui.Text(func() string {
				a.watchModel()
				return fmt.Sprintf(i18n.T("已启用 %d 项"), len(a.activeToolbarItems()))
			}).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
		})
		p.strip = ui.ScrollView().TrackScroll(p.scroll).Key("toolbar-preview").Role(ui.RoleToolbar).Label(i18n.T("工具栏预览")).
			Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Align(s.Center), s.Height(40), s.MinWidth(0), s.Padding(0, toolbarPreviewInset), s.Gap(toolbarGap))
		p.strip.Children(func() {
			modelView(a, func() uint64 { return a.optionsRevision }, func() {
				items := a.activeToolbarItems()
				p.syncEntries(items)
				p.tools = make([]ui.Element, 0, len(items))
				if len(items) == 0 {
					ui.Text(i18n.T("将工具或分隔符拖到这里")).Style(s.FontSize(12.5), s.TextColor(t.TextMuted)).
						Hidden(func() bool { return p.landing.Get().tool.id != "" })
				}
				dividers := 0
				for i, id := range items {
					def := toolbarItemByID[id]
					key, label := p.entries[i].key, i18n.T(def.label)
					if id == prefs.ToolbarSeparator {
						dividers++
						label = fmt.Sprintf(i18n.T("工具栏分隔符 %d"), dividers)
					}
					tip := i18n.T("拖动排序，或按左右方向键移动、Delete 移除")
					btn := toolbarControl(t, def, "preview:"+key, label, false).
						Role(ui.RoleButton).Focusable().Label(fmt.Sprintf(i18n.T("%s（工具栏预览）"), label)).Description(tip).Tooltip(label+"\n"+tip).
						Style(s.Radius(8), s.Cursor(s.CursorGrab), s.Hover(s.Background(hoverFill(t))))
					d := toolbarDrag{id: id, from: i}
					p.dragHandle(btn, d)
					p.arrangeTool(btn, d, key)
					btn.OnKey(func(e ui.KeyEvent) bool {
						if e.Mods != 0 {
							return false
						}
						switch e.Key {
						case ui.KeyLeft:
							if i > 0 {
								p.keyboardDrop(d, i-1, i-1)
							}
						case ui.KeyRight:
							if i+1 < len(items) {
								p.keyboardDrop(d, i+2, i+1)
							}
						case ui.KeyDelete, ui.KeyBackspace:
							p.keyboardDrop(d, -1, min(i, len(items)-2))
						default:
							return false
						}
						return true
					})
					p.tools = append(p.tools, btn)
					if p.focusNext == i {
						btn.AutoFocus()
						p.focusNext = -1
					}
				}
				// A tool from the catalog takes a full flex slot before release.
				// Its neighbors keep their controls and animate to their new places.
				ui.DynamicOn(func() string {
					d := p.landing.Get().tool
					if d.from == -1 {
						return d.id
					}
					return ""
				}, func(id string) {
					if id == "" {
						return
					}
					def := toolbarItemByID[id]
					cell := ui.Box().Key("incoming-tool").IgnoreInput(true).Role(ui.RoleImage).
						Label(fmt.Sprintf(i18n.T("%s（工具栏预览）"), i18n.T(def.label))).
						Style(s.Width(toolbarItemWidth(id)), s.Height(toolbarButtonWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
					p.arrangeTool(cell, toolbarDrag{id: id, from: -1}, p.nextEntry(id).key)
					cell.Children(func() {
						if id == prefs.ToolbarSeparator {
							toolbarDividerLine(t)
						} else {
							ui.Icon(def.icon).Style(s.FontSize(16), s.TextColor(t.Text.Alpha(0.72)))
						}
					})
				})
			})
		})
	})
}

func (p *toolbarPicker) keyboardDrop(d toolbarDrag, gap, focus int) {
	if p.dropTool(d, gap) {
		if focus >= 0 {
			p.focusNext = focus
		} else {
			p.separatorTile.Focus()
		}
	} else if focus >= 0 && focus < len(p.tools) {
		p.tools[focus].Focus()
	}
}

func (p *toolbarPicker) catalog(t *ui.Theme, width func() float32) {
	catalog := ui.ScrollView().Key("toolbar-catalog").Label(i18n.T("可用工具")).
		Style(s.Grow(1), s.MinHeight(0), s.Gap(12), s.Padding(2))
	p.track(catalog, toolbarCatalogZone, func(d toolbarDrag, _ ui.Point) {
		if d.from >= 0 {
			p.dropTool(d, -1)
		}
	})
	catalog.DrawOver(func(paint *ui.Painter, r ui.Rect) {
		h := p.hover.Peek()
		if h.zone == toolbarCatalogZone && h.tool.from >= 0 {
			paint.Border(r, t.Accent, 1.5, 8)
		}
	})
	catalog.Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("布局")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.TextMuted))
			ui.Row().Style(s.Width(140)).Children(func() { p.tile(t, toolbarItemByID[prefs.ToolbarSeparator]) })
			ui.Text(i18n.T("可重复添加")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
		})
		ui.DynamicOn(func() int {
			if width() < 460 {
				return 2
			}
			return 4
		}, func(cols int) {
			for _, group := range toolbarGroups {
				var defs []toolbarItemDef
				for _, def := range toolbarItemDefs {
					if def.group == group {
						defs = append(defs, def)
					}
				}
				ui.Column().Key("group:" + group).Style(s.Gap(6)).Children(func() {
					ui.Text(i18n.T(group)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.TextMuted))
					for start := 0; start < len(defs); start += cols {
						row := defs[start:min(start+cols, len(defs))]
						ui.Row().Key(row[0].id).Style(s.Gap(8)).Children(func() {
							for _, def := range row {
								p.tile(t, def)
							}
							for n := len(row); n < cols; n++ {
								ui.Box().Style(s.Basis(0), s.Grow(1))
							}
						})
					}
				})
			}
		})
	})
}

func (p *toolbarPicker) tile(t *ui.Theme, def toolbarItemDef) {
	a := p.app
	isSeparator := def.id == prefs.ToolbarSeparator
	enabled := func() bool { return isSeparator || !slices.Contains(a.activeToolbarItems(), def.id) }
	modelView(a, enabled, func() {
		label, added := i18n.T(def.label), !enabled()
		hint := i18n.T("拖入预览，或按 Enter 添加")
		tile := ui.Row().Key("catalog:"+def.id).Role(ui.RoleButton).Focusable().Label(label).Description(hint).
			Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0, 9), s.Gap(7), s.Radius(8), s.Align(s.Center), s.BorderWidth(1))
		ink := t.Text.Alpha(0.72)
		if added {
			ink = t.Accent
			tile.Disabled(true).Description(i18n.T("已启用")).Style(s.Background(t.Accent.Alpha(0.10)), s.BorderColor(t.Accent.Alpha(0.32)))
		} else {
			d := toolbarDrag{id: def.id, from: -1}
			tile.Tooltip(i18n.T(def.tip)+"\n"+hint).Style(s.Cursor(s.CursorGrab), s.Background(t.Text.Alpha(0.035)),
				s.BorderColor(t.Text.Alpha(0.08)), s.Hover(s.Background(hoverFill(t)))).Style(s.Opacity(func() float32 {
				if p.hover.Get().tool == d {
					return .50
				}
				return 1
			}))
			p.dragHandle(tile, d)
			tile.OnKey(func(e ui.KeyEvent) bool {
				if e.Mods != 0 || e.Key != ui.KeyEnter && e.Key != ui.KeySpace {
					return false
				}
				end := len(a.activeToolbarItems())
				p.keyboardDrop(d, end, end)
				return true
			})
		}
		tile.Children(func() {
			if isSeparator {
				ui.Box().Style(s.Width(15), s.Align(s.Center)).Children(func() { toolbarDividerLine(t) })
			} else {
				ui.Icon(def.icon).Style(s.FontSize(15), s.TextColor(ink))
			}
			ui.Text(label).Style(s.FontSize(12.5), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			if added {
				ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(t.Accent))
			}
		})
		if isSeparator {
			p.separatorTile = tile
		}
	})
}
