package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type previewTestInstance struct {
	requests []plugin.Request
	spaces   [][]plugin.SpaceInfo
}

func (i *previewTestInstance) Close() error { return nil }
func (i *previewTestInstance) Invoke(ctx context.Context, r plugin.Request) (*plugin.Response, error) {
	i.requests = append(i.requests, r)
	i.spaces = append(i.spaces, plugin.SpaceServiceFromContext(ctx).ListSpaces())
	preview := previewTestPayload()
	if r.Command == "refresh" {
		preview.Title = "Refreshed article"
		preview.Values = r.Args
	}
	return &plugin.Response{Preview: preview, Files: []plugin.File{{Name: "bundle.zip", MediaType: "application/zip", Data: []byte("offline zip fixture")}}}, nil
}
func previewTestPayload() *plugin.Preview {
	return &plugin.Preview{Title: "Article preview", HTML: `<style>p {color:red}</style><p>Hello preview</p>`, Text: "Hello preview", Filename: "article.html", RefreshCommand: "refresh", Fields: []plugin.SettingField{{ID: "theme", Title: "Theme", Type: "select", Default: "clean", Options: []plugin.SettingOption{{Value: "clean", Label: "Clean"}, {Value: "warm", Label: "Warm"}}}, {ID: "title", Title: "Title", Type: "string", Default: "Article"}, {ID: "css", Title: "CSS", Type: "textarea"}, {ID: "cover", Title: "Cover", Type: "bool"}}, Actions: []plugin.PreviewAction{{Title: "Prepare export", Command: "prepare", Args: map[string]any{"mode": "draft"}}}}
}
func setupPreviewTest(t *testing.T) (*App, *ui.Tester, *previewTestInstance) {
	a, tt := newTestApp(t)
	inst := &previewTestInstance{}
	p := &plugin.Installed{Enabled: true, Manifest: &plugin.Manifest{ID: "dev.test.preview", Name: "Preview", Runtime: plugin.RuntimeWASM, Permissions: []plugin.Permission{plugin.PermUIPanel, plugin.PermClipboardWrite, plugin.PermDocumentRead}, Contributes: plugin.Contributes{Commands: []plugin.Command{{ID: "open"}, {ID: "refresh"}, {ID: "prepare"}}}}}
	a.installed = append(a.installed, p)
	a.pluginsUI.startInstance = func(*plugin.Installed) (plugin.Instance, error) { return inst, nil }
	req := plugin.Request{ActiveSpace: "original-space", Document: &plugin.DocumentContext{Path: "original.md", Text: "Original article"}}
	a.runPluginCommandContext(p, "open", nil, false, &req)
	settle(tt)
	return a, tt, inst
}
func TestPluginPreviewNativeInteraction(t *testing.T) {
	a, tt, inst := setupPreviewTest(t)
	if !tt.HasText("Article preview") {
		t.Fatalf("preview did not open: %v", tt.Texts())
	}
	if err := tt.Click("CSS"); err != nil {
		t.Fatal(err)
	}
	tt.Type("p { color: blue; }")
	tt.Frame()
	if err := tt.Click("Cover"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Active document changes cannot affect the captured request.
	a.doc = nil
	a.state.Spaces[0].Name = "Changed space"
	if err := tt.Click("刷新预览"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Refreshed article") {
		t.Fatal("refresh did not replace the rendered preview")
	}
	if inst.spaces[0][0].Name != inst.spaces[len(inst.spaces)-1][0].Name {
		t.Fatal("space service snapshot changed")
	}
	got := inst.requests[len(inst.requests)-1]
	if got.Command != "refresh" || got.Args["css"] != "p { color: blue; }" || got.Args["cover"] != true {
		t.Fatalf("refresh args: %#v", got)
	}
	if got.ActiveSpace != "original-space" || got.Document == nil || got.Document.Path != "original.md" || got.Document.Text != "Original article" {
		t.Fatalf("context changed: %#v", got)
	}
	if err := tt.Click("Prepare export"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	got = inst.requests[len(inst.requests)-1]
	if got.Command != "prepare" || got.Args["mode"] != "draft" || got.Document.Path != "original.md" {
		t.Fatalf("action: %#v", got)
	}
	var clip transfer.Data
	a.pluginsUI.preview.writeClipboard = func(data transfer.Data) error { clip = data; return nil }
	if err := tt.Click("复制富文本"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	html, err := clip.Read(transfer.HTML)
	if err != nil || !strings.Contains(string(html), "Hello preview") {
		t.Fatalf("HTML clipboard: %s %v", html, err)
	}
	text, err := clip.Read(transfer.Text)
	if err != nil || string(text) != "Hello preview" {
		t.Fatalf("plain clipboard: %s %v", text, err)
	}
	dir := t.TempDir()
	saves := 0
	a.pluginsUI.preview.saveDialog = func(name string, done func(string)) { saves++; done(filepath.Join(dir, name)) }
	if err := tt.Click("导出 HTML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	data, err := os.ReadFile(filepath.Join(dir, "article.html"))
	if err != nil || !strings.Contains(string(data), "Content-Security-Policy") {
		t.Fatalf("HTML export: %v", err)
	}
	if err := tt.Click("保存 bundle.zip"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	data, err = os.ReadFile(filepath.Join(dir, "bundle.zip"))
	if err != nil || string(data) != "offline zip fixture" || saves != 2 {
		t.Fatalf("file export: %s %v", data, err)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pluginsUI.preview.open {
		t.Fatal("preview remained open")
	}
}
func TestPluginPreviewDisableClosesPanel(t *testing.T) {
	a, tt, inst := setupPreviewTest(t)
	p := a.pluginsUI.preview.installed
	p.Enabled = false
	a.syncPluginInstances()
	settle(tt)
	if a.pluginsUI.preview.open || tt.HasText("Article preview") {
		t.Fatal("disabled plugin retained its preview")
	}
	before := len(inst.requests)
	a.runPreviewAction("refresh", nil)
	if len(inst.requests) != before {
		t.Fatal("disabled preview invoked a command")
	}
}

func TestPluginPreviewSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render preview")
	_, tt, _ := setupPreviewTest(t)
	f, err := os.Create(filepath.Join(dir, "plugin-preview.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
