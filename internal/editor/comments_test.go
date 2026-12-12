package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestSelectionBarCommentButtonAndCodeBlock(t *testing.T) {
	doc := document.New()
	doc.Blocks = []*document.Block{
		document.NewBlock("paragraph", "😀 hello comment"),
		{ID: document.NewID(), Kind: "code", Language: "go", Runs: []document.Run{{Text: "func main() {}"}}},
	}
	e := FromDocument(doc)

	var got []CommentSelection
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(e, Options{
			Width: w,
			Theme: c.Theme(),
			OnCommentSelection: func(sel CommentSelection) {
				got = append(got, sel)
			},
		})
	}, 900, 600)
	e.Focus()
	tt.Frame()

	// 1. Select "hello" in paragraph with emoji prefix ("😀 " = 3 UTF-16 units).
	start := ui.UTF16Len("😀 ")
	end := ui.UTF16Len("😀 hello")
	e.SetSelection(start, end)
	tt.Frame()

	if err := tt.Click("添加评论"); err != nil {
		t.Fatalf("click 添加评论 on selection bar: %v", err)
	}
	tt.Frame()

	if len(got) != 1 {
		t.Fatalf("expected 1 comment selection callback, got %d", len(got))
	}
	if got[0].BlockID != e.Doc.Blocks[0].ID || got[0].Start != 3 || got[0].End != 8 {
		t.Fatalf("unexpected comment selection snapshot: %+v", got[0])
	}

	// 2. Code block selection cannot inline-format, but CAN comment.
	codeLeaf, ok := e.Engine.LeafByID(e.Doc.Blocks[1].ID)
	if !ok {
		t.Fatal("missing code leaf")
	}
	e.SetSelection(codeLeaf.Start+5, codeLeaf.Start+9)
	tt.Frame()
	if !e.CanCommentSelection() {
		t.Fatal("expected CanCommentSelection true inside code block")
	}
	if err := tt.Click("添加评论"); err != nil {
		t.Fatalf("click 添加评论 on code block selection bar: %v", err)
	}
	tt.Frame()
	if len(got) != 2 || got[1].BlockID != e.Doc.Blocks[1].ID || got[1].Start != 5 || got[1].End != 9 {
		t.Fatalf("unexpected code block comment selection: %+v", got)
	}

	// 3. Cross-block selection cannot comment.
	e.SetSelection(0, codeLeaf.Start+2)
	tt.Frame()
	if e.CanCommentSelection() {
		t.Fatal("expected CanCommentSelection false across blocks")
	}
}

func TestCommentHighlightClickAndScrollToFolded(t *testing.T) {
	doc := document.New()
	toggle := document.NewBlock("toggle", "折叠区域")
	toggle.Folded = true
	child := document.NewBlock("paragraph", "hidden target line")
	child.Indent = 1
	top := document.NewBlock("paragraph", "click alpha target")
	doc.Blocks = []*document.Block{top, toggle, child}
	e := FromDocument(doc)

	spans := []CommentSpan{{
		ThreadID: "th-1",
		BlockID:  e.Doc.Blocks[0].ID,
		Start:    6,
		End:      11, // "alpha"
	}}
	show := ui.NewSignal(true)
	var clicked []string
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		ui.Dynamic(func() {
			var cur []CommentSpan
			if show.Get() {
				cur = spans
			}
			View(e, Options{
				Width:    w,
				Theme:    c.Theme(),
				Comments: cur,
				OnCommentClick: func(id string) {
					clicked = append(clicked, id)
				},
			})
		})
	}, 900, 600)
	e.Focus()
	tt.Frame()

	// Click inside "alpha" comment span.
	first, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 8, End: 8})
	if !ok {
		t.Fatal("BoundsForRange failed")
	}
	tt.ClickAt(ui.Point{X: first.X + 2, Y: first.Y + first.H/2})
	tt.Frame()
	if len(clicked) != 1 || clicked[0] != "th-1" {
		t.Fatalf("expected click on comment span to fire th-1, got %v", clicked)
	}

	// Hide resolved/clear comments -> clicking same point no longer fires.
	show.Set(false)
	tt.Frame()
	tt.ClickAt(ui.Point{X: first.X + 2, Y: first.Y + first.H/2})
	tt.Frame()
	if len(clicked) != 1 {
		t.Fatalf("expected no click callback when comment span hidden, got %v", clicked)
	}

	// ScrollToComment unfolds folded toggle ancestor and locates child block.
	childID := e.Doc.Blocks[2].ID
	if !e.ScrollToComment(childID, 7, 13) {
		t.Fatal("ScrollToComment returned false")
	}
	tt.Frame()
	if e.Engine.IsFolded(e.Doc.Blocks[1]) {
		t.Fatal("expected ScrollToComment to unfold toggle block")
	}
}
