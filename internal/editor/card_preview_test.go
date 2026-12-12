package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCardSelectionMarkdown(t *testing.T) {
	const inline = "Before $x^2$ after"
	const display = "$$\n\\mathcal I_1=\\operatorname{Diag}(1,3)\n$$"
	const body = "# Heading\n\n" + inline + "\n\n" + display
	e, _ := newTester("---\nprivate: example\n---\n\n" + body)
	leaves := e.Doc.Leaves()
	check := func(want, wantID string) {
		t.Helper()
		got, id := e.CardSelectionMarkdown()
		if strings.TrimSpace(got) != want || id != wantID {
			t.Fatalf("selected %q at %q, want %q at %q", got, id, want, wantID)
		}
	}
	e.SetSelection(leaves[2].Start, leaves[2].Start)
	check(display, leaves[2].Block.ID)
	e.SetSelection(leaves[1].Start+7, leaves[1].End-6)
	check("$x^2$", leaves[1].Block.ID)
	e.SetSelection(0, e.Len())
	check(body, leaves[0].Block.ID)
	e.SetSelection(e.Len(), 0)
	check(body, leaves[0].Block.ID)
	e.SelectBlocks(leaves[1].Block.ID, leaves[2].Block.ID)
	check(inline+"\n\n"+display, leaves[1].Block.ID)
}

func TestCardPreviewTypesetsCompleteFormulas(t *testing.T) {
	const fraction = "$$\n\\frac{1}{2}\n$$"
	const literal = "Legacy g=(1,1)^\\top and `$example$`."
	layout := func(md string) *Editor {
		e := newReadOnlySection(ImportMarkdown(md))
		e.layout(Options{Width: 280, Theme: ui.LightTheme(), FullWidth: true, FontSize: 13})
		return e
	}
	// Old bare TeX and a code span containing dollars stay ordinary text.
	e := layout("Inline $g=(1,1)^\\top$.\n\n" + fraction + "\n\n" + literal)
	if len(e.rows) != 3 || len(e.rows[0].layout.objects) != 1 || e.rows[0].layout.objects[0].box == nil ||
		e.rows[1].math == nil || !e.rows[1].mathHidden || e.rows[1].mathErr != "" ||
		len(e.rows[2].layout.objects) != 0 {
		t.Fatal("expected one inline formula, one display formula and a literal paragraph")
	}
	if full := e.previewBottom(0); full != e.contentEnd {
		t.Fatalf("full preview ends at %v, want %v", full, e.contentEnd)
	}
	for _, tc := range []struct {
		editor *Editor
		row    int
	}{{e, 1}, {layout(fraction), 0}} {
		r := tc.editor.indexedRow(tc.row)
		top := r.rect.Y + r.mathTop
		height := (r.math.Ascent + r.math.Descent) * r.mathScale
		want := top
		if tc.row == 0 {
			want += height // the first formula fits by scaling
		}
		if got := tc.editor.previewBottom(top + height/2 - sectionInsetY); got != want {
			t.Fatalf("excerpt through formula in row %d ends at %v, want %v", tc.row, got, want)
		}
	}
}

func TestCardExcerptOfTableCellsKeepsMarkdown(t *testing.T) {
	e, _ := newTester("| Heading | Value | Ignored |\n| --- | --- | --- |\n| **speed** | $v^2$ | other |")
	table := e.Doc.Blocks[0]
	leaves := e.Doc.Leaves()
	e.SetSelection(leaves[3].Start, leaves[4].End)
	body, source := e.CardSelectionMarkdown()
	if source != table.ID || !strings.Contains(body, "**speed**") || !strings.Contains(body, "$v^2$") ||
		strings.Contains(body, "other") || strings.Contains(body, "Heading") {
		t.Fatalf("selected cells = %q, source %q", body, source)
	}
}
