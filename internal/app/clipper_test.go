package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/clipper"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

type stubClipAIProvider struct {
	reply string
	err   error
	got   agent.Request
}

func (s *stubClipAIProvider) Complete(ctx context.Context, req agent.Request, onDelta func(agent.Delta)) (agent.Response, error) {
	s.got = req
	if s.err != nil {
		return agent.Response{}, s.err
	}
	return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: s.reply}}, nil
}

func mustMarshalClipParams(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestClipEndToEndContextUploadSaveCheckURLAndAI(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()

	// Create a folder and a database inside the active Space.
	if err := os.MkdirAll(filepath.Join(sp.Root, "Reading"), 0o755); err != nil {
		t.Fatal(err)
	}
	db := database.NewDefault("稍后阅读", database.SourceConfig{Type: database.SourceFolder, Dir: "Reading/Clips"})
	db.Properties = append(db.Properties,
		database.Property{ID: "prop_clip_url", Key: "url", Name: "来源", Type: database.PropURL},
		database.Property{ID: "prop_clip_stage", Key: "stage", Name: "进度", Type: database.PropSelect, Options: []database.SelectOption{{ID: "opt_todo", Name: "待精读", Color: "blue"}}},
		database.Property{ID: "prop_clip_topics", Key: "topics", Name: "主题", Type: database.PropMultiSelect},
	)
	dbRel := "Reading/稍后阅读.db.md"
	dbFull, err := vault.Resolve(sp.Root, dbRel)
	if err != nil {
		t.Fatal(err)
	}
	dbText, err := database.EncodeDatabaseMarkdown(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbFull, []byte(dbText), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. clip.ping
	pingAny, err := a.handleControl(ControlRequest{Action: "clip.ping"})
	if err != nil {
		t.Fatalf("clip.ping: %v", err)
	}
	ping := pingAny.(map[string]any)
	if ping["protocol"] != clipper.ProtocolVersion || ping["hostName"] != clipper.HostName {
		t.Fatalf("unexpected clip.ping result: %+v", ping)
	}

	// 2. clip.context returns spaces, folders, and database schemas.
	ctxAny, err := a.handleControl(ControlRequest{Action: "clip.context"})
	if err != nil {
		t.Fatalf("clip.context: %v", err)
	}
	ctxJSON, _ := json.Marshal(ctxAny)
	if !strings.Contains(string(ctxJSON), `"Reading"`) || !strings.Contains(string(ctxJSON), `"稍后阅读"`) || !strings.Contains(string(ctxJSON), `"待精读"`) {
		t.Fatalf("clip.context missing expected folder/database schema: %s", ctxJSON)
	}

	// 3. clip.upload_asset writes PNG atomically under Reading/assets/ and returns relative URL.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	assetAny, err := a.handleControl(ControlRequest{
		Action: "clip.upload_asset",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":      sp.ID,
			"docDir":     "Reading",
			"filename":   "diagram.jpg", // extension should normalize to .png from magic bytes
			"mimeType":   "image/png",
			"dataBase64": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
		}),
	})
	if err != nil {
		t.Fatalf("clip.upload_asset: %v", err)
	}
	assetRes := assetAny.(map[string]any)
	relURL, _ := assetRes["relUrl"].(string)
	if !strings.HasPrefix(relURL, "assets/") || !strings.HasSuffix(relURL, ".png") {
		t.Fatalf("unexpected relUrl: %q (%+v)", relURL, assetRes)
	}
	storedFull, err := vault.Resolve(sp.Root, assetRes["storedPath"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(storedFull); err != nil {
		t.Fatalf("uploaded asset missing on disk: %v", err)
	}

	// 4. clip.save (create) creates note with frontmatter source URL and localized image.
	clipURL := "https://mp.weixin.qq.com/s/arcmd-test?utm_source=wechat&id=42#top"
	saveAny, err := a.handleControl(ControlRequest{
		Action: "clip.save",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":   sp.ID,
			"mode":    "create",
			"dir":     "Reading",
			"title":   "Web Clipper: Native Test / Demo",
			"content": "# Web Clipper Demo\n\n![diagram](" + relURL + ")\n",
			"cover":   relURL,
			"frontmatter": map[string]any{
				"source": clipURL,
				"tags":   []string{"clipper", "go"},
			},
			"open": true,
		}),
	})
	if err != nil {
		t.Fatalf("clip.save create: %v", err)
	}
	saveRes := saveAny.(map[string]any)
	createdPath := saveRes["path"].(string)
	if !strings.HasPrefix(createdPath, "Reading/") {
		t.Fatalf("expected note under Reading/, got %q", createdPath)
	}

	// 5. clip.save (database) adds a typed record to 稍后阅读.db.md.
	dbSaveAny, err := a.handleControl(ControlRequest{
		Action: "clip.save",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":   sp.ID,
			"mode":    "database",
			"path":    dbRel,
			"title":   "Database Clipped Article",
			"content": "Clipped database body.",
			"fields": map[string]any{
				"url":    "https://mp.weixin.qq.com/s/arcmd-test?id=42",
				"stage":  "待精读",
				"topics": []string{"Go", "架构"},
			},
		}),
	})
	if err != nil {
		t.Fatalf("clip.save database: %v", err)
	}
	if dbSaveAny.(map[string]any)["recordId"] == "" {
		t.Fatalf("expected non-empty recordId: %+v", dbSaveAny)
	}

	// 6. clip.check_url detects BOTH the created Markdown note and the database record (ignoring utm_source/fragment).
	checkAny, err := a.handleControl(ControlRequest{
		Action: "clip.check_url",
		Params: mustMarshalClipParams(t, map[string]any{
			"url": "https://mp.weixin.qq.com/s/arcmd-test?id=42&fbclid=abc",
		}),
	})
	if err != nil {
		t.Fatalf("clip.check_url: %v", err)
	}
	checkRes := checkAny.(map[string]any)
	matches := checkRes["matches"].([]clipURLMatch)
	if len(matches) != 2 {
		t.Fatalf("expected 2 URL matches (doc + database), got %d: %+v", len(matches), matches)
	}

	// 7. clip.save (daily top & append bottom)
	if _, err := a.handleControl(ControlRequest{
		Action: "clip.save",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":         sp.ID,
			"mode":          "daily",
			"dailyPosition": "top",
			"content":       "> First clipped highlight",
		}),
	}); err != nil {
		t.Fatalf("clip.save daily: %v", err)
	}
	if _, err := a.handleControl(ControlRequest{
		Action: "clip.save",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":          sp.ID,
			"mode":           "append",
			"path":           createdPath,
			"appendPosition": "bottom",
			"content":        "## Appended Note\n\nExtra context.",
		}),
	}); err != nil {
		t.Fatalf("clip.save append: %v", err)
	}
	updated, err := readFile(sp, createdPath)
	if err != nil || !strings.Contains(updated, "Appended Note") {
		t.Fatalf("appended text missing: %v\n%s", err, updated)
	}

	// 8. clip.ai reuses ArcMD's configured AI settings and parses JSON reply cleanly.
	a.prefs.AI.Provider = "openai"
	a.prefs.AI.Model = "gpt-4.1-mini"
	a.qa.keyRead = true
	a.qa.key = "sk-test-clipper"
	stub := &stubClipAIProvider{
		reply: "```json\n{\"summary\":\"Native Go editor summary.\",\"tags\":[\"#Go\",\"NativeUI\",\"go\"]}\n```",
	}
	a.qa.provider = func(agent.Settings) agent.Provider { return stub }
	aiAny, err := a.handleClipAIAsync(context.Background(), mustMarshalClipParams(t, map[string]any{
		"title":   "Native Go Editor",
		"url":     clipURL,
		"content": "Full article text about pure Go native Markdown editing.",
		"mode":    "both",
	}))
	if err != nil {
		t.Fatalf("handleClipAIAsync: %v", err)
	}
	aiRes := aiAny.(map[string]any)
	if aiRes["summary"] != "Native Go editor summary." {
		t.Fatalf("unexpected AI summary: %+v", aiRes)
	}
	tags := aiRes["tags"].([]string)
	if len(tags) != 2 || tags[0] != "Go" || tags[1] != "NativeUI" {
		t.Fatalf("unexpected deduplicated AI tags: %+v", tags)
	}

	// 9. Settings › AI renders the Web Clipper section cleanly.
	a.openSettings(tabAI)
	tt.Frame()
	if !tt.HasText("浏览器剪藏 (Web Clipper)") || !tt.HasText("一键安装连接") {
		t.Fatalf("expected Web Clipper section in Settings › AI: %v", tt.Texts())
	}

	// 10. Clipped colored highlights import into ArcMD with native Highlight colors (not text color).
	hlDoc := editor.ImportMarkdown("> <mark>Yellow note</mark>\n\n> <mark style=\"background-color:#D8E4FF\" data-highlight=\"light-blue\">Blue note</mark>\n")
	if len(hlDoc.Blocks) != 2 {
		t.Fatalf("expected 2 highlight quote blocks, got %d", len(hlDoc.Blocks))
	}
	if got := hlDoc.Blocks[0].Runs[0].Style.Highlight; got != "light-yellow" {
		t.Fatalf("yellow mark highlight = %q, want light-yellow", got)
	}
	if got := hlDoc.Blocks[1].Runs[0].Style; got.Highlight != "light-blue" || got.Color != "" {
		t.Fatalf("blue mark style = %+v, want Highlight=light-blue Color=''", got)
	}
}

func TestClipAssetPathsDedupAndDatabaseCover(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()

	if err := os.MkdirAll(filepath.Join(sp.Root, "Reading"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 1. Default SourceFolder database (empty Dir -> Reading/稍后阅读).
	defaultDB := database.NewDefault("稍后阅读", database.SourceConfig{Type: database.SourceFolder})
	defaultDBRel := "Reading/稍后阅读.db.md"
	defaultDBText, err := database.EncodeDatabaseMarkdown(defaultDB, nil)
	if err != nil {
		t.Fatal(err)
	}
	defaultDBFull, err := vault.Resolve(sp.Root, defaultDBRel)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defaultDBFull, []byte(defaultDBText), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Custom SourceFolder database (Dir: Reading/CustomItems).
	customDB := database.NewDefault("自定义库", database.SourceConfig{Type: database.SourceFolder, Dir: "Reading/CustomItems"})
	customDBRel := "Reading/自定义库.db.md"
	customDBText, err := database.EncodeDatabaseMarkdown(customDB, nil)
	if err != nil {
		t.Fatal(err)
	}
	customDBFull, err := vault.Resolve(sp.Root, customDBRel)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customDBFull, []byte(customDBText), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// Verify clip.context returns dailyDir and each database's recordsDir.
	ctxAny, err := a.handleControl(ControlRequest{Action: "clip.context"})
	if err != nil {
		t.Fatalf("clip.context: %v", err)
	}
	ctxMap := ctxAny.(map[string]any)
	if got := ctxMap["dailyDir"]; got != "日记" {
		t.Fatalf("clip.context dailyDir = %v, want 日记", got)
	}
	spaces := ctxMap["spaces"].([]clipSpaceContext)
	if len(spaces) == 0 {
		t.Fatal("expected at least one space in clip.context")
	}
	gotRecordsDir := map[string]string{}
	for _, db := range spaces[0].Databases {
		gotRecordsDir[db.Path] = db.RecordsDir
	}
	if gotRecordsDir[defaultDBRel] != "Reading/稍后阅读" {
		t.Fatalf("default DB recordsDir = %q, want Reading/稍后阅读", gotRecordsDir[defaultDBRel])
	}
	if gotRecordsDir[customDBRel] != "Reading/CustomItems" {
		t.Fatalf("custom DB recordsDir = %q, want Reading/CustomItems", gotRecordsDir[customDBRel])
	}

	// Verify daily docDir uploads to 日记/assets and deduplicates byte-identical uploads.
	pngA := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R', 1}
	pngB := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R', 2}
	up1, err := a.handleControl(ControlRequest{
		Action: "clip.upload_asset",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":      sp.ID,
			"docDir":     "日记",
			"filename":   "cover.png",
			"mimeType":   "image/png",
			"dataBase64": base64.StdEncoding.EncodeToString(pngA),
		}),
	})
	if err != nil {
		t.Fatalf("upload 1: %v", err)
	}
	up1Map := up1.(map[string]any)
	if up1Map["storedPath"] != "日记/assets/cover.png" || up1Map["relUrl"] != "assets/cover.png" {
		t.Fatalf("unexpected daily asset upload: %+v", up1Map)
	}
	// Identical bytes must reuse cover.png instead of creating cover-2.png.
	up2, err := a.handleControl(ControlRequest{
		Action: "clip.upload_asset",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":      sp.ID,
			"docDir":     "日记",
			"filename":   "cover.png",
			"mimeType":   "image/png",
			"dataBase64": base64.StdEncoding.EncodeToString(pngA),
		}),
	})
	if err != nil {
		t.Fatalf("upload 2: %v", err)
	}
	if up2.(map[string]any)["storedPath"] != "日记/assets/cover.png" {
		t.Fatalf("identical upload should reuse cover.png, got %+v", up2)
	}
	// Different bytes with the same name must still allocate cover-2.png.
	up3, err := a.handleControl(ControlRequest{
		Action: "clip.upload_asset",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":      sp.ID,
			"docDir":     "日记",
			"filename":   "cover.png",
			"mimeType":   "image/png",
			"dataBase64": base64.StdEncoding.EncodeToString(pngB),
		}),
	})
	if err != nil {
		t.Fatalf("upload 3: %v", err)
	}
	if up3.(map[string]any)["storedPath"] != "日记/assets/cover-2.png" {
		t.Fatalf("different bytes should allocate cover-2.png, got %+v", up3)
	}

	// Verify database clip stores image under Reading/稍后阅读/assets and persists cover in record frontmatter.
	dbAsset, err := a.handleControl(ControlRequest{
		Action: "clip.upload_asset",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":      sp.ID,
			"docDir":     gotRecordsDir[defaultDBRel],
			"filename":   "hero.png",
			"mimeType":   "image/png",
			"dataBase64": base64.StdEncoding.EncodeToString(pngA),
		}),
	})
	if err != nil {
		t.Fatalf("db asset upload: %v", err)
	}
	dbAssetMap := dbAsset.(map[string]any)
	if dbAssetMap["storedPath"] != "Reading/稍后阅读/assets/hero.png" || dbAssetMap["relUrl"] != "assets/hero.png" {
		t.Fatalf("unexpected db asset upload: %+v", dbAssetMap)
	}
	dbSave, err := a.handleControl(ControlRequest{
		Action: "clip.save",
		Params: mustMarshalClipParams(t, map[string]any{
			"space":   sp.ID,
			"mode":    "database",
			"path":    defaultDBRel,
			"title":   "With Cover Record",
			"content": "![hero](assets/hero.png)\n",
			"cover":   "assets/hero.png",
		}),
	})
	if err != nil {
		t.Fatalf("clip.save database with cover: %v", err)
	}
	recMap := dbSave.(map[string]any)["record"].(map[string]any)
	recPath := recMap["path"].(string)
	if filepath.ToSlash(filepath.Dir(recPath)) != "Reading/稍后阅读" {
		t.Fatalf("record path = %q, want under Reading/稍后阅读", recPath)
	}
	recMD, err := readFile(sp, recPath)
	if err != nil || !strings.Contains(recMD, "cover: assets/hero.png") {
		t.Fatalf("database record frontmatter missing cover: err=%v\n%s", err, recMD)
	}
}

// Regression test for issue #262: clip.ai over the live loopback agent IPC
// endpoint must stream cleanly through real ChatCompletions and Responses
// providers without panicking on nil onDelta callbacks.
func TestClipAILiveIPCWithRealProviders(t *testing.T) {
	replyJSON := `{"summary":"Concise summary.","tags":["#Go","clipper"],"custom":"done"}`

	cases := []struct {
		name     string
		protocol string
		path     string
		sseBody  string
	}{
		{
			name:     "chat_completions",
			protocol: agent.ProtocolChat,
			path:     "/chat/completions",
			sseBody: strings.Join([]string{
				`data: {"choices":[{"delta":{"reasoning_content":"analyzing article"}}]}`,
				fmt.Sprintf(`data: {"choices":[{"delta":{"content":%q}}]}`, replyJSON[:24]),
				fmt.Sprintf(`data: {"choices":[{"delta":{"content":%q},"finish_reason":"stop"}]}`, replyJSON[24:]),
				`data: [DONE]`,
				"",
			}, "\n"),
		},
		{
			name:     "responses",
			protocol: agent.ProtocolResponses,
			path:     "/responses",
			sseBody: strings.Join([]string{
				`data: {"type":"response.reasoning_summary_text.delta","delta":"analyzing"}`,
				fmt.Sprintf(`data: {"type":"response.output_text.delta","delta":%q}`, replyJSON),
				`data: {"type":"response.completed","response":{"status":"completed"}}`,
				"",
			}, "\n"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, tc.sseBody)
			}))
			defer srv.Close()

			a, _ := newTestApp(t)
			a.prefs.AI.Provider = "custom"
			a.prefs.AI.BaseURL = srv.URL
			a.prefs.AI.Model = "deepseek-flash"
			a.prefs.AI.Protocol = tc.protocol
			a.qa.keyRead = true
			a.qa.key = "sk-test-live-ipc"
			if err := a.startAgentIPC(); err != nil {
				t.Fatalf("startAgentIPC: %v", err)
			}
			defer a.stopAgentIPC()

			resAny, live, err := ExecuteControl(context.Background(), a.cfg, ControlRequest{
				Action: "clip.ai",
				Params: mustMarshalClipParams(t, map[string]any{
					"title":   "T",
					"content": "hello world",
					"mode":    "both",
				}),
			})
			if err != nil {
				t.Fatalf("ExecuteControl(clip.ai): %v", err)
			}
			if !live {
				t.Fatal("expected clip.ai to execute over live IPC")
			}
			if gotPath != tc.path {
				t.Fatalf("provider hit %q, want %q", gotPath, tc.path)
			}
			res := resAny.(map[string]any)
			if res["summary"] != "Concise summary." || res["custom"] != "done" || res["model"] != "deepseek-flash" {
				t.Fatalf("unexpected clip.ai IPC result: %+v", res)
			}
			rawTags, ok := res["tags"].([]any)
			if !ok || len(rawTags) != 2 || rawTags[0] != "Go" || rawTags[1] != "clipper" {
				t.Fatalf("unexpected clip.ai IPC tags: %#v", res["tags"])
			}
		})
	}
}

func TestClipperSettingsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render Settings › AI Web Clipper")
	for _, variant := range []string{"light", "dark"} {
		t.Run(variant, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(960, 680)
			if variant == "dark" {
				tt.SetDark(true)
			}
			a.openSettings(tabAI)
			a.clipperTargets = []clipper.BrowserTarget{
				{ID: "chrome", Name: "Google Chrome", Detected: true, Installed: true},
				{ID: "edge", Name: "Microsoft Edge", Detected: true, Installed: true},
			}
			a.clipperChecked = true
			for range 4 {
				tt.Frame()
			}
			// Scroll the Settings › AI pane to the bottom so the Web Clipper card is centered in view.
			for range 8 {
				tt.Scroll(ui.Point{X: 560, Y: 360}, 0, 180)
			}
			for range 3 {
				tt.Frame()
			}
			file, err := os.Create(filepath.Join(dir, "settings-ai-clipper-"+variant+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
