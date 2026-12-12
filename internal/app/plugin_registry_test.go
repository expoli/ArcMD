package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func TestPluginRegistryLateResults(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefStore = prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	wireCloudSyncMock(t, a)
	a.search.async, a.pluginsUI.sync = true, false
	callbacks := make(chan func(), 4)
	a.runAsync = func(fn func()) { callbacks <- fn }
	a.pluginsUI.registryLoaded = false
	a.fetchPluginRegistry(true)
	var done func()
	select {
	case done = <-callbacks:
	case <-time.After(10 * time.Second):
		t.Fatal("catalog timeout")
	}
	if err := a.setPluginRegistryURL("https://example.com/new.json"); err != nil {
		t.Fatal(err)
	}
	done()
	if a.pluginsUI.registryLoaded || len(a.pluginsUI.remoteCatalog) != 0 {
		t.Fatal("old catalog applied")
	}
	listing := plugin.Listing{ID: "dev.example.stale", Version: "1.0.0"}
	called := false
	a.pluginsUI.install = pluginInstallState{open: true, downloading: true}
	a.preparePluginInstall(listing, []byte("invalid zip"), func([]byte, *plugin.StagedInstall, error) { called = true })
	select {
	case done = <-callbacks:
	case <-time.After(10 * time.Second):
		t.Fatal("prepare timeout")
	}
	if err := a.setPluginRegistryURL(""); err != nil {
		t.Fatal(err)
	}
	done()
	if called {
		t.Fatal("old install completion applied")
	}
	if a.pluginsUI.install.open || a.pluginsUI.install.downloading {
		t.Fatal("source switch left a local install dialog busy")
	}
}

func TestPluginRegistrySwitchRejectsDownloadedUpdate(t *testing.T) {
	t.Setenv("ARCMD_PLUGIN_REGISTRY", "")
	a, tt := libraryApp(t)
	a.prefStore = prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	v2 := strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.2.3"`, 1)
	srv := newMockPluginRegistry(t, "", v2)
	man, archive, sum := buildMockPluginZip(t, testCloudSyncManifestJSON)
	installed, err := a.plugins.InstallArchive(archive, plugin.Listing{ID: man.ID, Version: man.Version, SHA256: sum})
	if err != nil {
		t.Fatal(err)
	}
	a.pluginsUI.httpClient = srv.Client()
	a.prefs.PluginRegistryURL = srv.URL + "/index.json"
	a.reloadPlugins()
	a.openPlugins()
	settle(tt)
	listing, ok := a.availablePluginUpdate(a.findInstalledPlugin(man.ID))
	if !ok {
		t.Fatal("missing catalog update")
	}
	a.search.async, a.pluginsUI.sync = true, false
	callbacks := make(chan func(), 1)
	a.runAsync = func(fn func()) { callbacks <- fn }
	a.prefs.AutoUpdatePlugins = true
	a.applyCatalogPluginUpdate(listing, true)
	var done func()
	select {
	case done = <-callbacks:
	case <-time.After(10 * time.Second):
		t.Fatal("download did not finish")
	}
	if err := a.setPluginRegistryURL("https://new.example/index.json"); err != nil {
		t.Fatal(err)
	}
	done()
	data, err := os.ReadFile(filepath.Join(installed.Dir, plugin.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var stored plugin.Manifest
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Version != man.Version || a.findInstalledPlugin(man.ID).Manifest.Version != man.Version {
		t.Fatalf("old catalog replaced the installed plugin: %s", stored.Version)
	}
	if a.isPluginUpdating(man.ID) {
		t.Fatal("source switch left the plugin busy")
	}
}

func TestPluginRegistrySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render registry controls")
	a, tt := libraryApp(t)
	wireCloudSyncMock(t, a)
	a.prefs.PluginRegistryURL = "https://github.com/expoli/arcmd-plugins/releases/download/catalog/index.json"
	a.openPlugins()
	tt.Resize(1240, 760)
	settle(tt)
	f, err := os.Create(filepath.Join(dir, "plugin-registry.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestPluginRegistryPreference(t *testing.T) {
	t.Setenv("ARCMD_PLUGIN_REGISTRY", "")
	a, _ := newTestApp(t)
	a.prefStore = prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	custom := "https://example.com/index.json"
	if a.effectivePluginRegistryURL() != defaultPluginRegistryURL {
		t.Fatal("missing default")
	}
	if err := a.setPluginRegistryURL(custom); err != nil {
		t.Fatal(err)
	}
	loaded, err := a.prefStore.Load()
	if err != nil || loaded.PluginRegistryURL != custom {
		t.Fatalf("persist: %+v, %v", loaded, err)
	}
	if a.pluginRegistryURL() != custom {
		t.Fatal("preference ignored")
	}
	t.Setenv("ARCMD_PLUGIN_REGISTRY", "https://env.example/index.json")
	if a.pluginRegistryURL() != "https://env.example/index.json" {
		t.Fatal("environment precedence")
	}
	a.pluginsUI.registryURL = "https://test.example/index.json"
	if a.pluginRegistryURL() != a.pluginsUI.registryURL {
		t.Fatal("test precedence")
	}
	a.pluginsUI.remoteCatalog = []plugin.Listing{{ID: "old"}}
	a.pluginsUI.manualUpdates = []plugin.Listing{{ID: "old"}}
	a.pluginsUI.registryLoading = true
	generation := a.pluginsUI.registryGeneration
	if err := a.setPluginRegistryURL(""); err != nil {
		t.Fatal(err)
	}
	if len(a.pluginsUI.remoteCatalog) != 0 || len(a.pluginsUI.manualUpdates) != 0 || a.pluginsUI.registryLoading || generation == a.pluginsUI.registryGeneration {
		t.Fatal("stale source state retained")
	}
	loaded, err = a.prefStore.Load()
	if err != nil || loaded.PluginRegistryURL != "" {
		t.Fatal("reset not persisted")
	}
}

func TestPluginRegistryInvalidDoesNotPersist(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefStore = prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	good := "https://example.com/index.json"
	if err := a.setPluginRegistryURL(good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://example.com/index.json", "https:///index.json", "https://user:pass@example.com/index.json", "https://example.com/index.json#x", "https://example.com/#", "https://:443/index.json", "garbage"} {
		if err := a.setPluginRegistryURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
		if a.prefs.PluginRegistryURL != good {
			t.Fatal("invalid input changed preferences")
		}
	}
	loaded, err := a.prefStore.Load()
	if err != nil || loaded.PluginRegistryURL != good {
		t.Fatal("invalid input changed disk")
	}
	a.prefsBroken = true
	if err := a.setPluginRegistryURL(""); err == nil {
		t.Fatal("overwrote broken preferences")
	}
}

func TestPluginRegistryControls(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefStore = prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	wireCloudSyncMock(t, a)
	a.openPlugins()
	settle(tt)
	if !tt.HasText("插件目录地址") {
		t.Fatalf("missing controls: %v", tt.Texts())
	}
	a.pluginsUI.registryDraft = "https://example.com/index.json"
	if err := tt.Click("保存目录地址"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.PluginRegistryURL != "https://example.com/index.json" {
		t.Fatal("save control did not persist")
	}
	if err := tt.Click("恢复官方默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.PluginRegistryURL != "" {
		t.Fatal("reset control did not persist")
	}
}
