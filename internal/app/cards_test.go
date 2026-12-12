package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func writeSamplePNG(t *testing.T, dst string, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 160, 110))
	for y := 0; y < 110; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8((int(c.R) + x/2) % 256),
				G: uint8((int(c.G) + y/2) % 256),
				B: c.B,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCardAssetsResolveAfterConversionAndCrossSpaceInsertion(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	other := a.state.Get(addSpace(t, a, "Images", nil))
	card, _, err := cards.Save(sp.Root, cards.Card{Title: "Figure", SpaceID: sp.ID, Body: "![图](assets/sample.png)", Source: cards.Source{Kind: cards.SourceDoc, Path: "引用.md"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "卡片/assets/sample.png", "original image"); err != nil {
		t.Fatal(err)
	}
	a.refreshCards()
	for _, room := range []*space.Space{sp, other} {
		for rel, data := range map[string]string{"notes/target.md": "", "notes/assets/sample.png": "other image", "引用.md": room.Name} {
			if err := vault.Write(room.Root, rel, data); err != nil {
				t.Fatal(err)
			}
		}
		a.openAnywhere(room.ID, "notes/target.md")
		tt.Frame()
		a.insertCardIntoActiveDoc(card, false)
		d := a.doc
		b := d.ed.Doc.Blocks[0]
		copy, ok := a.resolveCardByRef(d, b.URL)
		if !ok {
			t.Fatalf("unresolved embed %q", b.URL)
		}
		if room != sp && copy.ID == card.ID {
			t.Error("an independent cross-space copy retained the original card ID")
		}
		a.convertCardEmbedToPlain(d, b.ID, b.URL)
		img := d.ed.Doc.Blocks[0]
		full, err := resolveSpaceImage(room, d.rel, img.URL)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(full)
		if err != nil || string(data) != "original image" {
			t.Errorf("converted image in %s = %q (%s), %v", room.Name, data, img.URL, err)
		}
		if room != sp {
			a.openCardSource(copy)
			tt.Frame()
			if a.doc.space != sp || a.doc.rel != "引用.md" {
				t.Fatal("opening the copy's source navigated to the wrong space")
			}
			if related := a.relatedCardsForDoc(a.doc); len(related) != 2 {
				t.Errorf("the original document shows %d related cards, want both copies", len(related))
			}
		}
	}
}

func TestCardCropPublishesOnlyInChosenSpace(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	other := a.state.Get(addSpace(t, a, "Clippings", nil))
	pdf := &document{space: sp, rel: "Books/source.pdf"}
	a.openCreateCardFromPDFCrop(pdf, []byte("captured pixels"), "excerpt", 2)
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	a.openCreateCardFromPDFCrop(pdf, []byte("captured pixels"), "excerpt", 2)
	a.cardModal.spaceID = other.ID
	if !a.saveCardModal() {
		t.Fatal("save crop in another space")
	}
	if _, err := os.Stat(filepath.Join(sp.Root, cards.DirName, "assets")); !os.IsNotExist(err) {
		t.Errorf("draft left attachments in the initial space: %v", err)
	}
	found := a.cardIndex.ForSource(sp.ID, cards.SourcePDF, pdf.rel)
	if len(found) != 1 || found[0].SpaceID != other.ID || found[0].Source.Locator != "page=3" {
		t.Fatalf("saved crop origin = %+v", found)
	}
	full, err := resolveSpaceImage(other, found[0].RelPath, found[0].CoverImage)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(full); err != nil || string(got) != "captured pixels" {
		t.Fatalf("saved crop image = %q, %v", got, err)
	}
}

func TestCrossSpaceInsertionFailureKeepsDocumentAndExistingAssets(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	other := a.state.Get(addSpace(t, a, "Target", nil))
	card, _, err := cards.Save(sp.Root, cards.Card{Title: "Pictures", SpaceID: sp.ID,
		Body: "![](assets/keep.png)\n\n![](assets/new.png)\n\n![](assets/missing.png)"})
	if err != nil {
		t.Fatal(err)
	}
	for _, asset := range []string{"keep.png", "new.png"} {
		if err := vault.Write(sp.Root, "卡片/assets/"+asset, asset); err != nil {
			t.Fatal(err)
		}
	}
	if err := vault.Write(other.Root, "卡片/assets/keep.png", "keep.png"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(other.Root, "target.md", "untouched"); err != nil {
		t.Fatal(err)
	}
	a.openAnywhere(other.ID, "target.md")
	tt.Frame()
	before := editor.ExportMarkdown(a.doc.ed.Doc)
	a.insertCardIntoActiveDoc(card, false)
	if got := editor.ExportMarkdown(a.doc.ed.Doc); got != before {
		t.Errorf("insertion left a dangling embed: %q", got)
	}
	files, err := os.ReadDir(filepath.Join(other.Root, cards.DirName, "assets"))
	if err != nil || len(files) != 1 || files[0].Name() != "keep.png" {
		t.Fatalf("partial copy changed assets: %v, %v", files, err)
	}
}

func TestExternalCardEditRefreshesLibraryAndKeepsModalDraft(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	card, _, err := cards.Save(sp.Root, cards.Card{Title: "Local", Body: "old body", SpaceID: sp.ID})
	if err != nil {
		t.Fatal(err)
	}
	a.openCardsLibrary()
	a.openCardModal(card, false)
	a.cardModal.body = "draft"
	card.Body = "edited externally"
	if err := vault.Write(sp.Root, card.RelPath, cards.Format(card)); err != nil {
		t.Fatal(err)
	}
	a.filesChanged(sp.ID, []mygo.FileEvent{{Path: card.RelPath, Op: mygo.FileWrite}})
	tt.Frame()
	if got := a.cardIndex.Query(cards.Filter{Query: "externally"}); len(got) != 1 {
		t.Error("disk edit was not reflected in the open card index")
	}
	if a.saveCardModal() || !a.cardModal.open || a.cardModal.body != "draft" {
		t.Error("saving a stale modal overwrote the external edit or discarded the draft")
	}
	raw, _ := vault.Read(sp.Root, card.RelPath)
	if !strings.Contains(raw, "edited externally") {
		t.Error("on-disk card content was overwritten")
	}
}

func TestOpenCardDocumentFollowsModalRename(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	card, _, err := cards.Save(sp.Root, cards.Card{Title: "Before", SpaceID: sp.ID, Body: "first"})
	if err != nil {
		t.Fatal(err)
	}
	a.openIn(sp, card.RelPath)
	tt.Frame()
	a.openCardModal(card, false)
	a.cardModal.title, a.cardModal.body = "After", "updated"
	if !a.saveCardModal() || a.doc.rel != "卡片/After.md" || !strings.Contains(editor.ExportMarkdown(a.doc.ed.Doc), "updated") {
		t.Fatal("the open Markdown document did not follow the saved card")
	}
	updated, ok := a.cardIndex.FindByRel(sp.ID, a.doc.rel)
	if !ok {
		t.Fatal("missing saved card")
	}
	a.doc.ed.Engine.Insert(model.NewBlock("paragraph", "unsaved"))
	a.openCardModal(updated, false)
	a.cardModal.title = "Conflicting"
	if a.saveCardModal() || !a.cardModal.open || !strings.Contains(editor.ExportMarkdown(a.doc.ed.Doc), "unsaved") {
		t.Fatal("a second editor overwrote a dirty card document")
	}
}

func TestUndoNewCardInsertionCanBeRedone(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "target.md", "original text\n"); err != nil {
		t.Fatal(err)
	}
	a.openIn(sp, "target.md")
	tt.Frame()
	d := a.doc
	before := editor.ExportMarkdown(d.ed.Doc)
	a.openCardPicker()
	tt.Frame()
	if err := tt.Click("+ 新建并插入卡片"); err != nil {
		t.Fatal(err)
	}
	a.cardModal.title = "New card"
	a.cardModal.body = "card body"
	if !a.saveCardModal() {
		t.Fatal("could not save card from the picker")
	}
	tt.Frame()
	after := editor.ExportMarkdown(d.ed.Doc)
	if !strings.Contains(after, "![[卡片/New card]]") {
		t.Fatalf("missing insertion in %q", after)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := editor.ExportMarkdown(d.ed.Doc); got != before {
		t.Fatalf("undo left an embed in the document: %q", got)
	}
	d.ed.Redo()
	if got := editor.ExportMarkdown(d.ed.Doc); got != after {
		t.Fatalf("redo did not restore the embed: %q", got)
	}
	if card, ok := a.resolveCardByRef(d, d.ed.Doc.Blocks[1].URL); !ok || strings.TrimSpace(card.Body) != "card body" {
		t.Fatalf("redo could not resolve the original card body: found=%v, body=%q", ok, card.Body)
	}
}

func TestDeleteOpenCardProtectsEditsAndRestoresOriginalPath(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	card, _, err := cards.Save(sp.Root, cards.Card{Title: "Figure", SpaceID: sp.ID, Body: "![figure](Figure.assets/sample.png)"})
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "卡片/Figure.assets/sample.png", "picture"); err != nil {
		t.Fatal(err)
	}
	a.openIn(sp, card.RelPath)
	tt.Frame()
	a.doc.ed.Engine.Insert(model.NewBlock("paragraph", "unsaved"))
	a.deleteCard(card)
	if _, err := vault.Read(sp.Root, card.RelPath); err != nil || !strings.Contains(editor.ExportMarkdown(a.doc.ed.Doc), "unsaved") {
		t.Fatal("deleting the library card removed a file still being edited")
	}
	a.doc.ed.Undo()
	a.deleteCard(card)
	tt.Frame()
	if a.residentDocument(sp.ID, card.RelPath) != nil {
		t.Fatal("deleted card is still open as a document")
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	if raw, err := vault.Read(sp.Root, card.RelPath); err != nil || !card.MatchesContent(raw) {
		t.Fatal("undo did not restore the card under its original name")
	}
}

func TestCardsEndToEndWorkflow(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 800)
	tt.Frame()

	sp := a.state.ActiveSpace()
	if sp == nil {
		t.Fatal("missing active space")
	}

	// Create a source article.
	if err := vault.Write(sp.Root, "原文章.md", "# 原文章\n\n费曼学习法强调以教代学。\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("原文章.md")
	tt.Frame()

	// Create a knowledge card from selection in the article.
	a.openCreateCardFromSelection(a.doc, "费曼学习法强调以教代学。", "", a.doc.ed.Doc.Blocks[1].ID)
	tt.Frame()
	if !a.cardModal.open {
		t.Fatal("card modal should open")
	}
	a.cardModal.title = "费曼学习法"
	a.cardModal.tags = []string{"学习", "思维"}
	if !a.saveCardModal() {
		t.Fatal("saveCardModal failed")
	}
	tt.Frame()

	// Verify 卡片/ folder is hidden from sidebar file tree.
	a.refreshTree()
	for _, n := range a.tree {
		if n.Dir && n.Name == cards.DirName {
			t.Fatalf("sidebar tree should hide %q folder", cards.DirName)
		}
	}

	// Open Library -> Cards and verify the card appears and filters work.
	a.openCardsLibrary()
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("知识卡片") || !tt.HasText("费曼学习法") {
		t.Fatalf("card library missing expected card")
	}

	// Pinyin search filter matches "费曼" via "feiman".
	a.cardUI.query = "feiman"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("费曼学习法") {
		t.Fatalf("pinyin search did not match card")
	}
	a.cardUI.query = ""
	a.closeLibrary()
	tt.Frame()

	// Create a target article and insert the card as a live embed.
	if err := vault.Write(sp.Root, "新文章.md", "# 新文章\n\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("新文章.md")
	tt.Frame()

	all := a.ensureCardIndex().All()
	if len(all) != 1 {
		t.Fatalf("expected 1 indexed card, got %d", len(all))
	}
	a.insertCardIntoActiveDoc(all[0], false)
	tt.Frame()

	md := editor.ExportMarkdown(a.doc.ed.Doc)
	if !strings.Contains(md, "![[卡片/费曼学习法]]") {
		t.Fatalf("expected live card embed in markdown, got:\n%s", md)
	}

	// Convert the live embed into plain editable content in one undoable step.
	var embedID string
	for _, b := range a.doc.ed.Doc.Blocks {
		if b.Kind == "image" && strings.Contains(b.URL, "卡片/费曼学习法") {
			embedID = b.ID
			break
		}
	}
	if embedID == "" {
		t.Fatal("missing embedded card block")
	}
	a.convertCardEmbedToPlain(a.doc, embedID, "卡片/费曼学习法")
	tt.Frame()
	mdPlain := editor.ExportMarkdown(a.doc.ed.Doc)
	if strings.Contains(mdPlain, "![[卡片/费曼学习法]]") || !strings.Contains(mdPlain, "以教代学") {
		t.Fatalf("convertCardEmbedToPlain failed:\n%s", mdPlain)
	}

	// Single undo restores the live card embed.
	a.doc.ed.Undo()
	tt.Frame()
	if !strings.Contains(editor.ExportMarkdown(a.doc.ed.Doc), "![[卡片/费曼学习法]]") {
		t.Fatalf("undo did not restore live card embed")
	}

	// Verify related cards appear for the original article.
	a.open("原文章.md")
	tt.Frame()
	relCards := a.relatedCardsForDoc(a.doc)
	if len(relCards) != 1 || relCards[0].Title != "费曼学习法" {
		t.Fatalf("relatedCardsForDoc = %+v, want 费曼学习法", relCards)
	}
}

func TestCardSelectionStagesImagesWithMath(t *testing.T) {
	a, tt := newTestApp(t)
	src := a.state.ActiveSpace()
	dest := a.state.Get(addSpace(t, a, "Cards", nil))
	const md = "Inline $x^2$.\n\n![plot](plots/graph.png)\n\n`![example](plots/graph.png)`"
	if err := vault.Write(src.Root, "notes/example.md", md); err != nil {
		t.Fatal(err)
	}
	writeSamplePNG(t, filepath.Join(src.Root, "notes/plots/graph.png"), color.RGBA{84, 132, 224, 255})
	a.openAnywhere(src.ID, "notes/example.md")
	settle(tt)
	a.doc.ed.SetSelection(0, a.doc.ed.Len())
	body, id := a.doc.ed.CardSelectionMarkdown()
	a.openCreateCardFromSelection(a.doc, body, "", id)
	a.cardModal.spaceID = dest.ID
	if !a.saveCardModal() {
		t.Fatal("could not save the mixed selection")
	}
	items := a.ensureCardIndex().All()
	if len(items) != 1 || items[0].SpaceID != dest.ID || items[0].CoverImage == "" ||
		!strings.Contains(items[0].Body, "Inline $x^2$") ||
		!strings.Contains(items[0].Body, "`![example](plots/graph.png)`") {
		t.Fatalf("reopened selection = %+v", items)
	}
	if res := a.cardCoverImage(items[0]); res.Bitmap == nil {
		t.Fatal("selected image could not be loaded relative to the saved card")
	}
}

func TestKnowledgeCardFormulaPreviewSnapshot(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1180, 760)
	const inline = `Inline $x^2$ and $g=(1,1)^\top$.`
	const matrix = `\mathcal I_1=\operatorname{Diag}(1,3)`
	const fraction = `\frac{1}{2}`
	body := inline + "\n\n$$\n" + matrix + "\n$$\n\n$$\n" + fraction + "\n$$"
	if err := writeNative(root(a), "Formulas.arcmd", "# Source\n\n"+body); err != nil {
		t.Fatal(err)
	}
	a.open("Formulas.arcmd")
	settle(tt)
	ed := a.doc.ed
	ed.SetSelection(ed.Doc.Leaves()[1].Start, ed.Len())
	a.editorActions(func(title, _ string, run func()) {
		if title == "从选区创建知识卡片…" {
			run()
		}
	})
	if !a.cardModal.open || a.cardModal.body != body {
		t.Fatalf("card draft = %q, want %q", a.cardModal.body, body)
	}
	settle(tt)
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	a.cardModal.title = "Matrix notation"
	t.Run("DraftSnapshot", func(t *testing.T) {
		dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the card creation preview")
		a.modelChanged()
		settle(tt)
		savePNG(t, filepath.Join(dir, "knowledge-card-formulas-draft.png"), tt)
	})
	if !a.saveCardModal() {
		t.Fatal("could not save the card")
	}
	a.cardIndex = nil
	items := a.ensureCardIndex().All()
	if len(items) != 1 || items[0].Kind != cards.KindText || strings.TrimSpace(items[0].Body) != body {
		t.Fatalf("reopened cards = %+v", items)
	}
	a.openCardsLibrary()
	settle(tt)
	if err := tt.Click("Matrix notation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.cardUI.detailOpen || !tt.HasExactText(body) {
		t.Fatal("the detail should expose the full formula source for accessibility")
	}
	t.Run("Snapshot", func(t *testing.T) {
		dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the formula card in the grid and detail")
		savePNG(t, filepath.Join(dir, "knowledge-card-formulas.png"), tt)
		tt.Resize(720, 760)
		settle(tt)
		savePNG(t, filepath.Join(dir, "knowledge-card-formulas-narrow.png"), tt)
		a.closeLibrary()
		a.openCardPicker()
		tt.Resize(1180, 760)
		settle(tt)
		savePNG(t, filepath.Join(dir, "knowledge-card-formulas-picker.png"), tt)
	})
}

func TestCardsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render knowledge cards")
	for _, mode := range []string{"library", "library-dark", "library-narrow", "album", "modal", "modal-short", "embed"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1280, 820)
			if mode == "library-narrow" || mode == "modal-short" {
				tt.Resize(760, 560)
			}
			if mode == "library-dark" {
				tt.SetDark(true)
			}
			tt.Frame()

			sp := a.state.ActiveSpace()
			writeSamplePNG(t, filepath.Join(sp.Root, cards.DirName, "assets", "cover1.png"), color.RGBA{72, 132, 224, 255})
			writeSamplePNG(t, filepath.Join(sp.Root, cards.DirName, "assets", "cover2.png"), color.RGBA{220, 128, 64, 255})

			seedCards := []cards.Card{
				{
					Kind:  cards.KindQuote,
					Title: "费曼学习法的核心",
					Tags:  []string{"学习方法", "认知"},
					Source: cards.Source{
						Kind:    cards.SourceEPUB,
						Path:    "书库/认知觉醒.epub",
						Locator: "chapter=4",
						Label:   "《认知觉醒》第 5 章",
					},
					Body: "如果你不能把一个概念简单地讲给外行听，说明你自己还没有真正理解它。",
				},
				{
					Kind:  cards.KindMixed,
					Title: "渐进式披露界面原则",
					Tags:  []string{"设计", "交互"},
					Source: cards.Source{
						Kind:  cards.SourceURL,
						URL:   "https://design.example.com/progressive-disclosure",
						Label: "design.example.com",
					},
					Body: "![](assets/cover1.png)\n\n先呈现最常用的核心操作，把高级选项自然收进二级菜单，降低认知负担。",
				},
				{
					Kind:  cards.KindImage,
					Title: "莫兰迪配色灵感",
					Tags:  []string{"灵感相册", "配色"},
					Body:  "![](assets/cover2.png)",
				},
				{
					Kind:  cards.KindImage,
					Title: "极简版式构图参考",
					Tags:  []string{"灵感相册"},
					Body:  "![](assets/cover1.png)",
				},
				{
					Kind:  cards.KindText,
					Title: "卡片盒笔记法三条准则",
					Tags:  []string{"写作", "PKM"},
					Body:  "1. 每张卡片只表达一个原子观点。\n2. 用自己的话重写而不是复制粘贴。\n3. 随时建立卡片之间的关联。",
				},
			}
			var firstCard cards.Card
			for i, c := range seedCards {
				saved, _, err := cards.Save(sp.Root, c)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					firstCard = saved
				}
			}
			a.refreshCards()

			switch mode {
			case "library", "library-dark", "library-narrow":
				a.openCardInLibrary(firstCard.ID, sp.ID)
				tt.Advance(250 * time.Millisecond)
			case "album":
				a.cardUI.kind = cards.KindImage
				a.openCardsLibrary()
				tt.Advance(250 * time.Millisecond)
			case "modal", "modal-short":
				a.openCardModal(firstCard, false)
				if mode == "modal-short" {
					a.cardModal.editSource = true
				}
				tt.Advance(200 * time.Millisecond)
			case "embed":
				md := "# 长文写作草稿\n\n在文章中直接引入已经整理好的知识卡片，修改原卡片时此处自动同步：\n\n![[卡片/费曼学习法的核心]]\n\n接下来展开详细案例分析。\n"
				if err := vault.Write(sp.Root, "长文写作草稿.md", md); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()
				a.open("长文写作草稿.md")
				tt.Advance(250 * time.Millisecond)
			}
			tt.Frame()
			savePNG(t, filepath.Join(dir, "cards-"+mode+".png"), tt)
		})
	}
}

func TestCardLibraryFilterAndSaveThroughControls(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1280, 820)
	tt.Frame()
	sp := a.state.ActiveSpace()
	if _, _, err := cards.Save(sp.Root, cards.Card{Title: "Reference", Body: "reference body"}); err != nil {
		t.Fatal(err)
	}
	a.openCardsLibrary()
	tt.Advance(300 * time.Millisecond)
	if err := tt.Focus("搜索卡片标题、内容、标签或来源…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("absent")
	tt.Frame()
	if !tt.HasText("没有匹配的卡片") || tt.HasText("Reference") {
		t.Error("typing in the library search did not filter the results")
	}
	a.openNewCardModal()
	tt.Frame()
	tt.Type("Fresh card")
	tt.Frame()
	if err := tt.Click("编辑来源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("收起") {
		t.Error("source editor did not expand")
	}
	if err := tt.Click("保存卡片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cardModal.open || len(a.ensureCardIndex().Query(cards.Filter{Query: "Fresh card"})) != 1 {
		t.Fatal("save stayed disabled after entering a title")
	}
}

func TestCardPickerInsertsFilteredResultWithEnter(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	sp := a.state.ActiveSpace()
	for _, title := range []string{"First title", "Second title"} {
		if _, _, err := cards.Save(sp.Root, cards.Card{Title: title, Body: title}); err != nil {
			t.Fatal(err)
		}
	}
	a.openCardPicker()
	tt.Frame()
	tt.Type("First")
	tt.Frame()
	if tt.HasText("Second title") || !tt.HasText("First title") {
		t.Fatal("picker did not filter after typing")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.cardPicker.open || !strings.Contains(editor.ExportMarkdown(a.doc.ed.Doc), "![[卡片/First title]]") {
		t.Fatal("Enter did not embed the filtered card")
	}
}

func TestRenamedCardPreservesLiveEditsAndCodeExamples(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	sp := a.state.ActiveSpace()
	card, _, err := cards.Save(sp.Root, cards.Card{Title: "Alpha", Body: "card"})
	if err != nil {
		t.Fatal(err)
	}
	body := "![[卡片/Alpha|Alias]]\n\n```md\n![[卡片/Alpha]]\n```\n"
	for _, rel := range []string{"Live.md", "Closed.md"} {
		if err := vault.Write(sp.Root, rel, body); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	a.open("Live.md")
	tt.Frame()
	d := a.doc
	d.ed.Engine.Insert(model.NewBlock("paragraph", "unsaved prose"))
	a.openCardModal(card, false)
	a.cardModal.title = "Beta"
	if !a.saveCardModal() {
		t.Fatal("rename failed")
	}
	if err := d.save(); err != nil {
		t.Fatalf("a card rename conflicted with unsaved prose: %v", err)
	}
	for _, rel := range []string{"Live.md", "Closed.md"} {
		raw, err := vault.Read(sp.Root, rel)
		if err != nil {
			t.Fatal(err)
		}
		doc := editor.ImportMarkdown(raw)
		var embed, example bool
		for _, b := range doc.Blocks {
			if b.Kind == "image" && strings.TrimPrefix(b.URL, "/") == "卡片/Beta" && b.Text() == "Alias" {
				embed = true
			}
			if b.Kind == "code" && strings.Contains(b.Text(), "![[卡片/Alpha]]") {
				example = true
			}
		}
		if !embed || !example || (rel == "Live.md" && !strings.Contains(raw, "unsaved prose")) {
			t.Errorf("%s after rename:\n%s", rel, raw)
		}
	}
}

func TestCardDraftPreviewsAndSavesResizedImage(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dest := a.state.Get(addSpace(t, a, "Album", nil))
	const body = "<img src=\"plots/fig.png\" alt=\"plot\" width=\"48\">"
	source := &document{space: src, rel: "notes/lab.md"}
	writeSamplePNG(t, filepath.Join(src.Root, "notes/plots/fig.png"), color.RGBA{15, 30, 233, 255})
	a.openCreateCardFromSelection(source, body, "", "")
	m := &a.cardModal
	m.spaceID = dest.ID
	c := a.cardModalPreview()
	if !m.open || c.CoverImage == "" || len((*m.assets)[c.CoverImage]) == 0 || !strings.Contains(c.Body, `width="48"`) {
		t.Fatalf("resized image not staged in draft: %q", c.Body)
	}
	checkPixels := func(preview cardPreviewOptions) {
		t.Helper()
		tt := ui.NewTester(func() {
			th := ui.Current().Theme()
			a.cardBodyPreview(th, c, 12, 1.45, th.Text, preview)
		}, 250, 90)
		tt.Frame()
		img := tt.Image()
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				p := img.RGBAAt(x, y)
				if p.B == 233 && p.R < 100 && p.G < 100 {
					return
				}
			}
		}
		t.Fatal("the image-only preview has no pixels from the illustration")
	}
	checkPixels(cardPreviewOptions{lines: 2, draftAssets: *m.assets})
	if !a.saveCardModal() {
		t.Fatal("resized image was not saved")
	}
	c = a.ensureCardIndex().All()[0]
	checkPixels(cardPreviewOptions{lines: 2})
}

func TestCardAssetScopeAndReadLimit(t *testing.T) {
	sp := &space.Space{Root: t.TempDir()}
	if err := vault.Write(sp.Root, "plots/figure.png", "small"); err != nil {
		t.Fatal(err)
	}
	file, err := locateCardAsset(sp, "notes/lab.md", "../plots/figure.png")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := file.read(5); err != nil || string(data) != "small" {
		t.Fatalf("bounded read = %q, %v", data, err)
	}
	if _, err := file.read(4); err == nil {
		t.Fatal("accepted an oversized asset")
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(sp.Root, "elsewhere")); err != nil {
		t.Skip(err)
	}
	if _, err := locateCardAsset(sp, "notes/lab.md", "../elsewhere"); !errors.Is(err, vault.ErrOutside) {
		t.Fatalf("out-of-space location = %v, want ErrOutside", err)
	}
}

func TestPassiveCardPreviewUsesOnlyCachedRemoteImages(t *testing.T) {
	a, _ := newTestApp(t)
	c := cards.Card{SpaceID: a.state.ActiveSpace().ID, CoverImage: "https://example.invalid/figure.png"}
	a.search.async = true
	a.runAsync = func(func()) {}
	if res := a.cardCoverImage(c); res.Loading || res.HasVisual() || res.Problem != editor.ImageRemote {
		t.Fatalf("uncached remote thumbnail = %+v", res)
	}
	writeSamplePNG(t, a.remoteImageCachePath(c.CoverImage), color.RGBA{100, 98, 24, 255})
	a.search.async = false
	if res := a.cardCoverImage(c); !res.HasVisual() || res.Local {
		t.Fatal("cached remote thumbnail unavailable")
	}
}
