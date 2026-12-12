package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const commentsPanelWidth float32 = 296

func (d *document) supportsComments() bool {
	return d != nil && d.ed != nil && d.space != nil && !d.space.IsExternal() && d.space.Root != "" && d.rel != "" &&
		!d.isWhiteboard() && !d.isDatabase() && !d.isPDF() && !d.isBook() && !d.isMDZ()
}

func (a *App) initDocComments(d *document) {
	if !d.supportsComments() {
		return
	}
	loaded, err := comments.Load(d.space.Root, d.rel)
	if err != nil {
		d.commentsErr = err
		d.comments = comments.NewSession(d.rel, nil)
	} else {
		d.commentsErr = nil
		d.comments = comments.NewSession(d.rel, loaded)
		d.comments.RebindFromDisk(d.ed.Doc)
	}
	d.commentsReplyBuf = make(map[string]*string)
	d.commentsUnsub = d.ed.Engine.SubscribeTx(func(ev model.TxEvent) {
		if d.comments != nil {
			d.comments.ApplyTx(ev)
			a.modelChanged()
		}
	})
}

func (d *document) closeComments() {
	if d == nil {
		return
	}
	if d.commentsUnsub != nil {
		d.commentsUnsub()
		d.commentsUnsub = nil
	}
}

func (d *document) replyBufFor(threadID string) *string {
	if d.commentsReplyBuf == nil {
		d.commentsReplyBuf = make(map[string]*string)
	}
	if p, ok := d.commentsReplyBuf[threadID]; ok {
		return p
	}
	str := ""
	d.commentsReplyBuf[threadID] = &str
	return &str
}

func (d *document) captureCommentsSaveSnapshot(savedDoc *model.Document, digest string) *comments.SaveSnapshot {
	if d == nil || d.comments == nil || !d.supportsComments() {
		return nil
	}
	snap := d.comments.CaptureSaveSnapshot(savedDoc, digest)
	return &snap
}

func (d *document) syncCommentsOnSaveSnapshot(snap *comments.SaveSnapshot) {
	if d == nil || d.comments == nil || snap == nil || !d.supportsComments() {
		return
	}
	if !d.comments.HasPending() && d.comments.BaseDocumentDigest == snap.Digest && len(snap.PendingCopies) == 0 {
		return
	}
	if len(d.comments.Threads) == 0 && len(d.comments.DeletedIDs) == 0 && !d.comments.HasPending() && len(snap.PendingCopies) == 0 && len(snap.SavedAnchors) == 0 {
		d.comments.BaseDocumentDigest = snap.Digest
		return
	}
	livePending := d.comments.LiveThreadsForSave(*snap)
	updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
		dc.BaseDocumentDigest = snap.Digest
		kept := make([]comments.Thread, 0, len(dc.Threads)+len(livePending))
		existingIDs := make(map[string]bool, len(dc.Threads))
		for i := range dc.Threads {
			id := dc.Threads[i].ID
			if d.comments.DeletedIDs[id] {
				continue
			}
			existingIDs[id] = true
			if a, ok := snap.SavedAnchors[id]; ok {
				dc.Threads[i].Anchor = a
			}
			kept = append(kept, dc.Threads[i])
		}
		for _, pending := range livePending {
			if !existingIDs[pending.ID] {
				kept = append(kept, pending)
			}
		}
		dc.Threads = kept
		return true, nil
	})
	if err != nil {
		d.comments.Dirty = true
		d.commentsErr = err
		return
	}
	d.comments.AcknowledgeSave(*snap, updated.CommentsRevision)
	d.comments.MergeFromDisk(updated, d.ed.Doc, d.dirty())
	d.commentsErr = nil
}

func (d *document) flushPendingCommentsIfClean() {
	if d == nil || d.comments == nil || !d.supportsComments() || !d.comments.HasPending() {
		return
	}
	if d.dirty() {
		return
	}
	digest := ""
	if d.diskText != "" {
		digest = comments.DocumentDigest([]byte(d.diskText))
	} else if full, err := resolveFile(d.space, d.rel); err == nil {
		if raw, readErr := os.ReadFile(full); readErr == nil {
			digest = comments.DocumentDigest(raw)
		}
	}
	var doc *model.Document
	if d.source {
		doc = editor.ImportMarkdown(d.sourceEffectiveText())
	} else {
		doc = d.ed.Committed()
	}
	snap := d.captureCommentsSaveSnapshot(doc, digest)
	d.syncCommentsOnSaveSnapshot(snap)
}

func (a *App) reloadDocCommentsFromDisk(d *document) {
	if d == nil || !d.supportsComments() {
		return
	}
	loaded, err := comments.Load(d.space.Root, d.rel)
	if err != nil {
		d.commentsErr = err
		a.modelChanged()
		return
	}
	if d.comments == nil {
		d.comments = comments.NewSession(d.rel, loaded)
		d.comments.RebindFromDisk(d.ed.Doc)
	} else {
		d.comments.MergeFromDisk(loaded, d.ed.Doc, d.dirty())
	}
	d.commentsErr = nil
	a.modelChanged()
}

func (a *App) visibleCommentSpans(d *document) []editor.CommentSpan {
	if d == nil || d.comments == nil || len(d.comments.Threads) == 0 || d.source {
		return nil
	}
	out := make([]editor.CommentSpan, 0, len(d.comments.Threads))
	for _, th := range d.comments.Threads {
		if th.Status == comments.StatusResolved && !d.commentsShowResolved {
			continue
		}
		if th.Anchor.Status != comments.AnchorAttached {
			continue
		}
		out = append(out, editor.CommentSpan{
			ThreadID: th.ID,
			BlockID:  th.Anchor.BlockID,
			Start:    th.Anchor.Start,
			End:      th.Anchor.End,
			Resolved: th.Status == comments.StatusResolved,
			Active:   th.ID == d.commentsActiveID,
		})
	}
	return out
}

func (a *App) startCommentDraft(d *document, sel editor.CommentSelection) {
	if d == nil || !d.supportsComments() || d.source {
		return
	}
	cp := sel
	d.commentsOpen = true
	d.commentsComposing = true
	d.commentsDraftFocus = true
	d.commentsDraftSel = &cp
	d.commentsDraftText = ""
	d.commentsActiveID = ""
	a.modelChanged()
}

func (a *App) cancelCommentDraft(d *document) {
	if d == nil {
		return
	}
	d.commentsComposing = false
	d.commentsDraftFocus = false
	d.commentsDraftSel = nil
	d.commentsDraftText = ""
	a.modelChanged()
}

func (a *App) submitCommentDraft(d *document) {
	if d == nil || d.comments == nil || d.commentsDraftSel == nil {
		return
	}
	body := strings.TrimSpace(d.commentsDraftText)
	if body == "" {
		return
	}
	sel := *d.commentsDraftSel
	leaf, ok := d.ed.Engine.LeafByID(sel.BlockID)
	if !ok {
		a.notify(i18n.T("原选区已失效，请重新划词评论。"))
		a.cancelCommentDraft(d)
		return
	}
	anchor, err := comments.BuildAnchor(leaf.Block, sel.Start, sel.End)
	if err != nil {
		a.notify(i18n.T("无法为当前选区创建评论。"))
		a.cancelCommentDraft(d)
		return
	}
	now := time.Now().UTC()
	dirty := d.dirty()
	// Always start as Pending=true until disk persistence succeeds so a failed
	// write on a clean document keeps the thread in memory for retry.
	th := d.comments.CreateDraft(anchor, "me", body, true, now)
	d.commentsActiveID = th.ID
	d.commentsComposing = false
	d.commentsDraftFocus = false
	d.commentsDraftSel = nil
	d.commentsDraftText = ""

	if !dirty {
		digest := d.comments.BaseDocumentDigest
		if digest == "" {
			if full, rerr := resolveFile(d.space, d.rel); rerr == nil {
				if raw, readErr := os.ReadFile(full); readErr == nil {
					digest = comments.DocumentDigest(raw)
				}
			}
		}
		persisted := th.Clone()
		persisted.Pending = false
		updated, uerr := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			if digest != "" {
				dc.BaseDocumentDigest = digest
			}
			dc.Threads = append(dc.Threads, persisted)
			return true, nil
		})
		if uerr != nil {
			d.comments.Dirty = true
			d.commentsErr = uerr
			a.notify(i18n.T("保存评论失败：%v"), uerr)
		} else {
			for i := range d.comments.Threads {
				if d.comments.Threads[i].ID == th.ID {
					d.comments.Threads[i].Pending = false
					break
				}
			}
			d.comments.Dirty = d.comments.HasPending()
			d.comments.SetSavedAnchor(th.ID, anchor)
			d.comments.MergeFromDisk(updated, d.ed.Doc, d.dirty())
			d.commentsErr = nil
		}
	}
	a.modelChanged()
}

func (a *App) replyComment(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	buf := d.replyBufFor(threadID)
	body := strings.TrimSpace(*buf)
	if body == "" {
		return
	}
	now := time.Now().UTC()
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		reply := comments.Reply{
			ID:        comments.NewID(),
			Author:    "me",
			Body:      body,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if d.comments.Threads[i].Pending {
			d.comments.Threads[i].Replies = append(d.comments.Threads[i].Replies, reply)
			d.comments.Threads[i].UpdatedAt = now
			*buf = ""
			d.comments.BumpOverlay()
			a.modelChanged()
			return
		}
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID == threadID {
					dc.Threads[j].Replies = append(dc.Threads[j].Replies, reply)
					dc.Threads[j].UpdatedAt = now
					return true, nil
				}
			}
			return false, comments.ErrThreadNotFound
		})
		if err != nil {
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			*buf = ""
			d.comments.MergeFromDisk(updated, d.ed.Doc, d.dirty())
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) toggleResolveComment(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	now := time.Now().UTC()
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		th := &d.comments.Threads[i]
		targetResolved := th.Status != comments.StatusResolved
		if th.Pending {
			if targetResolved {
				th.Status = comments.StatusResolved
				ts := now
				th.ResolvedAt = &ts
				th.ResolvedBy = "me"
				if !d.commentsShowResolved && d.commentsActiveID == threadID {
					d.commentsActiveID = ""
				}
			} else {
				th.Status = comments.StatusOpen
				th.ResolvedAt = nil
				th.ResolvedBy = ""
			}
			th.UpdatedAt = now
			d.comments.BumpOverlay()
			a.modelChanged()
			return
		}
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID != threadID {
					continue
				}
				if targetResolved {
					dc.Threads[j].Status = comments.StatusResolved
					ts := now
					dc.Threads[j].ResolvedAt = &ts
					dc.Threads[j].ResolvedBy = "me"
				} else {
					dc.Threads[j].Status = comments.StatusOpen
					dc.Threads[j].ResolvedAt = nil
					dc.Threads[j].ResolvedBy = ""
				}
				dc.Threads[j].UpdatedAt = now
				return true, nil
			}
			return false, comments.ErrThreadNotFound
		})
		if err != nil {
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			if targetResolved && !d.commentsShowResolved && d.commentsActiveID == threadID {
				d.commentsActiveID = ""
			}
			d.comments.MergeFromDisk(updated, d.ed.Doc, d.dirty())
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) deleteCommentThread(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		if d.comments.Threads[i].Pending {
			d.comments.MarkDeleted(threadID)
			d.comments.Threads = append(d.comments.Threads[:i], d.comments.Threads[i+1:]...)
			if d.commentsActiveID == threadID {
				d.commentsActiveID = ""
			}
			delete(d.commentsReplyBuf, threadID)
			d.comments.BumpOverlay()
			a.modelChanged()
			return
		}
		d.comments.MarkDeleted(threadID)
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID == threadID {
					dc.Threads = append(dc.Threads[:j], dc.Threads[j+1:]...)
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			d.comments.ClearDeleted(threadID)
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			d.comments.ClearDeleted(threadID)
			if d.commentsActiveID == threadID {
				d.commentsActiveID = ""
			}
			delete(d.commentsReplyBuf, threadID)
			d.comments.MergeFromDisk(updated, d.ed.Doc, d.dirty())
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) selectCommentThread(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	d.commentsOpen = true
	d.commentsActiveID = threadID
	for _, th := range d.comments.Threads {
		if th.ID == threadID && th.Anchor.Status == comments.AnchorAttached && !d.source {
			d.ed.ScrollToComment(th.Anchor.BlockID, th.Anchor.Start, th.Anchor.End)
			break
		}
	}
	a.modelChanged()
}

func (a *App) toggleCommentsPanel() {
	d := a.doc
	if d == nil || !d.supportsComments() {
		return
	}
	d.commentsOpen = !d.commentsOpen
	a.modelChanged()
}

func (a *App) toggleShowResolvedComments(d *document) {
	if d == nil {
		return
	}
	d.commentsShowResolved = !d.commentsShowResolved
	if d.comments != nil {
		d.comments.BumpOverlay()
	}
	a.modelChanged()
}

func (a *App) commentsOverlayGen(d *document) uint64 {
	if d == nil || d.comments == nil {
		return 0
	}
	return d.comments.OverlayGen
}

func (a *App) visibleThreadIDs(d *document) []string {
	if d == nil || d.comments == nil {
		return nil
	}
	ids := make([]string, 0, len(d.comments.Threads))
	for _, th := range d.comments.Threads {
		if th.Status == comments.StatusResolved && !d.commentsShowResolved {
			continue
		}
		ids = append(ids, th.ID)
	}
	return ids
}

func (a *App) findThread(d *document, threadID string) (comments.Thread, bool) {
	if d == nil || d.comments == nil {
		return comments.Thread{}, false
	}
	for _, th := range d.comments.Threads {
		if th.ID == threadID {
			return th, true
		}
	}
	return comments.Thread{}, false
}

func (a *App) commentsPanel(d *document) {
	dt := documentTheme(a.paperDark)
	acc := accentFill(a.look)
	ui.Column().Key("comments-panel").Style(
		s.Width(commentsPanelWidth),
		s.Shrink(0),
		s.MinHeight(0),
		s.BorderWidth(0, 0, 0, 1),
		s.BorderColor(dt.Border),
		s.Background(dt.Background),
	).Children(func() {
		// Header bar
		ui.Row().Style(
			s.Height(42),
			s.Padding(0, 12, 0, 12),
			s.Align(s.Center),
			s.Gap(8),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(dt.Border),
		).Children(func() {
			ui.Dynamic(func() {
				a.watchModel()
				openCount, resolvedCount := 0, 0
				if d.comments != nil {
					for _, th := range d.comments.Threads {
						if th.Status == comments.StatusResolved {
							resolvedCount++
						} else {
							openCount++
						}
					}
				}
				title := fmt.Sprintf("%s (%d)", i18n.T("评论"), openCount)
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(dt.Text), s.Grow(1))
				if resolvedCount > 0 || d.commentsShowResolved {
					label := i18n.T("显示已解决")
					if d.commentsShowResolved {
						label = i18n.T("隐藏已解决")
					}
					variant := sbtnGhost
					if d.commentsShowResolved {
						variant = sbtnSecondary
					}
					a.button("comments-toggle-resolved", label, variant, false).OnClick(func() {
						a.toggleShowResolvedComments(d)
					})
				}
			})
			ui.ButtonBase().Key("comments-close").Label(i18n.T("关闭评论")).Tooltip(i18n.T("关闭评论")).Style(
				s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(dt.Surface)),
			).OnClick(func() {
				d.commentsOpen = false
				a.modelChanged()
			}).Children(func() {
				ui.Icon(iconX).Style(s.FontSize(14), s.TextColor(dt.TextMuted))
			})
		})

		// Body: retained keyed rows avoid tearing down text inputs on each keystroke.
		ui.ScrollView().Key("comments-scroll").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Padding(10, 10, 12, 10), s.Gap(10)).Children(func() {
				ui.Show(func() bool {
					a.watchModel()
					return d.commentsErr != nil
				}, func() {
					ui.Dynamic(func() {
						a.watchModel()
						if d.commentsErr != nil {
							ui.Column().Style(s.Padding(8, 10, 8, 10), s.Radius(8), s.Background(dt.Danger.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(dt.Danger.Alpha(0.3))).Children(func() {
								ui.Text(d.commentsErr.Error()).Style(s.FontSize(12), s.TextColor(dt.Danger))
							})
						}
					})
				})

				ui.Show(func() bool {
					a.watchModel()
					return d.commentsComposing && d.commentsDraftSel != nil
				}, func() {
					a.commentDraftCard(d, dt, acc)
				})

				ui.For(func() []string {
					a.watchModel()
					return a.visibleThreadIDs(d)
				}, func(id string) string { return id }, func(id string) {
					a.commentThreadCard(d, id, dt, acc)
				})

				ui.Show(func() bool {
					a.watchModel()
					if d.commentsComposing {
						return false
					}
					return len(a.visibleThreadIDs(d)) == 0
				}, func() {
					ui.Dynamic(func() {
						a.watchModel()
						if d.comments == nil || len(d.comments.Threads) == 0 {
							ui.Column().Style(s.Padding(24, 12, 24, 12), s.Align(s.Center), s.Gap(6)).Children(func() {
								ui.Icon(iconMessageSquare).Style(s.FontSize(22), s.TextColor(dt.TextMuted))
								ui.Text(i18n.T("暂无评论")).Style(s.FontSize(13), s.TextColor(dt.TextMuted))
								ui.Text(i18n.T("选中正文内容后点击工具栏评论图标即可批注")).Style(s.FontSize(11.5), s.TextColor(dt.TextMuted))
							})
							return
						}
						ui.Column().Style(s.Padding(20, 12, 20, 12), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(i18n.T("所有评论均已解决")).Style(s.FontSize(12.5), s.TextColor(dt.TextMuted))
						})
					})
				})
			})
		})
	})
}

func (a *App) commentDraftCard(d *document, dt *ui.Theme, acc s.Color) {
	quote := ""
	if d.commentsDraftSel != nil {
		sel := *d.commentsDraftSel
		if leaf, ok := d.ed.Engine.LeafByID(sel.BlockID); ok {
			quote = comments.SliceUTF16(leaf.Block.Text(), sel.Start, sel.End)
		}
	}
	ui.Column().Key("comment-draft-card").Style(
		s.Padding(10, 10, 10, 10),
		s.Radius(10),
		s.Gap(8),
		s.Background(dt.Surface),
		s.BorderWidth(1),
		s.BorderColor(acc.Alpha(0.6)),
	).Children(func() {
		if quote != "" {
			ui.Text(fmt.Sprintf("“%s”", quote)).Style(s.FontSize(11.5), s.TextColor(dt.TextMuted), s.BorderWidth(0, 0, 0, 2), s.BorderColor(acc), s.Padding(0, 0, 0, 6))
		}
		in := a.textInput(&d.commentsDraftText).Placeholder(i18n.T("输入评论内容…"))
		in.Label(i18n.T("输入评论内容"))
		if d.commentsDraftFocus {
			d.commentsDraftFocus = false
			in.AutoFocus()
		}
		in.OnSubmit(func() { a.submitCommentDraft(d) })
		ui.Row().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
			a.button("comment-draft-cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
				a.cancelCommentDraft(d)
			})
			a.button("comment-draft-submit", i18n.T("发表"), sbtnPrimary, false).OnClick(func() {
				a.submitCommentDraft(d)
			})
		})
	})
}

func (a *App) commentThreadCard(d *document, threadID string, dt *ui.Theme, acc s.Color) {
	ui.Column().Key("comment-card:"+threadID).Style(
		s.Padding(10, 10, 10, 10),
		s.Radius(10),
		s.Gap(8),
		s.Background(dt.Surface),
		s.BorderWidth(1),
		s.BorderColor(dt.Border),
	).Children(func() {
		// Dynamic inner header/replies refresh without recreating the retained reply input below.
		ui.Dynamic(func() {
			a.watchModel()
			th, ok := a.findThread(d, threadID)
			if !ok {
				return
			}
			resolved := th.Status == comments.StatusResolved
			ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				quoteBtn := ui.ButtonBase().Key("comment-locate:"+th.ID).Style(
					s.Grow(1), s.MinWidth(0), s.Justify(s.Start), s.Padding(2, 4, 2, 6),
					s.BorderWidth(0, 0, 0, 2), s.BorderColor(acc.Alpha(0.75)), s.Cursor(s.CursorPointer),
				).OnClick(func() {
					a.selectCommentThread(d, th.ID)
				})
				quoteBtn.Children(func() {
					qText := th.Anchor.Quote
					if qText == "" {
						qText = i18n.T("(无引用)")
					}
					ui.Text(qText).Style(s.FontSize(11.5), s.TextColor(dt.TextMuted))
				})
				resolveTip := i18n.T("解决评论")
				if resolved {
					resolveTip = i18n.T("重新打开")
				}
				ui.ButtonBase().Key("comment-resolve:"+th.ID).Label(resolveTip).Tooltip(resolveTip).Style(
					s.Width(22), s.Height(22), s.Radius(5), s.Align(s.Center), s.Justify(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(dt.Background)),
				).OnClick(func() {
					a.toggleResolveComment(d, th.ID)
				}).Children(func() {
					ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(dt.Text))
				})
				ui.ButtonBase().Key("comment-delete:"+th.ID).Label(i18n.T("删除评论")).Tooltip(i18n.T("删除评论")).Style(
					s.Width(22), s.Height(22), s.Radius(5), s.Align(s.Center), s.Justify(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(dt.Background)),
				).OnClick(func() {
					a.deleteCommentThread(d, th.ID)
				}).Children(func() {
					ui.Icon(iconTrash).Style(s.FontSize(12), s.TextColor(dt.TextMuted))
				})
			})

			if th.Anchor.Status != comments.AnchorAttached {
				badge := i18n.T("原文位置待确认")
				switch th.Anchor.Status {
				case comments.AnchorDeleted:
					badge = i18n.T("原文已删除")
				case comments.AnchorAmbiguous:
					badge = i18n.T("存在多处匹配，位置待确认")
				}
				ui.Text(badge).Style(s.FontSize(11), s.TextColor(dt.Warning))
			}
			if th.Pending {
				ui.Text(i18n.T("待文档保存后落盘")).Style(s.FontSize(11), s.TextColor(dt.TextMuted))
			}

			for _, r := range th.Replies {
				ui.Column().Key("comment-reply:" + r.ID).Style(s.Gap(2)).Children(func() {
					author := r.Author
					if author == "" {
						author = "me"
					}
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(author).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(dt.Text))
						ui.Text(r.CreatedAt.Local().Format("01-02 15:04")).Style(s.FontSize(10.5), s.TextColor(dt.TextMuted))
					})
					ui.Text(r.Body).Style(s.FontSize(12.5), s.TextColor(dt.Text))
				})
			}
		})

		// Stable retained reply input bound directly to persistent *string pointer.
		buf := d.replyBufFor(threadID)
		in := a.textInput(buf).Placeholder(i18n.T("回复…"))
		in.OnSubmit(func() {
			a.replyComment(d, threadID)
		})
	})
}
