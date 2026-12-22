package app

import (
	"context"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/plugin"
)

// A value implementation is legal even when its fields cannot be compared.
type nonComparablePreviewInstance struct {
	values map[string]string
	invoke func() *plugin.Response
}

func (nonComparablePreviewInstance) Close() error { return nil }
func (i nonComparablePreviewInstance) Invoke(context.Context, plugin.Request) (*plugin.Response, error) {
	return i.invoke(), nil
}

func TestPluginPreviewNonComparableInstance(t *testing.T) {
	a, _, _ := setupPreviewTest(t)
	p := a.pluginsUI.preview.installed
	a.closePluginInstance(p.Manifest.ID)
	a.pluginsUI.startInstance = func(*plugin.Installed) (plugin.Instance, error) {
		return nonComparablePreviewInstance{values: map[string]string{"title": "value"}, invoke: func() *plugin.Response {
			return &plugin.Response{Preview: previewTestPayload()}
		}}, nil
	}
	a.runPluginCommand(p, "open", nil, false)
	if !a.pluginsUI.preview.open || a.pluginsUI.preview.preview.Title != "Article preview" {
		t.Fatal("non-comparable value instance did not open its preview")
	}
}

func TestPluginPreviewLateResponseAfterInstanceLifetime(t *testing.T) {
	for _, action := range []string{"disable", "restart", "close-all", "reinitialize"} {
		t.Run(action, func(t *testing.T) {
			a, _, _ := setupPreviewTest(t)
			p := a.pluginsUI.preview.installed
			a.closePluginInstance(p.Manifest.ID)
			entered := make(chan struct{})
			release := make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			inst := nonComparablePreviewInstance{values: map[string]string{}, invoke: func() *plugin.Response {
				close(entered)
				<-release // Deliberately ignore cancellation, like an already completed RPC.
				return &plugin.Response{Preview: previewTestPayload(), Files: []plugin.File{{Name: "late.zip", Data: []byte("late")}}}
			}}
			a.pluginsUI.startInstance = func(*plugin.Installed) (plugin.Instance, error) { return inst, nil }
			callbacks := make(chan func(), 1)
			a.runAsync = func(fn func()) { callbacks <- fn }
			a.search.async = true
			a.pluginsUI.sync = false
			a.runPluginCommand(p, "open", nil, false)
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("command did not start asynchronously")
			}
			switch action {
			case "disable":
				p.Enabled = false
				a.syncPluginInstances()
			case "restart":
				a.closePluginInstance(p.Manifest.ID)
			case "close-all":
				a.closePlugins()
			case "reinitialize":
				a.initPlugins()
			}
			if action != "disable" {
				// Even reusing the exact same value must start a new host lifetime.
				if _, err := a.ensurePluginInstance(p); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			select {
			case finish := <-callbacks:
				finish()
			case <-time.After(5 * time.Second):
				t.Fatal("late command did not complete")
			}
			if a.pluginsUI.preview.open || len(a.pluginsUI.preview.files) != 0 {
				t.Fatal("late response reopened preview or exposed export files")
			}
		})
	}
}
