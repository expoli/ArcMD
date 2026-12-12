package uimenu

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPanelOpaqueOverUnderlyingContent(t *testing.T) {
	red := s.RGB(255, 0, 0)
	for _, tc := range []struct {
		name  string
		theme *ui.Theme
		wantR uint8
		maxR  uint8
	}{
		{"light", ui.LightTheme(), 255, 255},
		{"dark", ui.DarkTheme(), 0, 70},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := ui.NewTester(func() {
				ui.Themed(tc.theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(red)).Children(func() {
					ui.Column().Style(s.Padding(20)).Children(func() {
						ui.Button("Open").PopoverMenuButton(func(m *ui.Menu) {
							m.Item("First")
							m.Item("Second")
						}, ui.PopoverMenuButtonOptions{
							Panel: Panel(ui.Current().Theme()),
						})
					})
				})
			}, 400, 300)

			tt.Frame()
			tt.Click("Open")
			tt.Advance(time.Second)

			r, ok := tt.Find("First")
			if !ok {
				t.Fatal("menu item First not found")
			}
			// Sample the 2px gap right below the first menu item: this hits the
			// menu panel's own surface directly over the red backdrop.
			px := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H+1))
			if tc.name == "light" {
				if px.R != 255 || px.G != 255 || px.B != 255 {
					t.Fatalf("light panel leaked backdrop: got rgba(%d,%d,%d,%d), want opaque white", px.R, px.G, px.B, px.A)
				}
			} else {
				if px.R > tc.maxR {
					t.Fatalf("dark panel leaked red backdrop: got rgba(%d,%d,%d,%d)", px.R, px.G, px.B, px.A)
				}
			}
		})
	}
}
