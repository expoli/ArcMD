package app

import (
	_ "embed"
	"runtime"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo"
)

//go:embed assets/tray-icon.png
var trayIconPNG []byte

// trayEnabledFor reports whether goos should maintain a system tray icon
// under the current preferences.
func (a *App) trayEnabledFor(goos string) bool {
	return goos != "darwin" && (a.prefs == nil || !a.prefs.HideTrayIcon)
}

// closeToTrayFor reports whether closing the main window on goos should hide
// it instead of quitting the application.
func (a *App) closeToTrayFor(goos string) bool {
	if goos == "darwin" {
		return true
	}
	if !a.trayEnabledFor(goos) || a.trayFailed {
		return false
	}
	return a.prefs == nil || a.prefs.EffectiveCloseBehavior() == prefs.CloseBehaviorTray
}

// syncTray creates, refreshes, or destroys the system tray icon to match the
// active preferences and interface language.
func (a *App) syncTray() {
	if a.win == nil {
		return
	}
	if !a.trayEnabledFor(runtime.GOOS) {
		a.destroyTray()
		return
	}
	if a.tray != nil {
		a.refreshTrayMenu()
		return
	}
	opts := mygo.TrayOptions{
		ID:      "arcmd",
		Icon:    trayIconPNG,
		ToolTip: "ArcMD",
	}
	if runtime.GOOS == "linux" {
		opts.Menu = a.buildTrayMenu()
	}
	tray, err := mygo.NewTray(opts)
	if err != nil {
		a.trayFailed = true
		return
	}
	a.trayFailed = false
	a.tray = tray
	tray.OnClick(func() {
		a.activateFromTray()
	})
	if runtime.GOOS != "linux" {
		tray.OnRightClick(func() {
			if a.tray == nil {
				return
			}
			a.tray.SetMenu(a.buildTrayMenu())
			a.tray.PopUpMenu()
			a.tray.SetMenu(nil)
		})
	}
}

// refreshTrayMenu updates the persistent tray menu on platforms where the panel
// reads menu state asynchronously (Linux StatusNotifierItem / dbusmenu).
func (a *App) refreshTrayMenu() {
	if a.tray != nil && runtime.GOOS == "linux" {
		a.tray.SetMenu(a.buildTrayMenu())
	}
}

func (a *App) destroyTray() {
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	a.trayFailed = false
}

func (a *App) mainWindowVisible() bool {
	return a.win != nil && a.win.IsVisible() && !a.win.IsMinimized()
}

func (a *App) buildTrayMenu() *mygo.Menu {
	toggleItem := &mygo.MenuItem{
		Label: i18n.T("显示主窗口"),
		Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activateFromTray()
		},
	}
	if a.mainWindowVisible() {
		toggleItem = &mygo.MenuItem{
			Label: i18n.T("隐藏到托盘"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.hideMainFromTray()
			},
		}
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		toggleItem,
		{
			Label: i18n.T("新建文档"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.activateFromTray()
				if a.win != nil {
					a.win.Update(func() { a.newDoc(a.currentDir()) })
				}
			},
		},
		mygo.Separator(),
		{
			Label: i18n.T("设置…"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.activateFromTray()
				if a.win != nil {
					a.win.Update(func() { a.openSettings(tabGeneral) })
				}
			},
		},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
}

func (a *App) activateFromTray() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		a.showMainWindow()
	})
}

func (a *App) hideMainFromTray() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		a.hideMain(a.win)
	})
}
