// Package uimenu defines the shared appearance of menus drawn in the window.
package uimenu

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Panel returns the surface used for context menus and menu buttons.
func Panel(t *ui.Theme) s.Attr {
	white := s.RGB(255, 255, 255)
	black := s.RGB(0, 0, 0)
	var (
		tint     s.Color
		sheenTop s.Color
		sheenBot s.Color
		rimGrad  ui.LinearGradient
		shadow   s.Color
	)
	if t.Dark {
		// ui.Menu/PopoverMenuButton only accept style.Attr (no backdrop blur
		// Material), so keep the surface opaque to prevent underlying controls
		// from bleeding through.
		tint = s.RGB(44, 47, 56)
		sheenTop = white.Alpha(0.11)
		sheenBot = white.Alpha(0.01)
		rimGrad = ui.LinearGradient{
			Angle: 145,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.32), At: 0},
				{Color: white.Alpha(0.10), At: 0.48},
				{Color: white.Alpha(0.20), At: 1},
			},
		}
		shadow = black.Alpha(0.50)
	} else {
		tint = white
		sheenTop = white.Alpha(0.42)
		sheenBot = white.Alpha(0.06)
		rimGrad = ui.LinearGradient{
			Angle: 145,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.96), At: 0},
				{Color: t.Text.Alpha(0.10), At: 0.48},
				{Color: white.Alpha(0.76), At: 1},
			},
		}
		shadow = t.Text.Alpha(0.16)
	}
	return s.Of(s.MinWidth(188), s.Radius(14), s.Padding(6), s.Gap(2),
		s.Background(tint), ui.GradientFill(ui.LinearGradient{
			Angle: 135,
			Stops: []ui.GradientStop{
				{Color: sheenTop.Over(tint), At: 0},
				{Color: tint, At: .5},
				{Color: sheenBot.Over(tint), At: 1},
			},
		}), s.BorderWidth(1), ui.BorderGradient(rimGrad),
		s.Shadow(s.BoxShadow{Y: 14, Blur: 34, Spread: -6, Color: shadow}),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}}),
		s.Enter(s.Opacity(.9), s.Scale(.96)))
}

// HighlightPalette holds the fixed light or dark neutral highlight colors of
// every menu, independent of the active Space's accent color.
type HighlightPalette struct {
	Fill        s.Color // active row capsule
	OnFill      s.Color // active row label and icon
	OnFillMuted s.Color // active row shortcut, subtitle, trailing and chevron
	ParentFill  s.Color // softer capsule held on an open submenu's parent row
}

// Highlight returns the fixed neutral light/dark highlight palette for menus.
func Highlight(dark bool) HighlightPalette {
	if dark {
		return HighlightPalette{
			Fill:        s.RGBA(255, 255, 255, 0.14),
			OnFill:      s.RGB(245, 246, 248),
			OnFillMuted: s.RGBA(245, 246, 248, 0.64),
			ParentFill:  s.RGBA(255, 255, 255, 0.07),
		}
	}
	return HighlightPalette{
		Fill:        s.RGBA(24, 27, 34, 0.09),
		OnFill:      s.RGB(31, 35, 41),
		OnFillMuted: s.RGBA(31, 35, 41, 0.60),
		ParentFill:  s.RGBA(24, 27, 34, 0.045),
	}
}

// Context opens a styled menu at the pointer or focused element.
func Context(el ui.Element, build func(*ui.Menu)) {
	el.PopoverMenu(func(m *ui.Menu) {
		m.Style(Panel(ui.Current().Theme()))
		build(m)
	})
}
