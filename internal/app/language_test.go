package app

import (
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func TestEnglishInterface(t *testing.T) {
	a, tt := newTestApp(t)
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	tt.Frame()
	if _, ok := tt.AccessNamed("新建"); !ok {
		t.Fatal("Chinese by default")
	}
	a.openSettings(tabAppearance)
	tt.Frame()
	if err := tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	_, hasEN := tt.AccessNamed("New")
	_, hasZH := tt.AccessNamed("新建")
	if !i18n.English() || !hasEN || hasZH {
		t.Fatal("the interface shows English", tt.Texts())
	}
	saved, _ := (prefs.Store{Path: a.prefStore.Path}).Load()
	if saved.Language != "en" {
		t.Fatal("kept", saved.Language)
	}
	a.openSettings(tabShortcuts)
	tt.Frame()
	if !tt.HasText("Command Bar") || !tt.HasText("Today's Note") {
		t.Fatal("labels made at start follow the language", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	a.notify("保存 %s 失败。%v", "x", "y")
	tt.Frame()
	if !tt.HasText("Couldn't save x. y") {
		t.Fatal("messages too", tt.Texts())
	}
	if i18n.Pick([]string{"fr-FR", "zh-Hans-CN"}) != "zh-Hans" || i18n.Pick([]string{"de"}) != "en" {
		t.Fatal("system language")
	}
}

func TestTraditionalInterface(t *testing.T) {
	a, tt := newTestApp(t)
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	tt.Frame()
	a.openSettings(tabAppearance)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("繁體中文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("關閉"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	_, hasHant := tt.AccessNamed("新增")
	_, hasHans := tt.AccessNamed("新建")
	if !i18n.Traditional() || !hasHant || hasHans {
		t.Fatal("the interface shows Traditional Chinese", tt.Texts())
	}
	if _, ok := tt.AccessNamed("調整側邊欄寬度"); !ok {
		t.Fatal("the sidebar resize handle should follow the interface language")
	}
	saved, _ := (prefs.Store{Path: a.prefStore.Path}).Load()
	if saved.Language != "zh-Hant" {
		t.Fatal("kept", saved.Language)
	}
	a.notify("保存 %s 失败。%v", "x", "y")
	tt.Frame()
	if !tt.HasText("儲存 x 失敗。y") {
		t.Fatal("messages too", tt.Texts())
	}
	if i18n.Pick([]string{"zh-Hant-TW"}) != "zh-Hant" || i18n.Pick([]string{"zh-HK"}) != "zh-Hant" {
		t.Fatal("system language")
	}
	if htmlLang() != "zh-TW" || docxEastAsiaLang() != "zh-TW" || starterFile() != "從這裡開始.md" {
		t.Fatal("exports and new pages follow the language", htmlLang(), docxEastAsiaLang(), starterFile())
	}
	i18n.SetLanguage("en")
	if docxEastAsiaLang() != "zh-CN" {
		t.Fatal("Word keeps Simplified for East Asian text under English", docxEastAsiaLang())
	}
}
