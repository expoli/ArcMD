package app

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type pluginPreviewState struct {
	revision  uint64
	open      bool
	installed *plugin.Installed
	request   plugin.Request
	spaces    []plugin.SpaceSnapshot
	preview   *plugin.Preview
	files     []plugin.File
	values    map[string]any
	// Test seams use the same data and save flow as the native adapters.
	writeClipboard func(transfer.Data) error
	saveDialog     func(string, func(string))
}

func (a *App) applyPluginRichResponse(p *plugin.Installed, req plugin.Request, r *plugin.Response) error {
	if err := plugin.ValidateResponse(*p.Manifest, r); err != nil {
		return err
	}
	if r == nil {
		return nil
	}
	if r.Clipboard != nil {
		if err := a.writePluginClipboard(p, *r.Clipboard); err != nil {
			return err
		}
	}
	if r.Preview == nil && len(r.Files) == 0 {
		return nil
	}
	st := &a.pluginsUI.preview
	st.installed = p
	st.request = req
	if req.Document != nil {
		doc := *req.Document
		st.request.Document = &doc
	}
	st.preview = nil
	if r.Preview != nil {
		preview := *r.Preview
		safe, err := plugin.SafePreviewHTML(preview.HTML)
		if err != nil {
			return err
		}
		preview.HTML = safe
		st.preview = &preview
	}
	st.files = r.Files
	st.values = map[string]any{}
	if st.preview != nil {
		for _, f := range st.preview.Fields {
			st.values[f.ID] = f.Default
		}
		maps.Copy(st.values, st.preview.Values)
	}
	st.revision++
	st.open = true
	return nil
}

func (a *App) writePluginClipboard(p *plugin.Installed, c plugin.Clipboard) error {
	if !slices.Contains(p.Manifest.Permissions, plugin.PermClipboardWrite) {
		return fmt.Errorf("plugin: clipboard requires %s", plugin.PermClipboardWrite)
	}
	offers := []transfer.Representation{transfer.Bytes(transfer.Text, []byte(c.Text))}
	if c.HTML != "" {
		safe, err := plugin.SafePreviewHTML(c.HTML)
		if err != nil {
			return err
		}
		offers = append(offers, transfer.Bytes(transfer.HTML, []byte(safe)))
	}
	data := transfer.New(transfer.NewItem(offers...))
	if write := a.pluginsUI.preview.writeClipboard; write != nil {
		return write(data)
	}
	return mygo.Clipboard.Write(data)
}

func (a *App) savePluginFile(f plugin.File) {
	if !plugin.SafeExportName(f.Name) || len(f.Data) > plugin.MaxResultItemBytes {
		a.notify("无效的插件导出文件")
		return
	}
	write := func(dst string) {
		if dst == "" {
			return
		}
		post := a.asyncPost()
		work := func() {
			err := fsutil.WriteFileAtomic(dst, f.Data, 0600)
			if err != nil && post != nil {
				post(func() { a.notify("%v", err) })
			}
		}
		if a.win == nil && post == nil {
			work()
		} else {
			go work()
		}
	}
	if pick := a.pluginsUI.preview.saveDialog; pick != nil {
		pick(f.Name, write)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	go func() {
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: i18n.T("导出文件"), DefaultPath: f.Name})
		win.Update(func() {
			if err != nil {
				a.notify("%v", err)
				return
			}
			write(dst)
		})
	}()
}

func (a *App) runPreviewAction(command string, extra map[string]any) {
	st := &a.pluginsUI.preview
	if !st.open || st.installed == nil {
		return
	}
	p := a.findInstalledPlugin(st.installed.Manifest.ID)
	if p == nil || !p.Enabled || !pluginHasCommand(p.Manifest, command) {
		return
	}
	args := maps.Clone(st.values)
	maps.Copy(args, extra)
	req := st.request
	a.runPluginCommandContext(p, command, args, false, &req, st.spaces)
}

func (a *App) pluginPreviewView() {
	st := &a.pluginsUI.preview
	if !st.open {
		return
	}
	c := ui.Current()
	w, h := c.Size().Get().Width, c.Size().Get().Height
	a.spaceModal("plugin-preview", &st.open, func(t *ui.Theme) {
		ui.Column().Style(style.Width(min(980, w-t.Space(20))), style.Height(min(740, h-t.Space(20))), style.Gap(12)).Children(func() {
			title := i18n.T("插件预览")
			if st.preview != nil && st.preview.Title != "" {
				title = st.preview.Title
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Text(title).Style(style.Grow(1), style.FontSize(16))
				a.button("preview-close", i18n.T("关闭"), sbtnSecondary, false).OnClick(func() { st.open = false })
			})
			if st.preview != nil {
				p := st.preview
				ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.Gap(12)).Children(func() {
					ui.ScrollView().Style(style.Width(280), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
						ui.Column().Style(style.Gap(10)).Children(func() {
							for _, f := range p.Fields {
								ui.Column().Key("preview-field-" + f.ID).Style(style.Gap(4)).Children(func() {
									ui.Text(f.Title)
									if f.Description != "" {
										ui.Text(f.Description).Style(style.FontSize(12))
									}
									switch f.Type {
									case "bool":
										value, _ := st.values[f.ID].(bool)
										signal := ui.NewSignal(value)
										ui.Checkbox(signal, f.Title).Label(f.Title).OnChange(func() { st.values[f.ID] = signal.Peek() })
									case "select":
										value, _ := st.values[f.ID].(string)
										label := value
										labels := make([]string, len(f.Options))
										for i, o := range f.Options {
											labels[i] = o.Label
											if o.Value == value {
												label = o.Label
											}
										}
										signal := ui.NewSignal(label)
										ui.Select(signal, labels).Label(f.Title).OnChange(func() {
											for _, o := range f.Options {
												if o.Label == signal.Peek() {
													st.values[f.ID] = o.Value
													break
												}
											}
										})
									case "textarea":
										value, _ := st.values[f.ID].(string)
										signal := ui.NewSignal(value)
										ui.TextArea(signal).Lines(4, 8).Placeholder(f.Placeholder).Label(f.Title).OnChange(func() { st.values[f.ID] = signal.Peek() })
									default:
										value, _ := st.values[f.ID].(string)
										signal := ui.NewSignal(value)
										ui.TextInput(signal).Placeholder(f.Placeholder).Label(f.Title).OnChange(func() { st.values[f.ID] = signal.Peek() })
									}
								})
							}
						})
					})
					a.pluginPreviewHTML(p.HTML)
				})
				ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
					if p.RefreshCommand != "" {
						a.button("preview-refresh", i18n.T("刷新预览"), sbtnSecondary, false).OnClick(func() { a.runPreviewAction(p.RefreshCommand, nil) })
					}
					a.button("preview-copy", i18n.T("复制富文本"), sbtnSecondary, !slices.Contains(st.installed.Manifest.Permissions, plugin.PermClipboardWrite)).OnClick(func() {
						if err := a.writePluginClipboard(st.installed, plugin.Clipboard{HTML: p.HTML, Text: p.Text}); err != nil {
							a.notify("%v", err)
						}
					})
					a.button("preview-export", i18n.T("导出 HTML"), sbtnSecondary, false).OnClick(func() {
						name := p.Filename
						if name == "" {
							name = "preview.html"
						}
						a.savePluginFile(plugin.File{Name: name, MediaType: "text/html", Data: []byte(p.HTML)})
					})
					for i, action := range p.Actions {
						a.button(fmt.Sprintf("preview-action-%d", i), action.Title, sbtnPrimary, false).OnClick(func() { a.runPreviewAction(action.Command, action.Args) })
					}
				})
			}
			for i, f := range st.files {
				a.button(fmt.Sprintf("preview-file-%d", i), i18n.T("保存")+" "+f.Name, sbtnSecondary, false).OnClick(func() { a.savePluginFile(f) })
			}
		})
	})
}

func (a *App) pluginPreviewHTML(content string) {
	ui.DynamicOn(func() string { return content }, func(source string) {
		if a.win == nil {
			ui.Text(i18n.T("HTML 预览")).Style(style.Grow(1))
			return
		}
		wv, err := a.win.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Untrusted: true}})
		if err != nil {
			ui.Text(err.Error())
			return
		}
		ui.OnCleanup(func() { wv.Destroy() })
		wv.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
		wv.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
		wv.Page().LoadHTML(source, "")
		ui.WebView(wv).Style(style.Grow(1), style.MinWidth(0))
	})
}
