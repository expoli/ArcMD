package app

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func validatePluginRegistryURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") {
		return errors.New("plugin registry must be an HTTPS URL without userinfo or fragment")
	}
	return nil
}

func (a *App) setPluginRegistryURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if err := validatePluginRegistryURL(raw); err != nil {
		return err
	}
	if a.prefs == nil || a.prefsBroken {
		return errors.New("preferences are unavailable")
	}
	next := *a.prefs
	next.PluginRegistryURL = raw
	if err := a.prefStore.Save(&next); err != nil {
		return err
	}
	*a.prefs = next
	s := &a.pluginsUI
	s.registryGeneration++
	s.catalogRevision++
	s.remoteCatalog = nil
	s.manualUpdates = nil
	s.updating = nil
	s.notifiedPermUpdate = nil
	s.registryLoaded, s.registryLoading = false, false
	s.registryErr = ""
	s.autoUpdateNext = time.Time{}
	// Source changes invalidate every prepared install callback, including local
	// archives, so its confirmation and busy state must be cleared together.
	s.install = pluginInstallState{}
	s.registryDraft, s.registryDraftReady = raw, true
	a.modelChanged()
	return nil
}

func (a *App) effectivePluginRegistryURL() string {
	if u := a.pluginRegistryURL(); u != "" {
		return u
	}
	return defaultPluginRegistryURL
}

func (a *App) pluginCatalogTitle() string {
	source := strings.TrimSpace(os.Getenv("ARCMD_PLUGIN_REGISTRY"))
	if source == "" && a.prefs != nil {
		source = a.prefs.PluginRegistryURL
	}
	if source == "" || source == defaultPluginRegistryURL {
		return i18n.T("官方插件")
	}
	return i18n.T("社区插件")
}

func (a *App) pluginRegistryControls() {
	if a.prefs == nil {
		return
	}
	if !a.pluginsUI.registryDraftReady {
		a.pluginsUI.registryDraft = a.prefs.PluginRegistryURL
		a.pluginsUI.registryDraftReady = true
	}
	ui.Column().Key("plugin-registry-settings").Style(style.Gap(6), style.Margin(4, 8), style.NoShrink(true)).Children(func() {
		ui.Text(i18n.T("插件目录地址")).Style(style.FontSize(12))
		a.textInput(&a.pluginsUI.registryDraft).Placeholder(defaultPluginRegistryURL).Key("plugin-registry-url").Label(i18n.T("插件目录地址")).Style(style.Height(30))
		ui.Row().Style(style.Gap(8)).Children(func() {
			a.pluginGlassButton("plugin-registry-save", i18n.T("保存目录地址"), i18n.T("保存目录地址"), false).OnClick(func() {
				if err := a.setPluginRegistryURL(a.pluginsUI.registryDraft); err != nil {
					a.notify("保存插件目录失败：%v", err)
					return
				}
				a.fetchPluginRegistry(true)
			})
			a.pluginGlassButton("plugin-registry-reset", i18n.T("恢复官方默认"), i18n.T("恢复官方默认"), false).OnClick(func() {
				if err := a.setPluginRegistryURL(""); err != nil {
					a.notify("保存插件目录失败：%v", err)
					return
				}
				a.fetchPluginRegistry(true)
			})
		})
		if strings.TrimSpace(os.Getenv("ARCMD_PLUGIN_REGISTRY")) != "" {
			ui.Text(i18n.T("环境变量 ARCMD_PLUGIN_REGISTRY 正在覆盖已保存的目录地址。")).Style(style.FontSize(11))
		}
	})
}

func (a *App) ctlPluginRegistry(raw []byte) (any, error) {
	var p struct {
		URL   *string `json:"url"`
		Reset bool    `json:"reset"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Reset && p.URL != nil {
		return nil, errors.New("url and reset are mutually exclusive")
	}
	if p.Reset || p.URL != nil {
		value := ""
		if p.URL != nil {
			value = *p.URL
		}
		if err := a.setPluginRegistryURL(value); err != nil {
			return nil, err
		}
	}
	saved := ""
	if a.prefs != nil {
		saved = a.prefs.PluginRegistryURL
	}
	return map[string]any{"url": saved, "effectiveURL": a.effectivePluginRegistryURL(), "environmentOverride": strings.TrimSpace(os.Getenv("ARCMD_PLUGIN_REGISTRY")) != ""}, nil
}
