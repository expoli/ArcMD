package app

import (
	"fmt"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
)

func TestPluginPreviewLongFormKeepsActionsVisible(t *testing.T) {
	for _, size := range [][2]float32{{1200, 760}, {760, 600}} {
		t.Run(fmt.Sprintf("%gx%g", size[0], size[1]), func(t *testing.T) {
			a, tt, inst := setupPreviewTest(t)
			tt.Resize(size[0], size[1])
			p := previewTestPayload()
			for i := 0; i < 10; i++ {
				p.Fields = append(p.Fields, plugin.SettingField{ID: fmt.Sprintf("extra-%d", i), Title: fmt.Sprintf("Extra %d", i), Type: "textarea"})
			}
			st := &a.pluginsUI.preview
			if err := a.applyPluginRichResponse(st.installed, st.request, &plugin.Response{Preview: p}); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			for _, name := range []string{"Article preview", "Theme", "刷新预览", "复制富文本", "导出 HTML", "Prepare export"} {
				r, ok := tt.Find(name)
				if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > size[0] || r.Y+r.H > size[1] {
					t.Fatalf("%s must remain visible at %v: found=%v rect=%+v", name, size, ok, r)
				}
			}
			before := len(inst.requests)
			if err := tt.Click("刷新预览"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if len(inst.requests) != before+1 || inst.requests[before].Command != "refresh" {
				t.Fatal("visible refresh action did not run")
			}
		})
	}
}
