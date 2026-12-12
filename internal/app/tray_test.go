package app

import (
	"runtime"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestCloseMainToTrayAndQuit(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			a, _ := newTestApp(t)
			if err := a.startAgentIPC(); err != nil {
				t.Fatalf("startAgentIPC: %v", err)
			}
			t.Cleanup(a.stopAgentIPC)

			w := &fakeMainWindow{}
			if a.closeMain(w, goos) {
				t.Fatalf("default closeMain(%s) should hide to tray", goos)
			}
			if w.hidden != 1 {
				t.Fatalf("expected window Hide once, got %d", w.hidden)
			}
			if a.agentIPC == nil {
				t.Fatal("hiding to tray must keep agentIPC alive")
			}

			// Minimized window is restored when activated from tray.
			w.minimized = true
			a.showMain(w)
			if w.restored != 1 || w.shown != 1 || w.focused != 1 || w.minimized {
				t.Fatalf("showMain did not restore+show+focus: %+v", w)
			}

			// Fullscreen exits before hiding.
			w.fullScreen = true
			if a.closeMain(w, goos) {
				t.Fatalf("fullscreen closeMain(%s) should leave fullscreen and hide", goos)
			}
			if !a.hideAfterFullScreen || w.fullScreen {
				t.Fatalf("expected hideAfterFullScreen=true and fullScreen=false, got hide=%v fs=%v", a.hideAfterFullScreen, w.fullScreen)
			}

			// CloseBehaviorQuit exits and stops IPC.
			a.prefs.CloseBehavior = prefs.CloseBehaviorQuit
			if !a.closeMain(w, goos) {
				t.Fatalf("closeMain(%s) with CloseBehaviorQuit should allow close", goos)
			}
			if a.agentIPC != nil {
				t.Fatal("closing with CloseBehaviorQuit must stop agentIPC")
			}
		})
	}

	t.Run("hide-tray-or-tray-failed-disables-close-to-tray", func(t *testing.T) {
		a, _ := newTestApp(t)
		a.prefs.HideTrayIcon = true
		if a.closeToTrayFor("linux") {
			t.Fatal("closeToTrayFor must be false when HideTrayIcon is true")
		}
		a.prefs.HideTrayIcon = false
		a.trayFailed = true
		if a.closeToTrayFor("linux") {
			t.Fatal("closeToTrayFor must be false when tray initialization failed")
		}
		if !a.closeToTrayFor("darwin") {
			t.Fatal("macOS Dock hide behavior must remain enabled")
		}
	})

	t.Run("quitting-overrides-close-to-tray", func(t *testing.T) {
		a, _ := newTestApp(t)
		if err := a.startAgentIPC(); err != nil {
			t.Fatalf("startAgentIPC: %v", err)
		}
		t.Cleanup(a.stopAgentIPC)

		w := &fakeMainWindow{}
		a.quitting = true
		if !a.closeMain(w, "linux") {
			t.Fatal("closeMain with quitting=true must exit instead of hiding")
		}
		if w.hidden != 0 || a.agentIPC != nil {
			t.Fatalf("unexpected state on quit: hidden=%d agentIPC=%v", w.hidden, a.agentIPC)
		}
	})
}

func TestNoAutosaveCloseToTrayKeepsEditsAndQuitPrompts(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	tt.Frame()
	focusDocument(a, tt)
	tt.Type(" Unsaved in tray.")
	tt.Frame()

	w := &fakeMainWindow{}
	if a.closeMain(w, "linux") {
		t.Fatal("expected close-to-tray to keep app open")
	}
	if w.hidden != 1 || a.unsaved.open {
		t.Fatalf("hide-to-tray should hide without unsaved prompt: hidden=%d prompt=%v", w.hidden, a.unsaved.open)
	}
	if !a.doc.dirty() {
		t.Fatal("hiding to tray with NoAutosave must preserve dirty edits in memory")
	}

	// Explicit quit still prompts and persists on Save.
	a.quitting = true
	if a.closeMain(w, "linux") {
		t.Fatal("expected unsaved prompt on explicit quit")
	}
	tt.Frame()
	if !a.unsaved.open {
		t.Fatal("expected unsaved prompt when quitting")
	}
	// Simulate MyGo OnQuitCanceled clearing a.quitting while modal is open.
	a.quitting = false
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	disk, err := vault.Read(root(a), a.doc.rel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(disk, "Unsaved in tray.") {
		t.Fatalf("expected Save after quit prompt to write edits, got %q", disk)
	}
	if !a.quitting {
		t.Fatal("expected retryCloseMain to preserve quitting intent after Save")
	}
}

func TestSettingsTrayControls(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("tray settings are shown on Linux and Windows")
	}
	a, tt := newTestApp(t)
	tt.Frame()
	a.openSettings(tabGeneral)
	tt.Frame()
	scrollSettingsTo(t, tt, "显示系统托盘图标")

	if !tt.HasText("窗口与托盘") || !tt.HasText("关闭主窗口时最小化到托盘") {
		t.Fatalf("missing tray settings rows: %q", tt.Texts())
	}

	if err := tt.Click("关闭主窗口时最小化到托盘"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.CloseBehavior != prefs.CloseBehaviorQuit {
		t.Fatalf("CloseBehavior = %q, want %q", a.prefs.CloseBehavior, prefs.CloseBehaviorQuit)
	}

	if err := tt.Click("显示系统托盘图标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.prefs.HideTrayIcon {
		t.Fatal("expected HideTrayIcon=true after clicking toggle")
	}
	if tt.HasText("关闭主窗口时最小化到托盘") {
		t.Fatal("close-to-tray row should hide when tray icon is turned off")
	}

	saved, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !saved.HideTrayIcon || saved.CloseBehavior != prefs.CloseBehaviorQuit {
		t.Fatalf("persisted prefs = %+v", saved)
	}
}
