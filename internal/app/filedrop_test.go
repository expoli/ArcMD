package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func writeExternalFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDropImportMarkdownAndPDFOnSidebar(t *testing.T) {
	a, tt := newTestApp(t)
	a.trashFile = os.RemoveAll
	sp := a.state.ActiveSpace()
	settle(tt)

	srcDir := t.TempDir()
	mdPath := writeExternalFile(t, srcDir, "Roadmap.md", []byte("# Roadmap\n\nShip v1\n"))
	pdfPath := writeExternalFile(t, srcDir, "Manual.pdf", buildRichSamplePDF(t))

	// Find the Welcome row in the sidebar tree; document rows defer drops to the tree.
	row, ok := tt.Find("Welcome")
	if !ok {
		t.Fatalf("sidebar row not found: %q", tt.Texts())
	}
	x, y := row.X+row.W/2, row.Y+row.H/2
	if !tt.DropFiles(ui.Point{X: x, Y: y}, mdPath, pdfPath) {
		t.Fatal("sidebar tree did not accept dropped files")
	}
	tt.Frame()

	// Both files were copied into the space root and the first one opened.
	gotMD, err := vault.Read(sp.Root, "Roadmap.md")
	if err != nil || gotMD != "# Roadmap\n\nShip v1\n" {
		t.Fatalf("imported markdown = %q, err = %v", gotMD, err)
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "Manual.pdf")); err != nil {
		t.Fatalf("imported pdf missing: %v", err)
	}
	if a.doc == nil || a.doc.rel != "Roadmap.md" {
		t.Fatalf("expected Roadmap.md to open, got %+v", a.doc)
	}
	if !tt.HasText("Roadmap") || !tt.HasText("Manual") {
		t.Fatalf("imported files not visible in sidebar: %q", tt.Texts())
	}
	if !tt.HasText("撤销") {
		t.Fatalf("expected undo toast after import: %q", tt.Texts())
	}

	// Row pulse and document landing animations were armed and clean up over time.
	if len(a.fileDrop.pulse) != 2 {
		t.Fatalf("expected 2 import pulse entries, got %d", len(a.fileDrop.pulse))
	}
	if a.fileDrop.landAt.IsZero() {
		t.Fatal("expected document landing animation to be armed")
	}
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	tt.Advance(fileDropPulseDur + 50*time.Millisecond)
	tt.Frame()
	if len(a.fileDrop.pulse) != 0 {
		t.Fatalf("expected import pulse map to drain, got %+v", a.fileDrop.pulse)
	}
	if !a.fileDrop.landAt.IsZero() {
		t.Fatal("expected landing animation timestamp to clear after duration")
	}

	// Let the first import's undo toast expire so the second import's Undo toast
	// is the active action button.
	tt.Advance(undoTimeout + 100*time.Millisecond)
	tt.Frame()

	// Dropping the same Markdown file again creates a numbered copy without overwriting.
	if !tt.DropFiles(ui.Point{X: x, Y: y}, mdPath) {
		t.Fatal("second sidebar drop was not accepted")
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(sp.Root, "Roadmap 2.md")); err != nil {
		t.Fatalf("expected numbered collision copy Roadmap 2.md: %v", err)
	}
	if a.doc == nil || a.doc.rel != "Roadmap 2.md" {
		t.Fatalf("expected Roadmap 2.md to open, got %+v", a.doc)
	}

	// Clicking Undo moves the second import to trash.
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, err := os.Stat(filepath.Join(sp.Root, "Roadmap 2.md")); !os.IsNotExist(err) {
		t.Fatalf("expected Roadmap 2.md to be trashed on undo, err=%v", err)
	}
}

func TestDropImportIntoCollapsedFolder(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := os.MkdirAll(filepath.Join(sp.Root, "Inbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	sp.SetExpanded("Inbox", false)
	a.refreshTree()
	settle(tt)

	folder, ok := tt.Find("Inbox")
	if !ok {
		t.Fatalf("folder Inbox not found: %q", tt.Texts())
	}
	srcDir := t.TempDir()
	pdfPath := writeExternalFile(t, srcDir, "Paper.pdf", buildRichSamplePDF(t))

	if !tt.DropFiles(ui.Point{X: folder.X + folder.W/2, Y: folder.Y + folder.H/2}, pdfPath) {
		t.Fatal("folder row did not accept dropped pdf")
	}
	tt.Frame()

	if _, err := os.Stat(filepath.Join(sp.Root, "Inbox", "Paper.pdf")); err != nil {
		t.Fatalf("expected Paper.pdf inside Inbox: %v", err)
	}
	if !sp.IsExpanded("Inbox") {
		t.Fatal("expected Inbox folder to expand after drop")
	}
	if a.doc == nil || a.doc.rel != "Inbox/Paper.pdf" || !a.doc.isPDF() {
		t.Fatalf("expected Inbox/Paper.pdf to open as PDF, got %+v", a.doc)
	}
}

func TestDropImportOnWindowEmptyState(t *testing.T) {
	a, tt := newTestApp(t)
	a.trashFile = os.RemoveAll
	sp := a.state.ActiveSpace()
	// Remove Welcome.md so the window shows emptyState.
	a.trash("Welcome.md")
	settle(tt)

	if a.doc != nil {
		t.Fatalf("expected empty state with no open doc, got %+v", a.doc)
	}
	srcDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mdPath := writeExternalFile(t, srcDir, "ExternalDrop.md", []byte("# External\n\nBody\n"))

	// Dropping an external .md onto the window opens it in-place in External Space without copying.
	if !tt.DropFiles(ui.Point{X: 600, Y: 320}, mdPath) {
		t.Fatal("window empty state did not accept dropped md")
	}
	tt.Frame()

	if a.doc == nil || !a.doc.space.IsExternal() || a.doc.fullPath() != mdPath {
		t.Fatalf("expected ExternalDrop.md to open in-place in external space, got %+v", a.doc)
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "ExternalDrop.md")); !os.IsNotExist(err) {
		t.Fatalf("external .md should not be copied into folder space: err=%v", err)
	}

	// Switch back to the empty folder space and verify non-.md drops (such as PDF) still import.
	a.switchSpace(sp.ID)
	settle(tt)
	pdfPath := writeExternalFile(t, srcDir, "WindowPDF.pdf", buildRichSamplePDF(t))
	if !tt.DropFiles(ui.Point{X: 600, Y: 320}, pdfPath) {
		t.Fatal("window empty state did not accept dropped pdf")
	}
	tt.Frame()
	if a.doc == nil || a.doc.space != sp || a.doc.rel != "WindowPDF.pdf" {
		t.Fatalf("expected WindowPDF.pdf to import into folder space, got %+v", a.doc)
	}
}

func TestDropImportRejectsNonMDAndNonPDF(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	settle(tt)

	row, ok := tt.Find("Welcome")
	if !ok {
		t.Fatal("Welcome row missing")
	}
	x, y := row.X+row.W/2, row.Y+row.H/2

	srcDir := t.TempDir()
	txtFile := writeExternalFile(t, srcDir, "notes.txt", []byte("plain text"))
	pngFilePath := writeExternalFile(t, srcDir, "shot.png", []byte("png"))
	zipFile := writeExternalFile(t, srcDir, "bundle.zip", []byte("PK"))
	arcmdFile := writeExternalFile(t, srcDir, "native.arcmd", []byte("{}"))
	markdownFile := writeExternalFile(t, srcDir, "alt.markdown", []byte("# alt"))

	// Unsupported-only drop imports nothing and notifies the user.
	if !tt.DropFiles(ui.Point{X: x, Y: y}, txtFile, pngFilePath, zipFile, arcmdFile, markdownFile) {
		t.Fatal("sidebar did not receive drop event")
	}
	tt.Frame()

	for _, name := range []string{"notes.txt", "shot.png", "bundle.zip", "native.arcmd", "alt.markdown"} {
		if _, err := os.Stat(filepath.Join(sp.Root, name)); !os.IsNotExist(err) {
			t.Errorf("unsupported entry %s should not be imported", name)
		}
	}
	if !tt.HasText("仅支持拖入文件夹及 Markdown (.md)、MDZip (.mdz)、PDF、HTML 和 EPUB 文档") {
		t.Fatalf("expected unsupported notice, got %q", tt.Texts())
	}

	// Mixed drop imports .md, .mdz, .pdf, .html, and .epub while skipping .txt.
	mdPath := writeExternalFile(t, srcDir, "Valid.md", []byte("# Valid\n"))
	mdzPath := writeExternalFile(t, srcDir, "Valid.mdz", buildTestProjectMDZ(t))
	pdfPath := writeExternalFile(t, srcDir, "Valid.pdf", buildRichSamplePDF(t))
	htmlPath := writeExternalFile(t, srcDir, "Valid.html", []byte("<html><head><title>Valid HTML</title></head><body><p>Body</p></body></html>"))
	epubPath := writeExternalFile(t, srcDir, "Valid.epub", buildSampleEPUB(t))
	if !tt.DropFiles(ui.Point{X: x, Y: y}, txtFile, mdPath, mdzPath, pdfPath, htmlPath, epubPath) {
		t.Fatal("mixed drop failed")
	}
	tt.Frame()

	for _, name := range []string{"Valid.md", "Valid.mdz", "Valid.pdf", "Valid.html", "Valid.epub"} {
		if _, err := os.Stat(filepath.Join(sp.Root, name)); err != nil {
			t.Fatalf("%s should be imported: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "notes.txt")); !os.IsNotExist(err) {
		t.Fatal("notes.txt should not be imported")
	}
	if !tt.HasText("notes.txt 未导入") {
		t.Fatalf("expected skipped notice naming notes.txt, got %q", tt.Texts())
	}
}

func TestDropMarkdownOntoOpenEditorImportsDocument(t *testing.T) {
	a, tt := dropApp(t)
	sp := a.state.ActiveSpace()
	srcDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mdPath := writeExternalFile(t, srcDir, "Chapter.md", []byte("# Chapter 1\n\nHello\n"))

	dropAt(t, a, tt, "beta", mdPath)
	if _, err := os.Stat(filepath.Join(sp.Root, "Chapter.md")); !os.IsNotExist(err) {
		t.Fatalf("expected Chapter.md to open in-place rather than copy into space: err=%v", err)
	}
	if a.doc == nil || !a.doc.space.IsExternal() || a.doc.fullPath() != mdPath {
		t.Fatalf("expected Chapter.md to open in external space at %q, got %+v", mdPath, a.doc)
	}
	if !slices.Contains(blockList(a), "Hello") {
		t.Fatalf("expected opened markdown blocks, got %q", blockList(a))
	}
}

func TestDropExternalRepoMarkdownPreservesRelativeImagesAndLinks(t *testing.T) {
	a, tt := dropApp(t)
	sp := a.state.ActiveSpace()

	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(repo, "docs", "imgs"), filepath.Join(repo, "docs", "architecture")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, pngBytes := pngFile(t, "sample.png")
	if err := os.WriteFile(filepath.Join(repo, "docs", "imgs", "banner.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "imgs", "dashboard.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	archPath := filepath.Join(repo, "docs", "architecture", "project-architecture.md")
	if err := os.WriteFile(archPath, []byte("# Architecture\n\nSystem design\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	notesPath := filepath.Join(repo, "docs", "my notes.md")
	if err := os.WriteFile(notesPath, []byte("# Notes\n\nDecoded link target\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	readmeContent := strings.Join([]string{
		"# Demo Repo",
		"",
		`<img src="docs/imgs/banner.png" alt="Banner" />`,
		"",
		`![Dashboard](./docs/imgs/dashboard.png)`,
		"",
		`![WinSlash](docs\imgs\banner.png)`,
		"",
		`[Arch](docs/architecture/project-architecture.md)`,
		`[WinArch](docs\architecture\project-architecture.md)`,
		`[Notes](docs/my%20notes.md)`,
		`[Missing](docs/not-found.md)`,
	}, "\n")
	readmePath := writeExternalFile(t, repo, "README.md", []byte(readmeContent))

	dropAt(t, a, tt, "beta", readmePath)
	if a.doc == nil || !a.doc.space.IsExternal() || a.doc.fullPath() != readmePath {
		t.Fatalf("expected README.md to open in-place in external space, got %+v", a.doc)
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "README.md")); !os.IsNotExist(err) {
		t.Fatalf("README.md should not be copied into folder space: err=%v", err)
	}
	for _, ref := range []string{"docs/imgs/banner.png", "./docs/imgs/dashboard.png", `docs\imgs\banner.png`} {
		if res := a.imageResourceFor(a.doc, ref); !res.HasVisual() {
			t.Fatalf("relative image %q failed to load in-place (problem=%v)", ref, res.Problem)
		}
	}

	// Missing relative link notifies instead of silently failing or saying unsupported file type.
	a.notices = nil
	a.followLink("docs/not-found.md")
	if len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "找不到链接目标") {
		t.Fatalf("expected missing link notice, got %v", a.notices)
	}
	if a.doc.fullPath() != readmePath {
		t.Fatalf("missing link changed active doc to %q", a.doc.fullPath())
	}

	// Follow forward-slash, Windows backslash, and percent-encoded relative links in-place.
	for _, target := range []struct {
		link string
		want string
	}{
		{"docs/architecture/project-architecture.md", archPath},
		{`docs\architecture\project-architecture.md`, archPath},
		{"docs/my%20notes.md", notesPath},
	} {
		a.openSystemFile(readmePath)
		a.followLink(target.link)
		settle(tt)
		if !a.doc.space.IsExternal() || a.doc.fullPath() != target.want {
			t.Fatalf("followLink(%q) opened %q in %v, want %q", target.link, a.doc.fullPath(), a.doc.space.ID, target.want)
		}
	}
}

func TestDropInSpaceMarkdownDoesNotJumpToExternalSpace(t *testing.T) {
	a, tt := dropApp(t)
	sp := a.state.ActiveSpace()
	inSpacePath := writeExternalFile(t, sp.Root, "InSpace.md", []byte("# Inside\n\nAlready here\n"))
	a.refreshTree()
	settle(tt)

	// Drop onto window edge/frame (outside writing surface) so frame.OnFileDrop handles it.
	if !tt.DropFiles(ui.Point{X: 300, Y: 18}, inSpacePath) {
		t.Fatal("window did not accept in-space file drop")
	}
	tt.Frame()
	if a.doc == nil || a.doc.space != sp || a.doc.rel != "InSpace.md" {
		t.Fatalf("in-space drop left expected space/doc: %+v", a.doc)
	}
	if ext := a.state.Get(space.ExternalID); ext != nil && len(ext.ExternalFiles) > 0 {
		t.Fatalf("in-space file leaked into external space: %+v", ext.ExternalFiles)
	}
}

func TestDropImportFolderOnSidebarAndUndo(t *testing.T) {
	a, tt := newTestApp(t)
	a.trashFile = os.RemoveAll
	sp := a.state.ActiveSpace()
	settle(tt)

	srcBase := t.TempDir()
	notesDir := filepath.Join(srcBase, "MyNotes")
	if err := os.MkdirAll(filepath.Join(notesDir, "Sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(notesDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(notesDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(notesDir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExternalFile(t, notesDir, "Intro.md", []byte("# Intro\n\nHello folder\n"))
	writeExternalFile(t, filepath.Join(notesDir, "Sub"), "Deep.md", []byte("# Deep\n"))
	writeExternalFile(t, filepath.Join(notesDir, "assets"), "pic.png", []byte("png"))
	writeExternalFile(t, notesDir, ".hidden.md", []byte("secret"))
	writeExternalFile(t, filepath.Join(notesDir, ".git"), "HEAD", []byte("ref"))
	writeExternalFile(t, filepath.Join(notesDir, "node_modules", "pkg"), "index.js", []byte("js"))

	row, ok := tt.Find("Welcome")
	if !ok {
		t.Fatalf("Welcome row missing: %q", tt.Texts())
	}
	x, y := row.X+row.W/2, row.Y+row.H/2
	if !tt.DropFiles(ui.Point{X: x, Y: y}, notesDir) {
		t.Fatal("sidebar did not accept dropped folder")
	}
	tt.Frame()

	// Folder copied recursively, hidden/dependency dirs skipped, expanded, and first doc opened.
	if text, err := vault.Read(sp.Root, "MyNotes/Intro.md"); err != nil || !strings.Contains(text, "Hello folder") {
		t.Fatalf("imported Intro.md = %q, err = %v", text, err)
	}
	if text, err := vault.Read(sp.Root, "MyNotes/Sub/Deep.md"); err != nil || !strings.Contains(text, "# Deep") {
		t.Fatalf("imported Deep.md = %q, err = %v", text, err)
	}
	if data, err := os.ReadFile(filepath.Join(sp.Root, "MyNotes", "assets", "pic.png")); err != nil || string(data) != "png" {
		t.Fatalf("imported asset = %q, err = %v", data, err)
	}
	for _, skipped := range []string{"MyNotes/.hidden.md", "MyNotes/.git", "MyNotes/node_modules"} {
		if _, err := os.Stat(filepath.Join(sp.Root, filepath.FromSlash(skipped))); !os.IsNotExist(err) {
			t.Errorf("expected %s to be skipped, err = %v", skipped, err)
		}
	}
	if !sp.IsExpanded("MyNotes") {
		t.Fatal("expected MyNotes to expand after import")
	}
	if a.doc == nil || a.doc.rel != "MyNotes/Intro.md" {
		t.Fatalf("expected MyNotes/Intro.md to open, got %+v", a.doc)
	}
	if !tt.HasText("MyNotes") || !tt.HasText("Intro") {
		t.Fatalf("expected imported folder and doc in sidebar: %q", tt.Texts())
	}
	if !tt.HasText("撤销") {
		t.Fatalf("expected undo toast after folder import: %q", tt.Texts())
	}

	// Dropping the already-resident folder onto its own directory opens without duplicating.
	sp.SetExpanded("MyNotes", false)
	tt.Advance(undoTimeout + 100*time.Millisecond)
	tt.Frame()
	if !tt.DropFiles(ui.Point{X: x, Y: y}, filepath.Join(sp.Root, "MyNotes")) {
		t.Fatal("drop of resident folder not accepted")
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(sp.Root, "MyNotes 2")); !os.IsNotExist(err) {
		t.Fatalf("resident folder should not be duplicated, err = %v", err)
	}
	if !sp.IsExpanded("MyNotes") {
		t.Fatal("expected resident folder to expand on drop")
	}

	// Dropping the external folder again creates a numbered copy, and Undo trashes it.
	if !tt.DropFiles(ui.Point{X: x, Y: y}, notesDir) {
		t.Fatal("second folder drop not accepted")
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(sp.Root, "MyNotes 2", "Intro.md")); err != nil {
		t.Fatalf("expected numbered copy MyNotes 2: %v", err)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, err := os.Stat(filepath.Join(sp.Root, "MyNotes 2")); !os.IsNotExist(err) {
		t.Fatalf("expected MyNotes 2 to be trashed on undo, err = %v", err)
	}
}

func TestDropImportFolderIntoSubfolderAndEmptyFolder(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := os.MkdirAll(filepath.Join(sp.Root, "Inbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	sp.SetExpanded("Inbox", false)
	a.refreshTree()
	settle(tt)

	folderRow, ok := tt.Find("Inbox")
	if !ok {
		t.Fatalf("Inbox folder missing: %q", tt.Texts())
	}

	srcBase := t.TempDir()
	packDir := filepath.Join(srcBase, "Research")
	if err := os.MkdirAll(filepath.Join(packDir, "Papers"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExternalFile(t, filepath.Join(packDir, "Papers"), "Note.md", []byte("# Nested\n"))

	if !tt.DropFiles(ui.Point{X: folderRow.X + folderRow.W/2, Y: folderRow.Y + folderRow.H/2}, packDir) {
		t.Fatal("Inbox row did not accept dropped folder")
	}
	tt.Frame()

	if _, err := os.Stat(filepath.Join(sp.Root, "Inbox", "Research", "Papers", "Note.md")); err != nil {
		t.Fatalf("expected nested folder import inside Inbox: %v", err)
	}
	if !sp.IsExpanded("Inbox") || !sp.IsExpanded("Inbox/Research") {
		t.Fatal("expected Inbox and Inbox/Research to expand")
	}
	if a.doc == nil || a.doc.rel != "Inbox/Research/Papers/Note.md" {
		t.Fatalf("expected nested doc to open, got %+v", a.doc)
	}

	// Dropping an empty folder creates it in the sidebar without disturbing the open doc.
	emptyDir := filepath.Join(srcBase, "BlankBox")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.Advance(fileDropPulseDur + 50*time.Millisecond)
	tt.Frame()
	if !tt.DropFiles(ui.Point{X: folderRow.X + folderRow.W/2, Y: folderRow.Y + folderRow.H/2}, emptyDir) {
		t.Fatal("Inbox row did not accept empty folder")
	}
	tt.Frame()
	if st, err := os.Stat(filepath.Join(sp.Root, "Inbox", "BlankBox")); err != nil || !st.IsDir() {
		t.Fatalf("expected empty folder BlankBox inside Inbox: %v", err)
	}
	if a.doc == nil || a.doc.rel != "Inbox/Research/Papers/Note.md" {
		t.Fatalf("empty folder drop should keep current document open, got %+v", a.doc)
	}
	if !a.fileDrop.landAt.IsZero() {
		t.Fatal("empty folder drop should not arm document landing animation")
	}
}

func TestDropImportFolderOntoOpenEditor(t *testing.T) {
	a, tt := dropApp(t)
	sp := a.state.ActiveSpace()
	srcBase := t.TempDir()
	dir := filepath.Join(srcBase, "Drafts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeExternalFile(t, dir, "Outline.md", []byte("# Outline\n\nSection 1\n"))

	dropAt(t, a, tt, "beta", dir)
	if _, err := os.Stat(filepath.Join(sp.Root, "Drafts", "Outline.md")); err != nil {
		t.Fatalf("expected Drafts/Outline.md to be imported from editor drop: %v", err)
	}
	if a.doc == nil || a.doc.rel != "Drafts/Outline.md" {
		t.Fatalf("expected Drafts/Outline.md to open, got %+v", a.doc)
	}
}

func TestDropImportFolderRejectedInExternalSpace(t *testing.T) {
	a, tt := newTestApp(t)
	extFile := externalFile(t, "Solo.md", "# Solo\n")
	if !a.openSystemFile(extFile) {
		t.Fatal("failed to open external file")
	}
	settle(tt)
	sp := a.state.ActiveSpace()
	if !sp.IsExternal() {
		t.Fatalf("expected external space, got %+v", sp)
	}

	dir := filepath.Join(t.TempDir(), "MyFolder")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeExternalFile(t, dir, "Note.md", []byte("# Note\n"))

	row, ok := tt.Find("Solo")
	if !ok {
		t.Fatalf("Solo row missing: %q", tt.Texts())
	}
	if !tt.DropFiles(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2}, dir) {
		t.Fatal("external sidebar did not receive drop")
	}
	tt.Frame()

	if len(sp.ExternalFiles) != 1 {
		t.Fatalf("external space should not import folder entries, got %+v", sp.ExternalFiles)
	}
	if !tt.HasText("仅支持拖入 Markdown (.md)、MDZip (.mdz)、PDF、HTML 和 EPUB 文档：MyFolder 未导入。") {
		t.Fatalf("expected external skip notice, got %q", tt.Texts())
	}
}

func TestImportFolderPaletteCommand(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)

	a.openPalette()
	a.palette.query = "导入文件夹"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("导入文件夹…") {
		t.Fatalf("expected Import Folder command in normal space palette: %q", tt.Texts())
	}
	a.palette.open = false
	a.modelChanged()
	tt.Frame()

	extFile := externalFile(t, "Solo.md", "# Solo\n")
	if !a.openSystemFile(extFile) {
		t.Fatal("failed to open external file")
	}
	settle(tt)
	a.openPalette()
	a.palette.query = "导入文件夹"
	a.modelChanged()
	tt.Frame()
	if tt.HasText("导入文件夹…") {
		t.Fatalf("external space should not offer Import Folder command: %q", tt.Texts())
	}
}

func TestFileDropOverlayAnimations(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.bindWindowModel(c, false)
		a.now, a.reduceMotion = c.Now(), c.Preferences().ReduceMotion
		a.look = lookOf(space.ThemeOf(a.state.ActiveSpace()), c.Theme().Dark)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		a.fileDropOverlayView()
	}, 900, 620)
	tt.Frame()

	// Idle state shows no overlay text.
	if tt.HasText("松手导入到") {
		t.Fatal("overlay should be hidden at rest")
	}

	// Hovering over the window shows the centered card and advances fade-in.
	a.fileDropTarget(true, fileDropWindow, "", "工作")
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("松手打开或导入到「工作」") || !tt.HasText("外部 .md 原位打开，文件夹与其它文档导入") {
		t.Fatalf("expected window drop card texts, got %q", tt.Texts())
	}

	// Hovering over a folder shows the compact sidebar pill.
	a.fileDropTarget(true, fileDropFolder, "", "Inbox")
	tt.Frame()
	tt.Advance(90 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("导入到「Inbox」") || !tt.HasText("文件夹 / .md / .pdf 等") {
		t.Fatalf("expected sidebar pill texts, got %q", tt.Texts())
	}

	// Leaving fades out cleanly and resets overlay state after duration.
	a.fileDropTarget(false, fileDropFolder, "", "Inbox")
	tt.Frame()
	tt.Advance(fileDropFadeDur + 60*time.Millisecond)
	tt.Frame()
	if a.fileDrop.lastKind != fileDropNone || tt.HasText("导入到「Inbox」") {
		t.Fatalf("expected overlay to hide after fade-out, lastKind=%v texts=%q", a.fileDrop.lastKind, tt.Texts())
	}
}

func TestSnapshotFileDrop(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the file drop overlay")
	for _, tc := range []struct {
		name       string
		dark       bool
		kind       fileDropKind
		targetName string
	}{
		{name: "filedrop-window-light.png", dark: false, kind: fileDropWindow, targetName: "工作"},
		{name: "filedrop-window-dark.png", dark: true, kind: fileDropWindow, targetName: "工作"},
		{name: "filedrop-sidebar-light.png", dark: false, kind: fileDropFolder, targetName: "Inbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newTestApp(t)
			sp := a.state.ActiveSpace()
			if err := os.MkdirAll(filepath.Join(sp.Root, "Inbox"), 0o755); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.now, a.reduceMotion = c.Now(), c.Preferences().ReduceMotion
				base := c.Theme()
				a.docTheme = base
				a.look = lookOf(space.ThemeOf(sp), base.Dark)
				a.paperDark = a.look.Dark
				th := spaceTheme(base, a.look)
				c.SetTheme(th)
				a.fileDrop.over = false
				a.setFileDropOver(tc.kind, "", tc.targetName)
				look := a.look
				frame := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
				frame.Draw(func(p *ui.Painter, r ui.Rect) { look.paint(p, r, 0, false) })
				frame.Children(func() {
					ui.Column().Key("dock").Style(s.Width(sidebarWidth), s.NoShrink(true), s.Overflow(s.Clip)).Children(func() {
						a.sidebar(false)
					})
					a.main(sidebarWidth)
				})
				a.fileDropOverlayView()
			}, 1100, 720)
			if tc.dark {
				tt.SetDark(true)
			}
			tt.Frame()
			tt.Advance(220 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, tc.name), tt)
		})
	}
}

func TestMixedWindowDropWaitsForSaveDecision(t *testing.T) {
	for _, choice := range []string{"保存", "不保存"} {
		t.Run(choice, func(t *testing.T) {
			a, tt := dropApp(t)
			doc, sp := a.doc, a.state.ActiveSpace()
			prev, err := os.ReadFile(doc.fullPath())
			if err != nil {
				t.Fatal(err)
			}
			a.prefs.NoAutosave = true
			doc.ed.ReplaceText(nil, "pending edit")
			tt.Frame()
			dir := t.TempDir()
			first := writeExternalFile(t, dir, "First.md", []byte("first"))
			second := writeExternalFile(t, dir, "Second.md", []byte("second"))
			pdf := writeExternalFile(t, dir, "Paper.pdf", buildRichSamplePDF(t))
			drop := func() {
				t.Helper()
				if !tt.DropFiles(ui.Point{X: 300, Y: 18}, first, pdf, second) {
					t.Fatal("window did not receive drop")
				}
				tt.Frame()
				if !a.unsaved.open || a.doc != doc || !doc.dirty() {
					t.Fatal("drop bypassed the save decision")
				}
				if ext := a.state.Get(space.ExternalID); ext != nil && len(ext.ExternalFiles) > 0 {
					t.Fatal("external files registered before the decision")
				}
				if _, err := os.Stat(filepath.Join(sp.Root, "Paper.pdf")); !os.IsNotExist(err) {
					t.Fatal("imported a file before the decision")
				}
				if got, err := os.ReadFile(doc.fullPath()); err != nil || string(got) != string(prev) {
					t.Fatal("drop wrote the pending edit before the decision")
				}
			}
			drop()
			if err := tt.Click("取消"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			drop()
			if err := tt.Click(choice); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			ext := a.state.Get(space.ExternalID)
			if ext == nil || len(ext.ExternalFiles) != 2 || a.doc.space != ext || a.doc.rel != "First.md" {
				t.Fatal("the batch did not open the first document and register both Markdown files")
			}
			if _, err := os.Stat(filepath.Join(sp.Root, "Paper.pdf")); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(doc.fullPath())
			if err != nil || strings.Contains(string(got), "pending edit") != (choice == "保存") {
				t.Fatal("disk content does not match the user's decision")
			}
			for _, visit := range a.history {
				if visit.rel == "Paper.pdf" || visit.rel == "Second.md" {
					t.Fatal("batch navigated through intermediate documents")
				}
			}
		})
	}
}

func TestEditorDropKeepsPictureAndOpensMarkdown(t *testing.T) {
	a, tt := dropApp(t)
	sp := a.state.ActiveSpace()
	picture, _ := pngFile(t, "plot.png")
	file := writeExternalFile(t, t.TempDir(), "Lab.md", []byte("notes"))
	dropAt(t, a, tt, "beta", picture, file)
	if a.doc == nil || !a.doc.space.IsExternal() || a.doc.rel != "Lab.md" {
		t.Fatal("the Markdown file in a mixed drop did not open")
	}
	raw, err := vault.Read(sp.Root, "Drop.arcmd")
	if err != nil || !strings.Contains(raw, "plot.png") {
		t.Fatal("the picture was not inserted in the original document")
	}
}
