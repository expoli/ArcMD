package tex

import (
	"strings"
	"unicode/utf8"
)

type layouter struct {
	m    Measure
	bold bool
}

// Metrics in em, after TeX's: the math axis, where fraction bars and
// operators center, above the baseline, and the size scripts and fractions
// shrink to.
const (
	axisHeight  = 0.25
	scriptScale = 0.72
	fracScale   = 0.86
	minSize     = 6
)

// place adds c's ops to the box with c's baseline origin at x, y.
func (b *Box) place(c Box, x, y float32) {
	start := len(b.Ops)
	b.Ops = append(b.Ops, c.Ops...)
	if x != 0 || y != 0 {
		for i := start; i < len(b.Ops); i++ {
			op := &b.Ops[i]
			op.X += x
			op.Y += y
			if len(op.Points) != 0 {
				// Stroke points are absolute; the child box remains unchanged.
				points := make([][2]float32, len(op.Points))
				for j, p := range op.Points {
					points[j] = [2]float32{p[0] + x, p[1] + y}
				}
				op.Points = points
			}
		}
	}
	b.Ascent = max(b.Ascent, c.Ascent-y)
	b.Descent = max(b.Descent, c.Descent+y)
	b.W = max(b.W, x+c.W)
}

func (l *layouter) text(s string, size float32, italic, bad bool) Box {
	return l.textIn(s, size, italic, bad, FaceDefault)
}

func (l *layouter) textIn(s string, size float32, italic, bad bool, face Face) Box {
	if s == "" {
		return Box{}
	}
	bold := l.bold && face != FaceAMS
	advance, a, d := l.m.Text(face, s, size, italic, bold)
	w := advance
	if italic {
		// Room for the slant of the last letter.
		w += size * 0.04
	}
	return Box{W: w, Ascent: a, Descent: d, Ops: []Op{{Kind: "text", Text: s, Size: size, W: advance, Italic: italic, Bold: bold, Error: bad, Face: face}}}
}

func smaller(size, scale float32) float32 { return max(minSize, size*scale) }

// class is the spacing class of an atom, after TeX's.
func class(n *node) string {
	if n.kind == "bold" && len(n.args[0]) == 1 {
		return class(n.args[0][0])
	}
	switch n.kind {
	case "bin", "rel", "open", "close", "punct", "mod":
		return n.kind
	case "xarrow":
		return "rel"
	case "bmod":
		return "bin"
	case "stacklabel":
		if n.text == "stackrel" {
			return "rel"
		}
		if body := n.args[0]; len(body) > 0 {
			if c := class(body[0]); c == "bin" || c == "rel" {
				return c
			}
		}
	case "not":
		if len(n.args) > 0 && len(n.args[0]) == 1 {
			return class(n.args[0][0])
		}
		return "rel"
	case "big", "func":
		return "op"
	case "space":
		return "space"
	case "delim", "frac", "hbrace":
		return "inner"
	case "matrix":
		switch n.env {
		case "pmatrix", "bmatrix", "Bmatrix", "vmatrix", "Vmatrix", "cases":
			return "inner"
		}
	}
	return "ord"
}

// Explicit space has width but is not a math atom. The surrounding atoms
// still determine automatic spacing and whether a sign is unary.
func adjacentAtomClass(classes []string, i, step int) string {
	for j := i + step; j >= 0 && j < len(classes); j += step {
		if classes[j] != "space" {
			return classes[j]
		}
	}
	return ""
}

// spacingBefore returns the automatic space before atom i, in em.
func spacingBefore(classes []string, i int) float32 {
	b := classes[i]
	if b == "space" {
		return 0
	}
	a := adjacentAtomClass(classes, i, -1)
	switch {
	case a == "" || a == "mod" || b == "mod":
		return 0
	case a == "rel" && b == "rel":
		return 0
	case a == "rel" || b == "rel":
		return 5.0 / 18
	case a == "bin" || b == "bin":
		return 4.0 / 18
	case a == "punct":
		return 3.0 / 18
	case a == "op" && (b == "ord" || b == "op" || b == "inner"), b == "op" && (a == "ord" || a == "close" || a == "op" || a == "inner"):
		return 3.0 / 18
	case a == "inner" && b != "close" && b != "punct", b == "inner" && a != "open":
		return 3.0 / 18
	}
	return 0
}

// atomClasses classifies top-level atoms and turns unary signs into ordinals.
func atomClasses(nodes []*node) []string {
	classes := make([]string, len(nodes))
	for i, n := range nodes {
		classes[i] = class(n)
	}
	// A binary operator with nothing to join on its left or right is a
	// sign: "-x", "(+1)", "a = -b", or "a mod -1".
	for i, c := range classes {
		if c != "bin" {
			continue
		}
		prev := adjacentAtomClass(classes, i, -1)
		next := adjacentAtomClass(classes, i, 1)
		if prev == "" || prev == "bin" || prev == "rel" || prev == "open" || prev == "punct" || prev == "op" || prev == "mod" ||
			next == "" || next == "rel" || next == "close" || next == "punct" || next == "mod" {
			classes[i] = "ord"
		}
	}
	return classes
}

func (l *layouter) placeAtoms(atoms []Box, classes []string, size float32) Box {
	var out Box
	x := float32(0)
	for i, b := range atoms {
		x += spacingBefore(classes, i) * size
		out.place(b, x, 0)
		x += b.W
		out.W = max(out.W, x)
	}
	if len(atoms) == 0 {
		// An empty list keeps the height of a line, as "{}" does.
		_, a, d := l.m.Text(FaceDefault, "x", size, false, l.bold)
		out.Ascent, out.Descent = a*0.6, d*0.2
	}
	return out
}

// list lays a list of atoms out on a line.
func (l *layouter) list(nodes []*node, size float32, display bool) Box {
	classes := atomClasses(nodes)
	atoms := make([]Box, len(nodes))
	for i, n := range nodes {
		atoms[i] = l.atom(n, size, display)
	}
	return l.placeAtoms(atoms, classes, size)
}

// listWrapped lays a list of atoms out, breaking before top-level relations or
// binary operators when the single-line width exceeds maxWidth.
func (l *layouter) listWrapped(nodes []*node, size, maxWidth float32, display bool) Box {
	classes := atomClasses(nodes)
	atoms := make([]Box, len(nodes))
	for i, n := range nodes {
		atoms[i] = l.atom(n, size, display)
	}
	single := l.placeAtoms(atoms, classes, size)
	if maxWidth <= 0 || maxWidth < size*3.5 || single.W <= maxWidth*1.05 || len(nodes) < 2 {
		return single
	}
	indent := size * 0.9
	type span struct{ a, b int }
	var spans []span
	start, lastRel, lastBin := 0, -1, -1
	curX := float32(0)
	for i := 0; i < len(nodes); i++ {
		if i == start {
			curX = 0
			if len(spans) > 0 {
				curX = min(indent, maxWidth*0.2)
			}
		} else {
			if classes[i] == "rel" {
				lastRel = i
			} else if classes[i] == "bin" {
				lastBin = i
			}
			curX += spacingBefore(classes[start:], i-start) * size
		}
		curX += atoms[i].W
		if curX > maxWidth {
			brk := lastBin
			if brk <= start {
				brk = lastRel
			} else if lastRel > start && len(spans) == 0 {
				// Prefer keeping the left-hand side with the first relation if
				// a binary break exists; otherwise break before the relation.
				_ = lastRel
			}
			if brk > start {
				spans = append(spans, span{start, brk})
				start = brk
				lastRel, lastBin = -1, -1
				i = start - 1
				continue
			}
		}
	}
	spans = append(spans, span{start, len(nodes)})
	if len(spans) <= 1 {
		return single
	}
	lines := make([]Box, len(spans))
	maxW := float32(0)
	for idx, sp := range spans {
		b := l.placeAtoms(atoms[sp.a:sp.b], classes[sp.a:sp.b], size)
		if idx > 0 {
			pad := min(indent, max(0, maxWidth-b.W))
			if pad > 0 {
				shifted := Box{}
				shifted.place(b, pad, 0)
				b = shifted
			}
		}
		lines[idx] = b
		maxW = max(maxW, b.W)
	}
	if maxW >= single.W {
		return single
	}
	gap := size * 0.26
	if display {
		gap = size * 0.3
	}
	out := Box{}
	y := float32(0)
	for i, b := range lines {
		if i > 0 {
			y += lines[i-1].Descent + gap + b.Ascent
		}
		out.place(b, 0, y)
	}
	out.W = maxW
	return out
}

// atom lays one atom out with its scripts.
func (l *layouter) atom(n *node, size float32, display bool) Box {
	var base Box
	switch n.kind {
	case "ord", "bin", "rel", "open", "close", "punct":
		switch n.text {
		case "∉":
			base = l.notIn(size)
		case "":
			_, a, d := l.m.Text(FaceDefault, "x", size, false, l.bold)
			base = Box{Ascent: a * .6, Descent: d * .2}
		default:
			base = l.textIn(n.text, size, n.italic, false, n.face)
		}
	case "error":
		base = l.text(n.text, size, false, true)
	case "text":
		base = l.text(n.text, size, n.italic, false)
	case "func":
		base = l.text(n.text, size, false, false)
	case "group":
		base = l.list(n.args[0], size, display)
	case "bold":
		// Keep the style inside the argument, including nested structures,
		// without changing following atoms or scripts outside the group.
		styled := *l
		styled.bold = true
		base = styled.list(n.args[0], size, display)
	case "space":
		return Box{W: n.space * size}
	case "boxed":
		base = boxed(l.list(n.args[0], size, true), size)
	case "mod":
		lead := size
		if !display {
			lead = size * (12.0 / 18)
		}
		base.place(l.text("mod", size, false, false), lead, 0)
		base.W += size / 3
	case "pmod", "pod":
		lead := size
		if !display {
			lead = size * (8.0 / 18)
		}
		base.place(l.text("(", size, false, false), lead, 0)
		if n.kind == "pmod" {
			base.place(l.text("mod", size, false, false), base.W, 0)
			base.W += size / 3
		}
		base.place(l.list(n.args[0], size, display), base.W, 0)
		base.place(l.text(")", size, false, false), base.W, 0)
	case "bmod":
		// With normal binary spacing (4 mu), this leaves 5 mu on each side.
		base.place(l.text("mod", size, false, false), size/18, 0)
		base.W += size / 18
	case "frac":
		base = l.fraction(n, size, display)
	case "sqrt":
		base = l.root(n, size, display)
	case "big":
		base = l.bigOperator(n.text, size, display)
	case "accent":
		base = l.accent(n, size, display)
	case "hbrace":
		base = l.horizontalBrace(n, size)
	case "stacklabel":
		base = l.list(n.args[0], size, display)
		if len(n.args[1]) > 0 {
			label := l.list(n.args[1], smaller(size, scriptScale), false)
			base = l.annotate(base, label, size, n.text == "underset")
		}
	case "substack":
		base = l.substack(n, size)
	case "delim":
		inner := l.list(n.args[0], size, display)
		base = l.delimited(inner, n.open, n.close, size)
	case "matrix":
		base = l.matrixWithWidth(n, size, 0, display)
	case "not":
		base = l.list(n.args[0], size, display)
		th := max(1, size*0.055)
		base.Ops = append(base.Ops, Op{
			Kind:   "path",
			Width:  th,
			Points: [][2]float32{{base.W * 0.18, base.Descent * 0.5}, {base.W * 0.82, -base.Ascent * 0.82}},
		})
	case "xarrow":
		base = l.xarrow(n, size)
	case "tag":
		tb := l.list(n.args[0], size, false)
		base.place(tb, size*0.8, 0)
	}
	if !n.hasSup && !n.hasSub {
		return base
	}
	ss := smaller(size, scriptScale)
	var sup, sub *Box
	if n.hasSup {
		b := l.list(n.sup, ss, false)
		sup = &b
	}
	if n.hasSub {
		b := l.list(n.sub, ss, false)
		sub = &b
	}
	if n.kind == "hbrace" {
		if strings.HasPrefix(n.text, "under") {
			if sub != nil {
				base = l.annotate(base, *sub, size, true)
				sub = nil
			}
		} else if sup != nil {
			base = l.annotate(base, *sup, size, false)
			sup = nil
		}
		if sup == nil && sub == nil {
			return base
		}
	}
	// A styled single atom keeps its operator geometry. Stop at an inner
	// script: outer scripts then belong to the whole already-scripted box.
	baseAtom := n
	for baseAtom.kind == "bold" && len(baseAtom.args[0]) == 1 {
		inner := baseAtom.args[0][0]
		if inner.hasSup || inner.hasSub {
			break
		}
		baseAtom = inner
	}
	if n.limits && (display || baseAtom.kind == "func") && (baseAtom.kind == "big" || baseAtom.kind == "func") {
		return l.limits(base, sup, sub, size)
	}
	correction := float32(0)
	if n.italic {
		correction = size * .03
	}
	if baseAtom.kind == "big" && strings.ContainsAny(baseAtom.text, "∫∬∭∮") {
		// An integral leans beyond its advance at the upper hook. Its
		// upper limit needs clearance while the lower one stays close.
		correction = size * .22
	}
	return l.scripts(base, sup, sub, size, correction)
}

func (l *layouter) xarrow(n *node, size float32) Box {
	ss := smaller(size, scriptScale)
	var above, below Box
	if len(n.args[0]) > 0 {
		above = l.list(n.args[0], ss, false)
	}
	if len(n.args[1]) > 0 {
		below = l.list(n.args[1], ss, false)
	}
	hasLeft := n.text == "xleftarrow" || n.text == "xleftrightarrow"
	hasRight := n.text == "xrightarrow" || n.text == "xleftrightarrow"
	axisY := -size * axisHeight
	th := max(1, size*0.055)
	head := size * 0.22
	padL, padR := size*0.22, size*0.22
	if hasLeft {
		padL += head
	}
	if hasRight {
		padR += head
	}
	w := max(size*1.4, max(above.W, below.W)+padL+padR)
	out := Box{}
	out.Ops = append(out.Ops, Op{Kind: "path", Width: th, Points: [][2]float32{{0, axisY}, {w, axisY}}})
	if hasRight {
		out.Ops = append(out.Ops, Op{Kind: "path", Width: th, Points: [][2]float32{{w - head, axisY - head*0.7}, {w, axisY}, {w - head, axisY + head*0.7}}})
	}
	if hasLeft {
		out.Ops = append(out.Ops, Op{Kind: "path", Width: th, Points: [][2]float32{{head, axisY - head*0.7}, {0, axisY}, {head, axisY + head*0.7}}})
	}
	gap := size * 0.14
	midX := padL + (w-padL-padR)/2
	if len(n.args[0]) > 0 {
		out.place(above, midX-above.W/2, axisY-gap-above.Descent*0.75)
	}
	if len(n.args[1]) > 0 {
		out.place(below, midX-below.W/2, axisY+gap+below.Ascent*0.85)
	}
	out.Ascent = max(out.Ascent, -axisY+head*0.7)
	out.Descent = max(out.Descent, max(0, axisY+head*0.7)+size*0.1)
	out.W = w
	return out
}

// primeCorrection leaves clearance beyond an italic letter's visible shoulder.
// Its ink can extend well past its advance (P, for example).
func (l *layouter) primeCorrection(base, sup Box, size float32) float32 {
	if l.m.GlyphRight == nil || len(base.Ops) == 0 || len(sup.Ops) == 0 {
		return 0
	}
	if first := sup.Ops[0]; first.Text != "′" || first.X != 0 || first.Y != 0 {
		return 0
	}
	last := base.Ops[len(base.Ops)-1]
	if !last.Italic || last.Y != 0 {
		return 0
	}
	glyph, n := utf8.DecodeLastRuneInString(last.Text)
	right, ok := l.m.GlyphRight(last.Face, glyph, last.Size, last.Italic, last.Bold)
	if !ok {
		return 0
	}
	if n < len(last.Text) {
		// A multi-letter italic run includes the advance up to its last glyph.
		runWidth, _, _ := l.m.Text(last.Face, last.Text, last.Size, last.Italic, last.Bold)
		lastWidth, _, _ := l.m.Text(last.Face, last.Text[len(last.Text)-n:], last.Size, last.Italic, last.Bold)
		right += runWidth - lastWidth
	}
	return last.X + right + size*.04 - base.W
}

// scripts sets a superscript and a subscript beside a base.
func (l *layouter) scripts(base Box, sup, sub *Box, size, correction float32) Box {
	out := Box{}
	out.place(base, 0, 0)
	x := base.W
	up := max(size*0.4, base.Ascent-size*0.48)
	down := max(size*0.2, base.Descent-size*0.12)
	// Anchor the near edge of each script to its own side of the math axis.
	// A substack is centered internally, so shifting only its baseline lets
	// additional rows grow through the operator in the wrong direction.
	axis := size * axisHeight
	var supBottom, subTop float32
	if sup != nil {
		_, supBottom = l.verticalInk(*sup)
		up = max(up, supBottom+axis)
	}
	if sub != nil {
		subTop, _ = l.verticalInk(*sub)
		down = max(down, -axis-subTop)
	}
	if sup != nil && sub != nil {
		// Keep a little room between them.
		gap := (down - sub.Ascent*0.7) - (-up + sup.Descent*0.5)
		if want := size * 0.12; gap < want {
			down += want - gap
		}
		down = max(down, supBottom-up-subTop+size*0.08)
	}
	w := float32(0)
	if sup != nil {
		correction = max(correction, l.primeCorrection(base, *sup, size))
		out.place(*sup, x+correction, -up)
		w = max(w, sup.W+correction)
	}
	if sub != nil {
		out.place(*sub, x, down)
		w = max(w, sub.W)
	}
	out.W = x + w + size*0.03
	return out
}

func (l *layouter) notIn(size float32) Box {
	b := l.text("∈", size, false, false)
	b.Ops[0].Unicode = '∉'
	width := size * 0.04
	if l.bold {
		width = size * 0.055
	}
	x, y := b.W/2, -size*axisHeight
	dx, dy := size*0.17, size*0.46
	b.Ops = append(b.Ops, Op{Kind: "path", Width: width, Points: [][2]float32{{x - dx, y + dy}, {x + dx, y - dy}}})
	b.Ascent = max(b.Ascent, dy-y+width/2)
	b.Descent = max(b.Descent, y+dy+width/2)
	return b
}

// limits sets scripts above and below a big operator, centered.
func (l *layouter) limits(base Box, sup, sub *Box, size float32) Box {
	w := base.W
	if sup != nil {
		w = max(w, sup.W)
	}
	if sub != nil {
		w = max(w, sub.W)
	}
	out := Box{}
	out.place(base, (w-base.W)/2, 0)
	gap := size * 0.1
	baseTop, baseBottom := l.verticalInk(base)
	if sup != nil {
		_, bottom := l.verticalInk(*sup)
		y := min(-(base.Ascent + gap + sup.Descent*0.6), baseTop-gap-bottom)
		out.place(*sup, (w-sup.W)/2, y)
	}
	if sub != nil {
		top, _ := l.verticalInk(*sub)
		y := max(base.Descent+gap+sub.Ascent*0.7, baseBottom+gap-top)
		out.place(*sub, (w-sub.W)/2, y)
	}
	out.W = w
	return out
}

func boxed(inner Box, size float32) Box {
	size = max(0, size)
	stroke := max(1, size*0.04)
	inset := size*0.3 + stroke
	frame := Box{W: inner.W + 2*inset, Ascent: inner.Ascent + inset, Descent: inner.Descent + inset}
	frame.place(inner, inset, 0)
	frame.Ops = append(frame.Ops, Op{Kind: "frame", Y: -frame.Ascent, W: frame.W, H: frame.Ascent + frame.Descent, Width: stroke})
	return frame
}

// fraction sets a numerator over a denominator, a bar between them on
// the math axis, or a binomial in parentheses.
func (l *layouter) fraction(n *node, size float32, display bool) Box {
	fs := size
	if !display {
		fs = smaller(size, fracScale)
	}
	num := l.list(n.args[0], fs, false)
	den := l.list(n.args[1], fs, false)
	_, numBottom := l.verticalInk(num)
	denTop, _ := l.verticalInk(den)
	th := max(1, size*0.055)
	barY := -size*axisHeight - th/2
	gap := size * 0.06
	clearance := inkClearance(size)
	pad := size * 0.12
	w := max(num.W, den.W) + 2*pad
	out := Box{}
	out.place(num, (w-num.W)/2, barY-max(gap+num.Descent*0.75, clearance+numBottom))
	out.place(den, (w-den.W)/2, barY+th+max(gap+den.Ascent*0.85, clearance-denTop))
	if n.text == "binom" {
		return l.delimited(out, "(", ")", size)
	}
	out.Ops = append(out.Ops, Op{Kind: "rule", X: pad * 0.4, Y: barY, W: w - pad*0.8, H: th})
	out.W = w
	return out
}

// root sets a radicand under a radical sign, an index in its crook.
func (l *layouter) root(n *node, size float32, display bool) Box {
	inner := l.list(n.args[0], size, display)
	innerTop, innerBottom := l.verticalInk(inner)
	th := max(1, size*0.06)
	pad := size * 0.1
	top := min(-(inner.Ascent*0.85 + pad), innerTop-inkClearance(size)-th/2)
	bottom := max(inner.Descent*0.6, innerBottom) + size*0.04
	sign := size * 0.55
	mid := top + (bottom-top)*0.58
	lead := float32(0)
	var index Box
	if len(n.args[1]) > 0 {
		index = l.list(n.args[1], smaller(size, 0.55), false)
		lead = max(0, index.W-sign*0.45)
	}
	x0 := lead
	end := x0 + sign + pad*0.6 + inner.W + pad*0.4
	out := Box{}
	out.Ops = append(out.Ops, Op{Kind: "path", Width: th, Points: [][2]float32{
		{x0, mid + size*0.02}, {x0 + sign*0.22, mid - size*0.06}, {x0 + sign*0.52, bottom}, {x0 + sign, top}, {end, top},
	}})
	out.place(inner, x0+sign+pad*0.6, 0)
	if len(n.args[1]) > 0 {
		out.place(index, x0+sign*0.5-index.W, mid-size*0.12-index.Descent)
	}
	out.Ascent = max(out.Ascent, -top+th)
	out.Descent = max(out.Descent, bottom+th/2)
	out.W = end + th
	return out
}

// bigOperator draws a sum, a product or an integral, larger in display
// math, centered on the math axis.
func (l *layouter) bigOperator(s string, size float32, display bool) Box {
	gs := size * 1.2
	if display {
		gs = size * 1.6
		if strings.ContainsAny(s, "∫∬∭∮") {
			gs = size * 1.9
		}
	}
	w, a, d := l.m.Text(FaceDefault, s, gs, false, l.bold)
	axis := size * axisHeight
	// The glyph's ink is about its em box's middle 80%, centered there.
	dy := -axis - (d-a)/2 - gs*0.08
	return Box{W: w, Ascent: a - dy - gs*0.1, Descent: dy + d, Ops: []Op{{Kind: "text", Text: s, Size: gs, W: w, Y: dy, Bold: l.bold}}}
}

func (l *layouter) textInk(op Op) (top, bottom float32) {
	if l.m.Ink != nil {
		if top, bottom, ok := l.m.Ink(op.Face, op.Text, op.Size, op.Italic, op.Bold); ok {
			return top, bottom
		}
	}
	_, ascent, descent := l.m.Text(op.Face, op.Text, op.Size, op.Italic, op.Bold)
	return -ascent, descent
}

func (l *layouter) verticalInk(b Box) (top, bottom float32) {
	var hasInk bool
	add := func(lo, hi float32) {
		if lo >= hi {
			return
		}
		if !hasInk {
			top, bottom, hasInk = lo, hi, true
			return
		}
		top, bottom = min(top, lo), max(bottom, hi)
	}
	for _, op := range b.Ops {
		switch op.Kind {
		case "text":
			lo, hi := l.textInk(op)
			add(op.Y+lo, op.Y+hi)
		case "rule", "dash-h", "dash-v", "frame", "outline":
			add(op.Y, op.Y+op.H)
		case "path":
			for _, p := range op.Points {
				add(p[1]-op.Width/2, p[1]+op.Width/2)
			}
		}
	}
	if !hasInk {
		return -b.Ascent, b.Descent
	}
	return top, bottom
}

func inkClearance(size float32) float32 { return max(1.5, size*0.08) }

// accent draws a mark over (or a line under) its base.
func (l *layouter) accent(n *node, size float32, display bool) Box {
	base := l.list(n.args[0], size, display)
	top, bottom := l.verticalInk(base)
	th, gap := max(1, size*0.05), inkClearance(size)
	var out Box
	switch n.text {
	case "line":
		out.place(base, 0, 0)
		y := top - gap - th
		out.Ops = append(out.Ops, Op{Kind: "rule", Y: y, W: base.W, H: th})
		out.Ascent = max(out.Ascent, -y)
	case "under":
		out.place(base, 0, 0)
		y := bottom + gap
		out.Ops = append(out.Ops, Op{Kind: "rule", Y: y, W: base.W, H: th})
		out.Descent = max(out.Descent, y+th)
	case "arrow", "overleftarrow", "overleftrightarrow", "underleftarrow", "underrightarrow", "underleftrightarrow":
		return l.accentArrow(base, n.text, size, top, bottom)
	default:
		mark := l.text(n.text, size*0.9, false, false)
		inkTop, inkBottom := l.textInk(mark.Ops[0])
		mark.Ascent, mark.Descent = -inkTop, inkBottom
		w := max(base.W, mark.W)
		out.place(base, (w-base.W)/2, 0)
		out.place(mark, (w-mark.W)/2, top-size*0.15-inkBottom)
	}
	return out
}

// delimited puts delimiters either side of a box, as tall as it is around
// the math axis: glyphs while that is about a line, drawn beyond.
func (l *layouter) delimited(inner Box, open, closing string, size float32) Box {
	axis := size * axisHeight
	top, bottom := l.verticalInk(inner)
	ink := max(-top-axis, bottom+axis)
	// A tall matrix's first and last rows must fit inside the fences.
	ext := max(inner.Ascent*0.8-axis, inner.Descent*0.8+axis, ink+size*0.06, size*0.5)
	out := Box{}
	x := float32(0)
	draw := func(d string, left bool) {
		if d == "" {
			x += size * 0.05
			return
		}
		b := l.delimiter(d, ext, size, left)
		out.place(b, x, 0)
		x += b.W
	}
	draw(open, true)
	out.place(inner, x, 0)
	x += inner.W
	draw(closing, false)
	out.W = x
	return out
}

type alignment int

const (
	alignCenter alignment = iota
	alignLeft
	alignRight
)

// extractTags splits \tag / \tag* nodes out of a node list so the equation body
// and its right-hand tag can be positioned independently.
func extractTags(nodes []*node) (clean, tag []*node) {
	hasTag := false
	for _, n := range nodes {
		if n.kind == "tag" {
			hasTag = true
			break
		}
	}
	if !hasTag {
		return nodes, nil
	}
	clean = make([]*node, 0, len(nodes))
	for _, n := range nodes {
		if n.kind == "tag" {
			if len(tag) > 0 {
				tag = append(tag, &node{kind: "text", text: " "})
			}
			tag = append(tag, n.args[0]...)
			continue
		}
		clean = append(clean, n)
	}
	return clean, tag
}

func tagLineColumns(mathW, tagW, size, lineWidth float32, display bool) (totalW, mathX float32) {
	minGap := size * 1.5
	if display && lineWidth > 0 && mathW+minGap+tagW <= lineWidth {
		return lineWidth, min((lineWidth-mathW)/2, lineWidth-tagW-minGap-mathW)
	}
	return mathW + size*2 + tagW, 0
}

// lines lays out top-level lines separated by \\, placing any \tag flush right.
func (l *layouter) lines(rawLines []parsedLine, size, lineWidth float32, display bool) Box {
	if len(rawLines) == 1 {
		clean0, tag0 := extractTags(rawLines[0].nodes)
		if len(tag0) == 0 && len(clean0) == 1 && clean0[0].kind == "matrix" && !clean0[0].hasSup && !clean0[0].hasSub {
			return l.matrixWithWidth(clean0[0], size, lineWidth, display)
		}
	}

	mathBoxes := make([]Box, len(rawLines))
	tagBoxes := make([]Box, len(rawLines))
	gaps := make([]float32, len(rawLines))
	hasTags := make([]bool, len(rawLines))
	anyTag := false
	for i, line := range rawLines {
		gaps[i] = line.gapAfter
		clean, tagNodes := extractTags(line.nodes)
		avail := lineWidth
		if len(tagNodes) > 0 {
			tagBoxes[i] = l.list(tagNodes, size, false)
			hasTags[i] = true
			anyTag = true
			if avail > 0 {
				avail = max(size*3.5, avail-tagBoxes[i].W-size*1.5)
			}
		}
		mathBoxes[i] = l.listWrapped(clean, size, avail, display)
	}
	if !anyTag {
		return l.stack(mathBoxes, gaps, size, alignCenter)
	}

	maxMathW, maxTagW := float32(0), float32(0)
	for i, mb := range mathBoxes {
		maxMathW = max(maxMathW, mb.W)
		if hasTags[i] {
			maxTagW = max(maxTagW, tagBoxes[i].W)
		}
	}
	totalW, blockX := tagLineColumns(maxMathW, maxTagW, size, lineWidth, display)

	out := Box{}
	y := float32(0)
	prevD := float32(0)
	for i, mb := range mathBoxes {
		curA, curD := mb.Ascent, mb.Descent
		if hasTags[i] {
			curA = max(curA, tagBoxes[i].Ascent)
			curD = max(curD, tagBoxes[i].Descent)
		}
		if i > 0 {
			y += max(0, prevD+size*0.3+gaps[i-1]*size+curA)
		}
		out.place(mb, blockX+(maxMathW-mb.W)/2, y)
		if hasTags[i] {
			tb := tagBoxes[i]
			out.place(tb, totalW-tb.W, y)
		}
		prevD = curD
	}
	out.W = totalW
	return out
}

// stack sets lines one above the other, baseline of the box the first's.
func (l *layouter) stack(lines []Box, gaps []float32, size float32, align alignment) Box {
	if len(lines) == 1 {
		return lines[0]
	}
	w := float32(0)
	for _, b := range lines {
		w = max(w, b.W)
	}
	out := Box{}
	y := float32(0)
	for i, b := range lines {
		if i > 0 {
			extra := float32(0)
			if i-1 < len(gaps) {
				extra = gaps[i-1] * size
			}
			y += max(0, lines[i-1].Descent+size*0.3+extra+b.Ascent)
		}
		x := (w - b.W) / 2
		switch align {
		case alignLeft:
			x = 0
		case alignRight:
			x = w - b.W
		}
		out.place(b, x, y)
	}
	out.W = w
	return out
}

// matrixWithWidth lays a matrix, cases or aligned equations out, centered on
// the math axis, in its delimiters, with optional per-row \tag labels.
func (l *layouter) matrixWithWidth(n *node, size, lineWidth float32, display bool) Box {
	rows := make([][]Box, len(n.rows))
	rowTags := make([]Box, len(n.rows))
	hasRowTag := make([]bool, len(n.rows))
	anyTag := false
	cols := 0
	for i, row := range n.rows {
		var rowTagNodes []*node
		for _, cell := range row {
			cleanCell, tagNodes := extractTags(cell)
			if len(tagNodes) > 0 {
				if len(rowTagNodes) > 0 {
					rowTagNodes = append(rowTagNodes, &node{kind: "text", text: " "})
				}
				rowTagNodes = append(rowTagNodes, tagNodes...)
			}
			rows[i] = append(rows[i], l.list(cleanCell, size, display))
		}
		if len(rowTagNodes) > 0 {
			rowTags[i] = l.list(rowTagNodes, size, false)
			hasRowTag[i] = true
			anyTag = true
		}
		cols = max(cols, len(row))
	}
	if n.array != nil {
		cols = max(cols, len(n.array.align))
	}
	widths := make([]float32, cols)
	for _, row := range rows {
		for j, b := range row {
			widths[j] = max(widths[j], b.W)
		}
	}
	gap := size
	align := func(j int) alignment { return alignCenter }
	switch n.env {
	case "aligned", "align", "align*", "split", "gathered", "gather", "gather*", "equation", "equation*":
		gap = 0
		align = func(j int) alignment {
			if j%2 == 0 {
				return alignRight
			}
			return alignLeft
		}
		switch n.env {
		case "gathered", "gather", "gather*", "equation", "equation*":
			align = func(int) alignment { return alignCenter }
		}
	case "cases", "lines":
		align = func(int) alignment { return alignLeft }
	}
	gridW := gap * float32(max(0, cols-1))
	for _, w := range widths {
		gridW += w
	}
	var colStarts []float32
	var verticalRules []arrayVerticalRule
	th := max(1, size*0.04)
	if n.array != nil && len(n.array.align) > 0 {
		gridW, colStarts, verticalRules = n.array.columns(widths, size, th)
		align = n.array.columnAlignment
	}
	totalW, gridX := gridW, float32(0)
	canFlushTags := anyTag && n.env != "pmatrix" && n.env != "bmatrix" && n.env != "Bmatrix" && n.env != "vmatrix" && n.env != "Vmatrix" && n.env != "cases"
	if anyTag {
		maxTagW := float32(0)
		for i, tb := range rowTags {
			if hasRowTag[i] {
				maxTagW = max(maxTagW, tb.W)
			}
		}
		lw := float32(0)
		if canFlushTags {
			lw = lineWidth
		}
		totalW, gridX = tagLineColumns(gridW, maxTagW, size, lw, display)
	}
	out := Box{}
	y := float32(0)
	var gridTop float32
	for i, row := range rows {
		a, d := size*0.7, size*0.25
		for _, b := range row {
			a, d = max(a, b.Ascent), max(d, b.Descent)
		}
		if hasRowTag[i] {
			a = max(a, rowTags[i].Ascent)
			d = max(d, rowTags[i].Descent)
		}
		if i > 0 {
			extra := float32(0)
			if i-1 < len(n.rowGaps) {
				extra = n.rowGaps[i-1] * size
			}
			rowGap := size*0.25 + extra
			if n.array != nil {
				if rules := n.array.rowRules(i); rules != "" {
					rowGap = max(rowGap, arrayRuleBand(len(rules), th)+size*0.16)
					out.arrayHorizontalRules(rules, y+rowGap/2, gridX, gridW, th)
				}
			}
			y += max(0, a+rowGap)
		} else if n.array != nil {
			gridTop = -a
			if rules := n.array.rowRules(0); rules != "" {
				band := arrayRuleBand(len(rules), th)
				gridTop -= band + size*0.12
				out.arrayHorizontalRules(rules, gridTop+band/2, gridX, gridW, th)
			}
		}
		x := gridX
		for j, b := range row {
			if colStarts != nil {
				x = gridX + colStarts[j]
			}
			cx := x
			switch align(j) {
			case alignCenter:
				cx += (widths[j] - b.W) / 2
			case alignRight:
				cx += widths[j] - b.W
			}
			out.place(b, cx, y)
			x += widths[j] + gap
		}
		if hasRowTag[i] {
			tb := rowTags[i]
			out.place(tb, totalW-tb.W, y)
		}
		y += d
	}
	if n.array != nil {
		if rules := n.array.rowRules(len(rows)); rules != "" {
			band := arrayRuleBand(len(rules), th)
			y += size * 0.12
			out.arrayHorizontalRules(rules, y+band/2, gridX, gridW, th)
			y += band
		}
		for _, rule := range verticalRules {
			op := Op{Kind: "rule", X: gridX + rule.x, Y: gridTop, W: th, H: y - gridTop}
			if rule.dashed {
				op.Kind = "dash-v"
			}
			out.Ops = append(out.Ops, op)
		}
		out.Ascent, out.Descent = max(out.Ascent, -gridTop), max(out.Descent, y)
	}
	out.W = totalW
	// Center the rows on the math axis.
	shift := (out.Descent-out.Ascent)/2 + size*axisHeight
	centered := Box{}
	centered.place(out, 0, -shift)
	centered.W = totalW
	switch n.env {
	case "pmatrix":
		return l.delimited(centered, "(", ")", size)
	case "bmatrix":
		return l.delimited(centered, "[", "]", size)
	case "Bmatrix":
		return l.delimited(centered, "{", "}", size)
	case "vmatrix":
		return l.delimited(centered, "∣", "∣", size)
	case "Vmatrix":
		return l.delimited(centered, "∥", "∥", size)
	case "cases":
		return l.delimited(centered, "{", "", size)
	}
	return centered
}
