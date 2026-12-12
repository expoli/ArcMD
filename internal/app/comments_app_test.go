package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestControlDocCommentsEndToEnd(t *testing.T) {
	cfg := testControlConfig(t)
	spOut, _ := mustControl(t, cfg, "space.create", map[string]any{
		"name":   "评论测试",
		"switch": true,
	})
	spRoot := spOut["root"].(string)
	if err := vault.Write(spRoot, "Alpha.md", "# Alpha\n\nFirst target sentence.\n\nSecond target sentence.\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(spRoot, "Beta.md", "# Beta\n\nUnique beta phrase.\n"); err != nil {
		t.Fatal(err)
	}

	// 1. Ambiguous quote without line fails without guessing.
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":  "Alpha.md",
		"quote": "target",
		"body":  "ambiguous",
	})

	// 2. Disambiguate with line (1-based leaf index: 1="# Alpha", 2="First target...", 3="Second target...").
	created, _ := mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Alpha.md",
		"quote":          "target",
		"line":           2,
		"body":           "please clarify",
		"author":         "reviewer",
		"idempotencyKey": "req-1",
	})
	thMap, _ := created["thread"].(map[string]any)
	thID, _ := thMap["id"].(string)
	if thID == "" {
		t.Fatalf("expected thread id, got %+v", created)
	}

	// Idempotent replay returns same thread ID.
	replayed, _ := mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Alpha.md",
		"quote":          "target",
		"line":           2,
		"body":           "please clarify",
		"author":         "reviewer",
		"idempotencyKey": "req-1",
	})
	if replayed["thread"].(map[string]any)["id"] != thID {
		t.Fatalf("idempotency key did not deduplicate: %+v", replayed)
	}

	// 3. Create comment on Beta.md, then Space-wide list.
	_, _ = mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":  "Beta.md",
		"quote": "Unique beta",
		"body":  "beta note",
	})

	listed, _ := mustControl(t, cfg, "doc.comments.list", map[string]any{
		"status": "open",
	})
	if int(listed["total"].(float64)) != 2 {
		t.Fatalf("expected 2 open comments across space, got %+v", listed)
	}

	// 4. Reply, edit, resolve, reopen, delete.
	replied, _ := mustControl(t, cfg, "doc.comments.reply", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
		"body":     "updated wording",
	})
	replyID := replied["reply"].(map[string]any)["id"].(string)

	mustControl(t, cfg, "doc.comments.edit", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
		"replyId":  replyID,
		"body":     "updated wording v2",
	})

	resBatch, _ := mustControl(t, cfg, "doc.comments.resolve", map[string]any{
		"path":      "Alpha.md",
		"threadIds": []string{thID, thID, "missing-id"},
	})
	rawRes, _ := json.Marshal(resBatch["results"])
	if !strings.Contains(string(rawRes), `"ok":true`) || !strings.Contains(string(rawRes), `"ok":false`) {
		t.Fatalf("unexpected batch resolve results: %s", string(rawRes))
	}

	// Reopen and read back.
	mustControl(t, cfg, "doc.comments.reopen", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	readRes, _ := mustControl(t, cfg, "doc.comments.read", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	if readRes["thread"].(map[string]any)["status"] != "open" {
		t.Fatalf("expected reopened status open, got %+v", readRes)
	}

	// Delete thread.
	mustControl(t, cfg, "doc.comments.delete", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	mustControlErr(t, cfg, "doc.comments.read", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
}

func TestCommentsPanelUIResolveAndVisibility(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Notes.md", "# Notes\n\nParagraph for commenting.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Notes.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{
		BlockID: leaf.ID,
		Start:   0,
		End:     9,
	})
	tt.Frame()

	if !a.doc.commentsOpen || !a.doc.commentsComposing {
		t.Fatal("expected comments panel open in composing mode")
	}

	a.doc.commentsDraftText = "UI test comment"
	a.submitCommentDraft(a.doc)
	tt.Frame()

	if len(a.doc.comments.Threads) != 1 {
		t.Fatalf("expected 1 thread after submit, got %d", len(a.doc.comments.Threads))
	}
	if spans := a.visibleCommentSpans(a.doc); len(spans) != 1 {
		t.Fatalf("expected 1 visible comment span, got %d", len(spans))
	}

	// Resolve thread -> hidden from visible spans by default.
	thID := a.doc.comments.Threads[0].ID
	a.toggleResolveComment(a.doc, thID)
	tt.Frame()
	if a.doc.comments.Threads[0].Status != comments.StatusResolved {
		t.Fatal("expected thread resolved")
	}
	if spans := a.visibleCommentSpans(a.doc); len(spans) != 0 {
		t.Fatalf("expected resolved comment span hidden by default, got %d", len(spans))
	}

	// Toggle show resolved -> span becomes visible again as resolved.
	a.toggleShowResolvedComments(a.doc)
	tt.Frame()
	if spans := a.visibleCommentSpans(a.doc); len(spans) != 1 || !spans[0].Resolved {
		t.Fatalf("expected resolved comment span visible when toggled, got %+v", spans)
	}
}

func TestSyncSavePendingAndIncrementalMerge(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Sync.md", "# Sync\n\nOriginal target line.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Sync.md")
	tt.Frame()

	// Edit body (dirty) and create a pending draft comment.
	a.doc.ed.Engine.Edit(func() {
		a.doc.ed.Doc.Blocks[1].Runs[0].Text = "Edited target line."
	})
	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 7, End: 13})
	a.doc.commentsDraftText = "pending across sync save"
	a.submitCommentDraft(a.doc)
	if !a.doc.comments.Threads[0].Pending {
		t.Fatal("expected thread to be Pending while doc is dirty")
	}

	// Synchronous save must persist the pending comment!
	if err := a.doc.save(); err != nil {
		t.Fatalf("sync save failed: %v", err)
	}
	if a.doc.comments.Threads[0].Pending {
		t.Fatal("expected Pending cleared after sync save")
	}

	// External writer adds a second thread directly to disk (simulating MCP).
	if _, err := comments.Update(sp.Root, "Sync.md", 0, func(dc *comments.DocumentComments) error {
		dc.Threads = append(dc.Threads, comments.Thread{
			ID:     "ext-thread",
			Status: comments.StatusOpen,
			Anchor: comments.CommentAnchor{BlockID: leaf.ID, Start: 0, End: 6, Quote: "Edited", Status: comments.AnchorAttached},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// UI replies to first thread: incremental update must NOT overwrite ext-thread!
	buf := a.doc.replyBufFor(a.doc.comments.Threads[0].ID)
	*buf = "UI reply"
	a.replyComment(a.doc, a.doc.comments.Threads[0].ID)

	loaded, err := comments.Load(sp.Root, "Sync.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Threads) != 2 {
		t.Fatalf("expected 2 threads preserved after UI reply merge, got %d", len(loaded.Threads))
	}
}

func TestIMECommitShiftsCommentAnchorWithoutCancel(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "IME.md", "target word\n"); err != nil {
		t.Fatal(err)
	}
	a.open("IME.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[0]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 6})
	a.doc.commentsDraftText = "watch target"
	a.submitCommentDraft(a.doc)

	// Simulate real IME preedit -> UnmarkText commit at offset 0 before "target".
	ls, ok := a.doc.ed.Engine.CaptureLeaf(0, 0)
	if !ok {
		t.Fatal("CaptureLeaf failed")
	}
	if !a.doc.ed.Engine.PreviewLeafReplace(0, 0, "中文") {
		t.Fatal("PreviewLeafReplace failed")
	}
	// CommitLeaf directly with same text ("UnmarkText") without calling RestoreLeaf first.
	if !a.doc.ed.Engine.CommitLeaf(ls, 0, 2, "中文") {
		t.Fatal("CommitLeaf failed")
	}

	got := a.doc.comments.Threads[0].Anchor
	if got.Status != comments.AnchorAttached || got.Start != 2 || got.End != 8 || got.Quote != "target" {
		t.Fatalf("expected anchor shifted to [2,8) after IME commit, got %+v", got)
	}
}

func TestControlDocCommentsExpectedRevZeroAndValidation(t *testing.T) {
	cfg := testControlConfig(t)
	spOut, _ := mustControl(t, cfg, "space.create", map[string]any{
		"name":   "校验测试",
		"switch": true,
	})
	spRoot := spOut["root"].(string)
	if err := vault.Write(spRoot, "Check.md", "# Check\n\nAlpha beta.\n"); err != nil {
		t.Fatal(err)
	}

	// Negative limit rejected.
	mustControlErr(t, cfg, "doc.comments.list", map[string]any{
		"limit": -1,
	})

	// expectedRev=0 succeeds on fresh doc, then fails on second create with expectedRev=0.
	mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":        "Check.md",
		"quote":       "Alpha",
		"body":        "first",
		"expectedRev": 0,
	})
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":        "Check.md",
		"quote":       "beta",
		"body":        "second",
		"expectedRev": 0,
	})
}

func TestR1PendingModifiedDuringSaveAndR6RepeatedCharsIMEUndo(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Repeated.md", "哈哈哈哈\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Repeated.md")
	tt.Frame()

	// Comment on second "哈" [1,2) in "哈哈哈哈".
	leaf := a.doc.ed.Doc.Blocks[0]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 1, End: 2})
	a.doc.commentsDraftText = "second ha"
	a.submitCommentDraft(a.doc)

	// R6: IME insert "哈" at offset 0 -> preedit -> CommitLeaf directly without RestoreLeaf.
	ls, ok := a.doc.ed.Engine.CaptureLeaf(0, 0)
	if !ok {
		t.Fatal("CaptureLeaf failed")
	}
	if !a.doc.ed.Engine.PreviewLeafReplace(0, 0, "哈") {
		t.Fatal("PreviewLeafReplace failed")
	}
	if !a.doc.ed.Engine.CommitLeaf(ls, 0, 1, "哈") {
		t.Fatal("CommitLeaf failed")
	}
	if got := a.doc.comments.Threads[0].Anchor; got.Start != 2 || got.End != 3 {
		t.Fatalf("R6 IME repeated char shifted wrong: expected [2,3), got [%d,%d)", got.Start, got.End)
	}

	// R6: Create a comment AFTER the edit, then Undo -> later comment moves back to [1,2).
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 2, End: 3})
	a.doc.commentsDraftText = "created after IME"
	a.submitCommentDraft(a.doc)

	// R1: Capture save snapshot, then reply & resolve the Pending thread before save completes.
	snap := a.doc.captureCommentsSaveSnapshot(a.doc.ed.Committed(), "digest-1")
	pID := a.doc.comments.Threads[1].ID
	*a.doc.replyBufFor(pID) = "reply during save"
	a.replyComment(a.doc, pID)
	a.toggleResolveComment(a.doc, pID)

	a.doc.syncCommentsOnSaveSnapshot(snap)
	loaded, err := comments.Load(sp.Root, "Repeated.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Threads) != 2 {
		t.Fatalf("expected 2 threads persisted, got %d", len(loaded.Threads))
	}
	var savedP comments.Thread
	for _, th := range loaded.Threads {
		if th.ID == pID {
			savedP = th
		}
	}
	if len(savedP.Replies) != 2 || savedP.Status != comments.StatusResolved {
		t.Fatalf("R1 lost reply/resolve added during save: %+v", savedP)
	}

	// Undo the IME insertion -> second thread (not in IME history snapshot) moves back to [1,2).
	a.doc.ed.Engine.Undo()
	if got := a.doc.comments.Threads[1].Anchor; got.Start != 1 || got.End != 2 {
		t.Fatalf("R6 undo uncovered thread shifted wrong: expected [1,2), got [%d,%d)", got.Start, got.End)
	}
}

func TestM12IdempotencyMismatchRejected(t *testing.T) {
	cfg := testControlConfig(t)
	spOut, _ := mustControl(t, cfg, "space.create", map[string]any{
		"name":   "幂等指纹",
		"switch": true,
	})
	spRoot := spOut["root"].(string)
	if err := vault.Write(spRoot, "Idem.md", "# Idem\n\nAlpha beta.\n"); err != nil {
		t.Fatal(err)
	}
	mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Idem.md",
		"quote":          "Alpha",
		"body":           "first body",
		"idempotencyKey": "k-same",
	})
	// Reusing same key with different body must fail instead of returning stale result.
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Idem.md",
		"quote":          "Alpha",
		"body":           "different body",
		"idempotencyKey": "k-same",
	})
}

func TestRestoreTrashPreservesBinItemOnCheckpointFailureAndRetriesCleanly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 does not block directory writes on Windows")
	}
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Note.md", "# Note\n\nTarget text.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Note.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 6})
	a.doc.commentsDraftText = "keep across failed checkpoint"
	a.submitCommentDraft(a.doc)

	// Delete Note.md to trashbin (with comment archive).
	kept, binOK, archID, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Note.md")
	if kErr != nil || !binOK || archID == "" {
		t.Fatalf("keepDeletedChecked failed: binOK=%v archID=%q err=%v", binOK, archID, kErr)
	}
	if err := os.Remove(filepath.Join(sp.Root, "Note.md")); err != nil {
		t.Fatal(err)
	}
	if err := comments.DeleteDocOrDir(sp.Root, "Note.md"); err != nil {
		t.Fatal(err)
	}

	// Create a conflicting "Note.md" so restore numbers it to "Note 2.md",
	// AND make .arcmd/comments/trash read-only so checkpoint write fails!
	if err := vault.Write(sp.Root, "Note.md", "# Conflict\n"); err != nil {
		t.Fatal(err)
	}
	trashDir := filepath.Join(sp.Root, comments.Dir, "trash")
	if err := os.Chmod(trashDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(trashDir, 0o755) }()

	a.restoreDeleted(kept)
	tt.Frame()

	// Body restored as "Note 2.md", AND trashbin item is preserved with RestoredPath!
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].RestoredPath != "Note 2.md" {
		t.Fatalf("expected trash item preserved with RestoredPath='Note 2.md', got %+v err=%v", items, err)
	}

	// Restore permissions and retry restoring the same trash item -> must NOT create "Note 3.md",
	// restores comments to "Note 2.md", and removes the trash item.
	if err := os.Chmod(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(items[0])
	tt.Frame()

	if _, err := os.Stat(filepath.Join(sp.Root, "Note 3.md")); !os.IsNotExist(err) {
		t.Fatal("retry restore should not create Note 3.md")
	}
	dc, err := comments.Load(sp.Root, "Note 2.md")
	if err != nil || len(dc.Threads) != 1 || dc.Threads[0].Replies[0].Body != "keep across failed checkpoint" {
		t.Fatalf("expected comments restored to Note 2.md, got dc=%+v err=%v", dc, err)
	}
	if rem, _ := a.bin.List(time.Now()); len(rem) != 0 {
		t.Fatalf("expected trash item removed after comment restore succeeded, got %+v", rem)
	}
}

func TestRestoreTrashRollsBackOnItemJSONWriteFailureAndReRestoresMissingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 does not block directory writes on Windows")
	}
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Doc.md", "# Doc\n\nBody text.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Doc.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 4})
	a.doc.commentsDraftText = "persist me"
	a.submitCommentDraft(a.doc)

	kept, binOK, _, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Doc.md")
	if kErr != nil || !binOK {
		t.Fatalf("keepDeletedChecked failed: binOK=%v err=%v", binOK, kErr)
	}
	if err := os.Remove(filepath.Join(sp.Root, "Doc.md")); err != nil {
		t.Fatal(err)
	}
	if err := comments.DeleteDocOrDir(sp.Root, "Doc.md"); err != nil {
		t.Fatal(err)
	}

	// 1. Make trash item directory read-only so item.json atomic write fails ->
	// RestorePreservingItem must roll back newly copied Doc.md and return an error.
	items, _ := a.bin.List(time.Now())
	if len(items) != 1 {
		t.Fatalf("expected 1 trash item, got %d", len(items))
	}
	binItemDir := filepath.Join(a.bin.Dir, items[0].ID)
	if err := os.Chmod(binItemDir, 0o555); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(kept)
	_ = os.Chmod(binItemDir, 0o755)
	if _, err := os.Stat(filepath.Join(sp.Root, "Doc.md")); !os.IsNotExist(err) {
		t.Fatal("expected Doc.md rolled back when item.json write failed")
	}

	// 2. Now make .arcmd/comments/trash read-only so body restores as Doc.md with RestoredPath,
	// then delete Doc.md before retrying -> retry must re-restore Doc.md rather than forgetting backup!
	trashDir := filepath.Join(sp.Root, comments.Dir, "trash")
	if err := os.Chmod(trashDir, 0o555); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(kept)
	_ = os.Chmod(trashDir, 0o755)

	items, _ = a.bin.List(time.Now())
	if len(items) != 1 || items[0].RestoredPath != "Doc.md" {
		t.Fatalf("expected trash item preserved with RestoredPath='Doc.md', got %+v", items)
	}
	// Remove the restored Doc.md before retry!
	if err := os.Remove(filepath.Join(sp.Root, "Doc.md")); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(items[0])
	tt.Frame()

	if _, err := os.Stat(filepath.Join(sp.Root, "Doc.md")); err != nil {
		t.Fatalf("expected Doc.md re-restored when previous target was missing: %v", err)
	}
	dc, err := comments.Load(sp.Root, "Doc.md")
	if err != nil || len(dc.Threads) != 1 {
		t.Fatalf("expected comments restored with Doc.md, got dc=%+v err=%v", dc, err)
	}
}

func TestRestoreTrashRewritesAssetsOnReRestoreAndRetryDoesNotConsumeMissingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 does not block directory writes on Windows")
	}
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Pic.md", "# Pic\n\nTarget caption.\n\n![img](Pic.assets/p.png)\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sp.Root, "Pic.assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "Pic.assets", "p.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.open("Pic.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 6})
	a.doc.commentsDraftText = "pic comment"
	a.submitCommentDraft(a.doc)
	if len(a.doc.comments.Threads) != 1 {
		t.Fatalf("expected 1 comment thread created, got %d", len(a.doc.comments.Threads))
	}

	kept, binOK, _, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Pic.md")
	if kErr != nil || !binOK {
		t.Fatalf("keepDeletedChecked failed: binOK=%v err=%v", binOK, kErr)
	}
	_ = os.Remove(filepath.Join(sp.Root, "Pic.md"))
	_ = os.RemoveAll(filepath.Join(sp.Root, "Pic.assets"))
	_ = comments.DeleteDocOrDir(sp.Root, "Pic.md")

	// Conflict at Pic.md; first restore lands at Pic 2.md + Pic 2.assets while comment restore fails.
	_ = vault.Write(sp.Root, "Pic.md", "# Conflict\n")
	trashDir := filepath.Join(sp.Root, comments.Dir, "trash")
	_ = os.Chmod(trashDir, 0o555)
	a.restoreDeleted(kept)
	_ = os.Chmod(trashDir, 0o755)

	// Delete Pic 2.md (leaving Pic 2.assets) -> command-palette retry must NOT consume archive;
	// then re-restore from trashbin -> lands at Pic 3.md with rewritten Pic 3.assets/p.png + comments!
	_ = os.Remove(filepath.Join(sp.Root, "Pic 2.md"))
	a.retryPendingCommentRestores()
	items, _ := a.bin.List(time.Now())
	if len(items) != 1 {
		t.Fatalf("expected trash item preserved when target missing, got %+v", items)
	}
	a.restoreDeleted(items[0])
	tt.Frame()

	md3, err := vault.Read(sp.Root, "Pic 3.md")
	if err != nil {
		t.Fatalf("expected Pic 3.md restored: %v", err)
	}
	if !strings.Contains(md3, "Pic%203.assets/p.png") && !strings.Contains(md3, "Pic 3.assets/p.png") {
		t.Fatalf("expected asset link rewritten to Pic 3.assets/p.png, got %q", md3)
	}
	dc, err := comments.Load(sp.Root, "Pic 3.md")
	if err != nil || len(dc.Threads) != 1 {
		t.Fatalf("expected comments restored to Pic 3.md, got dc=%+v err=%v", dc, err)
	}
}

func TestCommentsPanelSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the inline comments panel")
	sample := "# 需求评审：行内批注\n\n" +
		"选中任意正文即可创建一条行内批注，右侧栏会同步展示上下文引用、回复记录与解决状态。\n\n" +
		"当文档同时包含未解决与已解决的批注时，可以通过顶部的开关切换是否显示已解决项，高亮样式也会区分当前激活与已解决状态。\n\n" +
		"```go\nfunc hello() string {\n    return \"comments\"\n}\n```\n"

	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"comments-light", false},
		{"comments-dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1360, 860)
			tt.SetDark(tc.dark)
			openSample(t, a, "Comments.arcmd", sample)
			settle(tt)

			if len(a.doc.ed.Doc.Blocks) < 3 {
				t.Fatalf("unexpected block count: %d", len(a.doc.ed.Doc.Blocks))
			}
			b1 := a.doc.ed.Doc.Blocks[1]
			b2 := a.doc.ed.Doc.Blocks[2]

			// Thread 1: open with a reply, selected.
			a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: b1.ID, Start: 6, End: 14})
			a.doc.commentsDraftText = "这里的交互文案可以再精简一点，突出选中即批注。"
			a.submitCommentDraft(a.doc)

			// Thread 2: resolved, shown via toggleShowResolvedComments.
			a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: b2.ID, Start: 9, End: 21})
			a.doc.commentsDraftText = "已解决的批注折叠/淡色展示已确认。"
			a.submitCommentDraft(a.doc)

			if len(a.doc.comments.Threads) != 2 {
				t.Fatalf("expected 2 threads, got %d", len(a.doc.comments.Threads))
			}
			tid1 := a.doc.comments.Threads[0].ID
			tid2 := a.doc.comments.Threads[1].ID

			*a.doc.replyBufFor(tid1) = "收到，我把提示改成「选中文字添加批注」。"
			a.replyComment(a.doc, tid1)
			a.toggleResolveComment(a.doc, tid2)
			a.toggleShowResolvedComments(a.doc)
			a.selectCommentThread(a.doc, tid1)

			settle(tt)
			savePNG(t, filepath.Join(dir, tc.name+".png"), tt)
		})
	}
}
