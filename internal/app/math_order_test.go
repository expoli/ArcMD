package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
)

func TestMathOrderRenderAndExport(t *testing.T) {
	a, tt := newTestApp(t)
	const source = `# Matrix order and calligraphic capitals

Inline $\mathcal I \preceq A_{\rm ref} \succeq I$.

$$
\mathcal{I} \preceq A_{\rm ref} \succeq I
$$

Inline alphabet: $\mathcal{ABCDEFGHIJKLMNOPQRSTUVWXYZ}$.

$$
\mathcal{ABCDEFGHIJKLMNOPQRSTUVWXYZ}
$$
`
	if err := writeNative(root(a), "Order.arcmd", source); err != nil {
		t.Fatal(err)
	}
	a.open("Order.arcmd")
	t.Run("Snapshot", func(t *testing.T) {
		dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render matrix order notation")
		tt.Frame()
		savePNG(t, filepath.Join(dir, "math-order.png"), tt)
	})

	a.exportPDF()
	finishTestPDF(t, a, tt)
	doc, err := pdfdoc.Open(filepath.Join(root(a), "Order.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	text := strings.Join(strings.Fields(doc.PageText(0)), "")
	for _, want := range []struct {
		text  string
		count int
	}{
		{"ℐ", 4}, {"⪯", 2}, {"ref", 2}, {"⪰", 2},
		{"𝒜ℬ𝒞𝒟ℰℱ𝒢ℋℐ𝒥𝒦ℒℳ𝒩𝒪𝒫𝒬ℛ𝒮𝒯𝒰𝒱𝒲𝒳𝒴𝒵", 2},
	} {
		if n := strings.Count(text, want.text); n != want.count {
			t.Errorf("PDF contains %q %d times, want %d in %q", want.text, n, want.count, text)
		}
	}
	if strings.Contains(text, `\`) {
		t.Errorf("PDF contains an unrendered command: %q", text)
	}
}
