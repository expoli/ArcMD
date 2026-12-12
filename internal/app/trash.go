package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// Recently deleted (package trashbin): what goes to the system's trash
// from ArcMD is copied first, so that the library's page can list it and
// put it back where it was for thirty days (library.go).

func (a *App) hasOtherDocRefsUnderDir(sp *space.Space, excludeDocRel, dirFull string) bool {
	if sp == nil || sp.IsExternal() || dirFull == "" {
		return false
	}
	dirCanon := canonicalPath(dirFull)
	prefix := dirCanon + string(filepath.Separator)
	refs := a.collectSpaceAttachmentRefsExcept(sp, false, excludeDocRel)
	for refCanon, n := range refs {
		if n > 0 && (refCanon == dirCanon || strings.HasPrefix(refCanon, prefix)) {
			return true
		}
	}
	return false
}

func (a *App) exclusiveDocAssetsForTrash(sp *space.Space, rel string) (assetsRel, assetsFull string, ok bool) {
	if sp == nil || sp.IsExternal() || !vault.IsDocument(rel) {
		return "", "", false
	}
	if ar, af, ok := vault.ExclusiveDocAssets(sp.Root, rel); ok {
		return ar, af, true
	}
	if ar, af, ok := vault.ExclusiveDocSubdirAssets(sp.Root, rel, attachmentAssetsName(sp)); ok {
		if !a.hasOtherDocRefsUnderDir(sp, rel, af) {
			return ar, af, true
		}
	}
	return "", "", false
}

// keepDeletedAsset backs up non-document asset files (images/attachments)
// before deletion; document and folder deletions must use keepDeletedChecked.
func (a *App) keepDeletedAsset(spaceID, spaceName, root, rel string) (trashbin.Item, bool) {
	if vault.IsDocument(rel) {
		return trashbin.Item{}, false
	}
	it, ok, _, _ := a.keepDeletedChecked(spaceID, spaceName, root, rel)
	return it, ok
}

// keepDeletedChecked copies the file or folder at rel of the space before it goes
// to the trash. Even when the document body is omitted (e.g. TooLarge), comments
// are still backed up; failing to back up comments aborts deletion.
func (a *App) keepDeletedChecked(spaceID, spaceName, root, rel string) (trashbin.Item, bool, string, error) {
	var assetsRel string
	if sp := a.state.Get(spaceID); sp != nil && !sp.IsExternal() && vault.IsDocument(rel) {
		if ar, _, ok := a.exclusiveDocAssetsForTrash(sp, rel); ok {
			assetsRel = ar
		}
	}
	it, err := a.bin.AddWithAssets(spaceID, spaceName, root, rel, assetsRel, time.Now())
	binOK := err == nil
	commentArchiveID := ""
	if binOK {
		commentArchiveID = it.ID
	} else {
		if trashbin.TooLarge(err) {
			a.notify("「%s」太大，ArcMD 不保留副本，可在系统废纸篓中找回。", path.Base(rel))
		}
		commentArchiveID = comments.NewID()
	}
	if sp := a.state.Get(spaceID); sp != nil && !sp.IsExternal() {
		if bErr := comments.BackupTrash(root, rel, commentArchiveID); bErr != nil {
			if binOK {
				_ = a.bin.Forget(it)
			}
			return trashbin.Item{}, false, "", fmt.Errorf("备份评论失败：%w", bErr)
		}
	} else {
		commentArchiveID = ""
	}
	return it, binOK, commentArchiveID, nil
}

// trashDocOrItem moves full to the system trash and, when rel exclusively owns
// a sibling "<stem>.assets" or "<assets>/<stem>" directory on disk, moves that
// directory to the trash alongside it.
func (a *App) trashDocOrItem(sp *space.Space, rel, full string) error {
	var assetsFull, assetsParent string
	if sp != nil && !sp.IsExternal() {
		if _, af, ok := a.exclusiveDocAssetsForTrash(sp, rel); ok {
			assetsFull = af
			if vault.IsDocument(rel) {
				if _, subFull, subOK := vault.ExclusiveDocSubdirAssets(sp.Root, rel, attachmentAssetsName(sp)); subOK && subFull == af {
					assetsParent = filepath.Dir(af)
				}
			}
		}
	}
	if err := a.trashItem(full); err != nil {
		return err
	}
	if sp != nil && !sp.IsExternal() {
		if dErr := comments.DeleteDocOrDir(sp.Root, rel); dErr != nil {
			a.notify("清理「%s」的评论存储失败：%v", path.Base(rel), dErr)
		}
	}
	if assetsFull != "" {
		_ = a.trashItem(assetsFull)
		if assetsParent != "" {
			if entries, err := os.ReadDir(assetsParent); err == nil && len(entries) == 0 {
				_ = os.Remove(assetsParent)
			}
		}
	}
	return nil
}

// restoreDeleted puts the item back in its space, numbered when its name
// is taken, and opens it when it is a document of the active space.
func (a *App) restoreDeleted(it trashbin.Item) {
	sp := a.state.Get(it.Space)
	if sp == nil {
		a.notify("「%s」所在的空间「%s」已从 ArcMD 移除，无法恢复。", it.Name(), it.SpaceName)
		return
	}
	updatedIt, rel, bodyCopied, err := a.bin.RestorePreservingItem(it, sp.Root)
	if err != nil {
		a.notify("恢复「%s」失败。%v", it.Name(), err)
		return
	}
	if bodyCopied && updatedIt.Assets && rel != updatedIt.Path && vault.IsDocument(rel) {
		rewriteRestoredDocAssets(sp.Root, updatedIt.Path, rel, attachmentAssetsName(sp), updatedIt.AssetsRel)
	}
	var commentRestoreErr error
	if !sp.IsExternal() {
		if rErr := comments.RestoreTrash(sp.Root, updatedIt.ID, updatedIt.Path, rel); rErr != nil {
			commentRestoreErr = rErr
			a.notify("「%s」正文已恢复，但评论恢复失败（可重新恢复或运行「重试恢复评论」）：%v", updatedIt.Name(), rErr)
		} else {
			_ = comments.RetryPendingTrashRestores(sp.Root)
			_ = a.bin.Forget(updatedIt)
		}
	} else {
		_ = a.bin.Forget(updatedIt)
	}
	a.invalidateResolvedImages()
	a.invalidateConflictsCache()
	a.library.items, a.library.err = a.bin.List(time.Now())
	if sp == a.state.ActiveSpace() {
		a.refreshTree()
		if dir := path.Dir(rel); dir != "." {
			sp.SetExpanded(dir, true)
		}
		if vault.IsDocument(rel) {
			a.closeLibrary()
			a.open(rel)
		}
	}
	if commentRestoreErr == nil {
		a.notify("已恢复「%s」到 %s / %s", path.Base(rel), sp.Name, strings.TrimSuffix(rel, "/"+path.Base(rel)))
	}
}

func (a *App) retryPendingCommentRestores() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		return
	}
	var firstErr error
	if items, lErr := a.bin.List(time.Now()); lErr == nil {
		for _, it := range items {
			if it.Space != sp.ID || it.RestoredPath == "" {
				continue
			}
			if target, rErr := vault.Resolve(sp.Root, it.RestoredPath); rErr == nil {
				if _, stErr := os.Lstat(target); stErr == nil {
					if cErr := comments.RestoreTrash(sp.Root, it.ID, it.Path, it.RestoredPath); cErr != nil {
						if firstErr == nil {
							firstErr = cErr
						}
					} else {
						_ = a.bin.Forget(it)
					}
				} else if firstErr == nil {
					firstErr = fmt.Errorf("已恢复的正文 %q 不存在，请在废纸篓重新恢复该条目", it.RestoredPath)
				}
			}
		}
		a.library.items, a.library.err = a.bin.List(time.Now())
	}
	if err := comments.RetryPendingTrashRestores(sp.Root); err != nil && firstErr == nil {
		firstErr = err
	}
	if firstErr != nil {
		a.notify("重试恢复评论失败：%v", firstErr)
		return
	}
	for _, d := range a.residentDocuments() {
		if d.space == sp && d.supportsComments() {
			a.reloadDocCommentsFromDisk(d)
		}
	}
	a.notify("已完成待恢复评论的迁移。")
}
