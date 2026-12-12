package editor

import (
	"math"
	"runtime"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/tex"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

func TestMathFontCollectionPreservesFaces(t *testing.T) {
	data, err := mathFontCollection()
	if err != nil {
		t.Fatal(err)
	}
	collection, err := sfnt.ParseCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	files := append(mathPrimaryFaces[:], mathFallbackFaces[:]...)
	if collection.NumFonts() != len(files) {
		t.Fatalf("collection has %d faces, want %d", collection.NumFonts(), len(files))
	}
	for i, r := range []rune{'M', 'A', 'B', 'C', '∅', '∮'} {
		file := files[i]
		face, err := collection.Font(i)
		if err != nil {
			t.Fatal(err)
		}
		name, err := face.Name(nil, sfnt.NameIDPostScript)
		if err != nil || name != file {
			t.Fatalf("face %d: PostScript name = %q, want %q (%v)", i, name, file, err)
		}
		// Exercise cmap and outline tables after rebasing their offsets.
		glyph, err := face.GlyphIndex(nil, r)
		if err != nil || glyph == 0 {
			t.Fatalf("%s: glyph for %c = %d (%v)", file, r, glyph, err)
		}
		if outline, err := face.LoadGlyph(nil, glyph, fixed.I(20), nil); err != nil || len(outline) == 0 {
			t.Fatalf("%s: no outline for %c (%v)", file, r, err)
		}
	}
}

func TestMathDelimitersAndEmptySetFaces(t *testing.T) {
	assertMathGlyphAdvances(t, tex.FaceDefault, "KaTeX_Main-Regular", "∣∥∅")
	assertMathGlyphAdvances(t, tex.FaceAMS, "KaTeX_AMS-Regular", "∅")
}

func TestRelationSymbolsUseEmbeddedAMS(t *testing.T) {
	assertMathGlyphAdvances(t, tex.FaceDefault, "KaTeX_AMS-Regular", "⩽⩾∵∴")
}

func TestOrderRelationsUseEmbeddedMain(t *testing.T) {
	assertMathGlyphAdvances(t, tex.FaceDefault, "KaTeX_Main-Regular", "⪯⪰")
}

func TestIntegralGlyphsUseEmbeddedFallback(t *testing.T) {
	assertMathGlyphAdvances(t, tex.FaceDefault, "KaTeX_Main-Regular", "∫")
	assertMathGlyphAdvances(t, tex.FaceDefault, "KaTeX_Size1-Regular", "∬∭∮")
}

func TestMathPrimeClearsItalicInk(t *testing.T) {
	e := New("")
	const size = 32
	// Right ink edges in em from the embedded KaTeX italic and bold italic faces.
	for _, tc := range []struct {
		base     string
		rightInk float32
	}{
		{"P", .751}, {`\boldsymbol{P}`, .847}, {"x", .522},
	} {
		primed, err := tex.LayoutInline(tc.base+`_i^{\prime}`, size, e.mathMeasurer())
		if err != nil {
			t.Fatal(err)
		}
		power, err := tex.LayoutInline(tc.base+`_i^2`, size, e.mathMeasurer())
		if err != nil {
			t.Fatal(err)
		}
		prime, exponent := primed.Ops[1], power.Ops[1]
		if gap := prime.X - size*tc.rightInk; gap < size*.025 {
			t.Errorf("%s: prime starts only %.2f DIP beyond the ink", tc.base, gap)
		}
		if prime.Size >= size || prime.Y >= 0 || prime.Italic || prime.Text != "′" {
			t.Errorf("%s: expected a small upright superscript, got %+v", tc.base, prime)
		}
		if primed.Ops[2].X != power.Ops[2].X || (tc.base == "x") != (prime.X == exponent.X) {
			t.Errorf("%s: only the prime on an overhanging base should move", tc.base)
		}
	}
}

func TestMathTextRunDecorationHeight(t *testing.T) {
	e := New("")
	layout := func(src string) tex.Box {
		t.Helper()
		b, err := tex.LayoutInline(src, 20, e.mathMeasurer())
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	one, two := layout(`\overline{\mathrm{e}}`), layout(`\overline{\mathrm{ee}}`)
	a, b := one.Ops[len(one.Ops)-1], two.Ops[len(two.Ops)-1]
	if a.Kind != "rule" || b.Kind != "rule" || a.Y != b.Y || b.W <= a.W {
		t.Errorf("repeating a letter should only widen its overline: %+v, %+v", a, b)
	}
	one, two = layout(`\left(\mathrm{e}\right)`), layout(`\left(\mathrm{ee}\right)`)
	if one.Ops[0].Kind != two.Ops[0].Kind || one.Ascent != two.Ascent || one.Descent != two.Descent {
		t.Errorf("repeating a letter changed its fences: %s [%.2f, %.2f], %s [%.2f, %.2f]", one.Ops[0].Kind, one.Ascent, one.Descent, two.Ops[0].Kind, two.Ascent, two.Descent)
	}
}

func TestMathInkUnionAcrossFaces(t *testing.T) {
	// The italic A, descender and upright AMS symbol share a baseline.
	const run = "Ag⩽"
	var top, bottom float32
	for i, r := range run {
		lo, hi, ok := mathGlyphInk(tex.FaceDefault, string(r), 20, true, false)
		if !ok {
			t.Fatalf("missing embedded ink for %c", r)
		}
		if i == 0 {
			top, bottom = lo, hi
		} else {
			top, bottom = min(top, lo), max(bottom, hi)
		}
	}
	for _, scale := range []float32{1, 2} {
		if lo, hi, ok := mathGlyphInk(tex.FaceDefault, " "+run+" ", 20*scale, true, false); !ok || lo != top*scale || hi != bottom*scale {
			t.Errorf("%q ink at %gx = [%.2f, %.2f], %v; want [%.2f, %.2f]", run, scale, lo, hi, ok, top*scale, bottom*scale)
		}
	}
	for _, text := range []string{run + "汉", "e\u0301"} {
		if _, _, ok := mathGlyphInk(tex.FaceDefault, text, 20, true, false); ok {
			t.Errorf("%q needs shaped metrics", text)
		}
	}
	if lo, hi, ok := mathGlyphInk(tex.FaceDefault, "  ", 20, true, false); !ok || lo != 0 || hi != 0 {
		t.Errorf("spaces cover no ink, got [%.2f, %.2f], %v", lo, hi, ok)
	}
}

func TestMathInkCachesMissingRunes(t *testing.T) {
	for _, r := range []rune{'\x1b', '为', '🧪', '\u0301'} {
		for range 2 {
			if top, bottom, ok := mathGlyphInk(tex.FaceDefault, string(r), 20, false, false); ok || top != 0 || bottom != 0 {
				t.Fatalf("%U should use shaped metrics, got %g, %g, %v", r, top, bottom, ok)
			}
		}
		set := &mathInkSets()[0]
		set.mu.Lock()
		var ink mathInkBounds
		if r < rune(len(set.ascii)) {
			ink = set.ascii[r]
		} else {
			ink = set.other[r]
		}
		set.mu.Unlock()
		if ink.state != mathInkMissing {
			t.Errorf("%U: fallback was not cached: %+v", r, ink)
		}
	}
}

func TestMathInkOtherCacheStaysBounded(t *testing.T) {
	set := mathInkSet{other: make(map[rune]mathInkBounds)}
	set.loadGlyph('A')
	const first rune = 0x4e00
	for r := first; r <= first+2*mathInkOtherLimit; r++ {
		if ink := set.loadGlyph(r); ink.state != mathInkMissing || set.other[r] != ink {
			t.Fatalf("%U: did not record the new miss", r)
		}
		if n := len(set.other); n > mathInkOtherLimit {
			t.Fatalf("non-ASCII cache grew to %d entries", n)
		}
	}
	if set.other[first].state != mathInkUnchecked || set.ascii['A'].state != mathInkMissing {
		t.Fatal("resetting the non-ASCII cache must discard stale entries without touching ASCII")
	}
}

func TestMathGlyphCacheKeepsMetricsAndFallback(t *testing.T) {
	if err := loadMathFonts(); err != nil {
		t.Fatal(err)
	}
	e := New("")
	const text = "  Zμ汉e\u0301  "
	const size = 19.35
	glyph := e.glyphs(tex.FaceDefault, text, size, true, true)
	if same := e.glyphs(tex.FaceDefault, text, size+.01, true, true); same != glyph {
		t.Fatal("rounding to the same size should reuse the layout and metrics")
	}
	if other := e.glyphs(tex.FaceDefault, text, size+.05, true, true); other.layout == glyph.layout {
		t.Fatal("different sizes should not share a layout")
	}

	if main, ams := e.glyphs(tex.FaceDefault, "∅", size, false, false), e.glyphs(tex.FaceAMS, "∅", size, false, false); main.layout == ams.layout {
		t.Fatal("different faces should not share a layout")
	}

	style := textlayout.Font{Family: "KaTeX_Math, " + mathFont, Size: size, Italic: true, Weight: 700}

	rich := textlayout.ShapeRichText([]ui.Span{{Text: text, Style: s.Of(s.FontSize(size), s.Italic(true), s.FontWeight(700))}}, style.Style(), 0)
	w, _ := rich.Size()
	line := rich.Lines()[0]
	if glyph.width != w || glyph.ascent != line.Ascent || glyph.descent != line.Descent || glyph.baseline != line.Baseline {
		t.Errorf("cached (width, ascent, descent, baseline) = (%g, %g, %g, %g), want (%g, %g, %g, %g)",
			glyph.width, glyph.ascent, glyph.descent, glyph.baseline, w, line.Ascent, line.Descent, line.Baseline)
	}
}

func assertMathGlyphAdvances(t *testing.T, family tex.Face, faceName, symbols string) {
	t.Helper()
	if err := loadMathFonts(); err != nil {
		t.Fatal(err)
	}
	data, err := mathFonts.ReadFile("fonts/" + faceName + ".ttf")
	if err != nil {
		t.Fatal(err)
	}
	face, err := sfnt.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	e := New("")
	const size = 40
	for _, r := range symbols {
		glyph, err := face.GlyphIndex(nil, r)
		if err != nil || glyph == 0 {
			t.Fatalf("%s is missing %c: %v", faceName, r, err)
		}
		outline, err := face.LoadGlyph(nil, glyph, fixed.I(size), nil)
		if err != nil || len(outline) == 0 {
			t.Fatalf("%s has no outline for %c: %v", faceName, r, err)
		}
		advance, err := face.GlyphAdvance(nil, glyph, fixed.I(size), font.HintingNone)
		if err != nil {
			t.Fatal(err)
		}
		want := float64(advance) / 64
		if runtime.GOOS == "linux" {
			want = math.Round(want)
		}
		got := e.glyphs(family, string(r), size, false, false).width
		if math.Abs(float64(got)-want) > .05 {
			t.Errorf("%c advances %g, want %g from %s", r, got, want, faceName)
		}
	}
}
