// Package cards implements the pure-Go domain model, Markdown+YAML
// frontmatter codec, and incremental index for ArcMD knowledge cards.
//
// Each knowledge card is stored as a standard Markdown file under a space's
// "卡片/" directory so full-text search, QA agent, history, and cloud sync work
// transparently without introducing a proprietary file format.
package cards

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
)

// DirName is the space-relative directory holding knowledge cards. Like
// "未命名" and "日记", on-disk names stay constant across UI languages.
const DirName = "卡片"

// Card kinds.
const (
	KindText  = "text"
	KindQuote = "quote"
	KindImage = "image"
	KindMixed = "mixed"
	KindLink  = "link"
)

// Source kinds.
const (
	SourceNone = ""
	SourceEPUB = "epub"
	SourcePDF  = "pdf"
	SourceHTML = "html"
	SourceDoc  = "doc"
	SourceURL  = "url"
)

// AllKinds lists the canonical card kinds in UI display order.
var AllKinds = []string{KindText, KindQuote, KindImage, KindMixed, KindLink}

// Source records where a knowledge card originated so opening the source book,
// document, or URL can surface related cards and jump back to the exact spot.
type Source struct {
	Kind    string
	SpaceID string // Optional origin space when the card is stored elsewhere.
	Path    string // Space-relative slash path for epub/pdf/html/doc.
	URL     string // Web URL when Kind == SourceURL.
	Locator string // e.g. "chapter=4", "chapter=4#sec-1", "page=12", or block excerpt.
	Label   string // Human-readable citation label shown on cards.
}

// Empty reports whether no source information is set.
func (s Source) Empty() bool {
	return s.Kind == "" && s.Path == "" && s.URL == "" && s.Label == ""
}

// DisplayLabel returns a short human-readable attribution string.
func (s Source) DisplayLabel() string {
	if strings.TrimSpace(s.Label) != "" {
		return strings.TrimSpace(s.Label)
	}
	if s.URL != "" {
		return hostOfURL(s.URL)
	}
	if s.Path != "" {
		base := path.Base(s.Path)
		ext := path.Ext(base)
		name := strings.TrimSuffix(base, ext)
		if name == "" {
			name = base
		}
		if s.Locator != "" {
			return name + " · " + s.Locator
		}
		return name
	}
	return ""
}

// SortOrder returns a numeric location key for sorting cards belonging to the
// same book or PDF in reading order (chapter or page index, -1 if unknown).
func (s Source) SortOrder() int {
	loc := strings.TrimSpace(s.Locator)
	if loc == "" {
		return -1
	}
	for _, prefix := range []string{"chapter=", "ch=", "page=", "p="} {
		if strings.HasPrefix(loc, prefix) {
			rest := loc[len(prefix):]
			if cut, _, ok := strings.Cut(rest, "#"); ok {
				rest = cut
			}
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil {
				return n
			}
		}
	}
	return -1
}

// Card is an in-memory representation of a knowledge card file.
type Card struct {
	ID         string
	SpaceID    string
	SpaceName  string
	RelPath    string
	Kind       string
	Title      string
	Tags       []string
	Source     Source
	Created    time.Time
	Modified   time.Time
	Body       string
	Excerpt    string
	CoverImage string
	ExtraYAML  string
	ParseError string
	digest     [sha256.Size]byte // Original file bytes, including unrecognized metadata.
}

func (c Card) MatchesContent(raw string) bool {
	return c.digest == sha256.Sum256([]byte(raw))
}

func (c Card) SourceSpaceID() string {
	if c.Source.SpaceID != "" {
		return c.Source.SpaceID
	}
	return c.SpaceID
}

// NewID generates a compact random hex identifier for a knowledge card.
func NewID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "k" + hex.EncodeToString(b[:])
}

// ValidKind reports whether kind is one of the recognized card kinds.
func ValidKind(kind string) bool {
	switch kind {
	case KindText, KindQuote, KindImage, KindMixed, KindLink:
		return true
	}
	return false
}

// IsCardPath reports whether a space-relative slash path lies inside the cards
// directory.
func IsCardPath(rel string) bool {
	clean := path.Clean(strings.ReplaceAll(strings.TrimSpace(rel), `\`, "/"))
	clean = strings.TrimPrefix(clean, "/")
	return strings.HasPrefix(clean, DirName+"/") && len(clean) > len(DirName)+1
}

// EmbedRef returns the canonical Obsidian-style embed reference for a card
// path, without the trailing .md extension (e.g. "卡片/费曼学习法").
func EmbedRef(rel string) string {
	clean := path.Clean(strings.ReplaceAll(strings.TrimSpace(rel), `\`, "/"))
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.NewReplacer("%", "%25", "#", "%23", "[", "%5B", "]", "%5D", "|", "%7C").Replace(clean)
	if stem, ext := strings.TrimSuffix(clean, path.Ext(clean)), path.Ext(clean); strings.EqualFold(ext, ".md") && !vault.IsMarkdown(stem) && wiki.IsCardEmbedRef(stem) {
		return stem
	}
	return clean
}

// InferKind picks the most appropriate card kind from its body content and
// source metadata.
func InferKind(body string, src Source) string {
	img := FirstImage(body)
	plain := strings.TrimSpace(stripMarkdownImages(body))
	plain = strings.TrimSpace(PlainExcerpt(plain, 200))
	switch {
	case img != "" && plain == "":
		return KindImage
	case img != "" && plain != "":
		return KindMixed
	case src.Kind == SourceURL && plain == "":
		return KindLink
	case src.Kind == SourceEPUB || src.Kind == SourcePDF || src.Kind == SourceHTML || src.Kind == SourceDoc:
		return KindQuote
	case src.Kind == SourceURL:
		return KindLink
	default:
		return KindText
	}
}

// DefaultTitle derives a clean default card title from the first meaningful
// sentence of body, falling back to source label or a generic title.
func DefaultTitle(body string, src Source) string {
	plain := PlainExcerpt(body, 40)
	if plain != "" {
		// Stop at first sentence break if reasonably long.
		for _, sep := range []string{"。", "！", "？", "\n", ". ", "! ", "? "} {
			if idx := strings.Index(plain, sep); idx >= 6 {
				plain = strings.TrimSpace(plain[:idx])
				break
			}
		}
		return truncateRunes(strings.TrimSpace(plain), 40)
	}
	if lbl := src.DisplayLabel(); lbl != "" {
		return truncateRunes(lbl, 40)
	}
	return "未命名卡片"
}

// SafeFileName turns a card title into a safe single-segment filename stem
// (without ".md"), capped at 60 runes.
func SafeFileName(title string) string {
	s := strings.TrimSpace(title)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\r', '\n', '\t', 0:
			b.WriteRune(' ')
		default:
			if unicode.IsControl(r) {
				continue
			}
			b.WriteRune(r)
		}
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	clean = strings.Trim(clean, ". ")
	clean = truncateRunes(clean, 60)
	clean = strings.Trim(clean, ". ")
	if clean == "" || clean == "." || clean == ".." {
		return "未命名卡片"
	}
	// A .db.md file is reserved for a database in the vault.
	if strings.EqualFold(path.Ext(clean), ".db") {
		clean += "_"
	}
	return vault.SanitizeName(clean)
}

// Parse decodes a card Markdown file (with optional YAML frontmatter) into a
// Card. If the frontmatter is malformed, Parse still returns a usable Card
// whose Title falls back to the filename and whose ParseError describes the
// issue so external edits never destroy user files.
func Parse(rel, content string, modTime time.Time) Card {
	cleanRel := strings.TrimPrefix(path.Clean(strings.ReplaceAll(rel, `\`, "/")), "/")
	stem := strings.TrimSuffix(path.Base(cleanRel), path.Ext(cleanRel))
	norm := strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")

	c := Card{
		RelPath:  cleanRel,
		Modified: modTime,
		digest:   sha256.Sum256([]byte(content)),
	}

	fm, body, hasFM, fmErr := splitFrontmatter(norm)
	c.Body = strings.TrimLeft(body, "\n")
	if fmErr != "" {
		c.ParseError = fmErr
	}
	if hasFM && fmErr == "" {
		parseFrontmatterFields(fm, &c)
	}
	if c.Title == "" {
		c.Title = stem
	}
	if !ValidKind(c.Kind) {
		c.Kind = InferKind(c.Body, c.Source)
	}
	if c.ID == "" {
		c.ID = stableFallbackID(cleanRel)
	}
	c.CoverImage = FirstImage(c.Body)
	c.Excerpt = PlainExcerpt(c.Body, 240)
	c.Tags = normalizeTags(c.Tags)
	return c
}

// Format serializes a Card into a clean Markdown document with YAML
// frontmatter, preserving any ExtraYAML lines verbatim.
func Format(c Card) string {
	if !ValidKind(c.Kind) {
		c.Kind = InferKind(c.Body, c.Source)
	}
	if c.ID == "" {
		c.ID = NewID()
	}
	if strings.TrimSpace(c.Title) == "" {
		c.Title = DefaultTitle(c.Body, c.Source)
	}
	c.Tags = normalizeTags(c.Tags)

	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("arcmd-card: " + yamlScalar(c.Kind) + "\n")
	b.WriteString("id: " + yamlScalar(c.ID) + "\n")
	b.WriteString("title: " + yamlScalar(c.Title) + "\n")
	if len(c.Tags) > 0 {
		quoted := make([]string, len(c.Tags))
		for i, tag := range c.Tags {
			quoted[i] = yamlScalar(tag)
		}
		b.WriteString("tags: [" + strings.Join(quoted, ", ") + "]\n")
	}
	if !c.Source.Empty() {
		b.WriteString("source:\n")
		if c.Source.Kind != "" {
			b.WriteString("  kind: " + yamlScalar(c.Source.Kind) + "\n")
		}
		if c.Source.Path != "" {
			if c.Source.SpaceID != "" && c.Source.SpaceID != c.SpaceID {
				b.WriteString("  space: " + yamlScalar(c.Source.SpaceID) + "\n")
			}
			b.WriteString("  path: " + yamlScalar(c.Source.Path) + "\n")
		}
		if c.Source.URL != "" {
			b.WriteString("  url: " + yamlScalar(c.Source.URL) + "\n")
		}
		if c.Source.Locator != "" {
			b.WriteString("  locator: " + yamlScalar(c.Source.Locator) + "\n")
		}
		if c.Source.Label != "" {
			b.WriteString("  label: " + yamlScalar(c.Source.Label) + "\n")
		}
	}
	if !c.Created.IsZero() {
		b.WriteString("created: " + c.Created.Format(time.RFC3339) + "\n")
	}
	if extra := strings.TrimSpace(c.ExtraYAML); extra != "" {
		b.WriteString(extra + "\n")
	}
	b.WriteString("---\n")
	body := strings.TrimLeft(strings.ReplaceAll(strings.ReplaceAll(c.Body, "\r\n", "\n"), "\r", "\n"), "\n")
	if body != "" {
		b.WriteString(body)
		if !strings.HasSuffix(body, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// SourceMatches reports whether a card's source corresponds to the given
// space-relative document/book path or web URL.
func SourceMatches(src Source, kind, pathOrURL string) bool {
	target := strings.TrimSpace(pathOrURL)
	if target == "" {
		return false
	}
	if kind == SourceURL || src.Kind == SourceURL {
		return normalizeURLForMatch(src.URL) != "" && normalizeURLForMatch(src.URL) == normalizeURLForMatch(target)
	}
	if kind != "" && src.Kind != "" && src.Kind != kind {
		// Allow matching doc/epub/pdf/html by exact normalized path even if kind differs slightly.
	}
	normSrc := strings.TrimPrefix(path.Clean(strings.ReplaceAll(src.Path, `\`, "/")), "/")
	normTgt := strings.TrimPrefix(path.Clean(strings.ReplaceAll(target, `\`, "/")), "/")
	return normSrc != "" && strings.EqualFold(normSrc, normTgt)
}

func normalizeURLForMatch(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, "/")
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		s = s[:idx]
	}
	return strings.ToLower(s)
}

func hostOfURL(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimPrefix(s, "www.")
}

func splitFrontmatter(norm string) (fm, body string, hasFM bool, errMsg string) {
	if !strings.HasPrefix(norm, "---\n") && norm != "---" {
		return "", norm, false, ""
	}
	rest := ""
	if len(norm) > 4 {
		rest = norm[4:]
	}
	lines := strings.Split(rest, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" || trimmed == "..." {
			return strings.Join(lines[:i], "\n"), strings.Join(lines[i+1:], "\n"), true, ""
		}
	}
	return "", norm, true, "元数据未闭合"
}

func parseFrontmatterFields(fm string, c *Card) {
	lines := strings.Split(fm, "\n")
	var extra []string
	inSource := false
	inTags := false

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if !inSource && !inTags {
				continue
			}
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			inSource = false
			inTags = false
		}
		if inSource && indent > 0 {
			k, v, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(k))
			val := unquoteYAML(strings.TrimSpace(v))
			switch key {
			case "kind":
				c.Source.Kind = strings.ToLower(val)
			case "space":
				c.Source.SpaceID = val
			case "path":
				c.Source.Path = strings.TrimPrefix(strings.ReplaceAll(val, `\`, "/"), "/")
			case "url":
				c.Source.URL = val
			case "locator":
				c.Source.Locator = val
			case "label":
				c.Source.Label = val
			}
			continue
		}
		if inTags && indent > 0 && strings.HasPrefix(trimmed, "-") {
			item := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
			if item != "" {
				c.Tags = append(c.Tags, item)
			}
			continue
		}
		if indent > 0 {
			extra = append(extra, line)
			continue
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			if c.ParseError == "" {
				c.ParseError = "元数据格式无法识别"
			}
			extra = append(extra, line)
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch key {
		case "arcmd-card":
			c.Kind = strings.ToLower(unquoteYAML(val))
		case "id":
			c.ID = unquoteYAML(val)
		case "title":
			c.Title = unquoteYAML(val)
		case "tags":
			if val == "" {
				inTags = true
			} else {
				c.Tags = append(c.Tags, parseInlineList(val)...)
			}
		case "source":
			if val == "" {
				inSource = true
			} else {
				raw := unquoteYAML(val)
				if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
					c.Source.Kind = SourceURL
					c.Source.URL = raw
				} else {
					c.Source.Path = raw
				}
			}
		case "created":
			raw := unquoteYAML(val)
			for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
				if t, err := time.Parse(layout, raw); err == nil {
					c.Created = t
					break
				}
			}
		default:
			extra = append(extra, line)
		}
	}
	c.ExtraYAML = strings.Join(extra, "\n")
}

func parseInlineList(val string) []string {
	s := strings.TrimSpace(val)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = s[1 : len(s)-1]
	}
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if quote != 0 {
			if r == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
			continue
		}
		switch r {
		case '"', '\'':
			quote = r
		case ',':
			item := strings.TrimSpace(cur.String())
			if item != "" {
				out = append(out, item)
			}
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if item := strings.TrimSpace(cur.String()); item != "" {
		out = append(out, item)
	}
	return out
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func yamlScalar(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") ||
		strings.ContainsAny(s, ":#[]{},\n\r\t\"'&*!|>%@`")
	if !needsQuote {
		lower := strings.ToLower(s)
		if lower == "true" || lower == "false" || lower == "null" || lower == "~" || lower == "yes" || lower == "no" {
			needsQuote = true
		}
	}
	if needsQuote {
		return strconv.Quote(s)
	}
	return s
}

func normalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out
}

func stableFallbackID(rel string) string {
	var h uint32 = 2166136261
	for i := 0; i < len(rel); i++ {
		h ^= uint32(rel[i])
		h *= 16777619
	}
	return fmt.Sprintf("k%08x", h)
}

var (
	reMDImage   = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	reWikiImage = regexp.MustCompile(`!\[\[([^\]|#]+)(?:\|[^\]]*)?\]\]`)
	reHTMLImage = regexp.MustCompile(`<img\b[^>]*\bsrc=["']([^"']+)["']`)
	reMDLink    = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	reHTMLTag   = regexp.MustCompile(`<[^>]+>`)
)

// FirstImage returns the first image reference found in body, if any.
func FirstImage(body string) string {
	if m := reMDImage.FindStringSubmatch(body); len(m) > 1 {
		return strings.Trim(m[1], "<>")
	}
	if m := reWikiImage.FindStringSubmatch(body); len(m) > 1 {
		target := strings.TrimSpace(m[1])
		ext := strings.ToLower(path.Ext(target))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".avif", ".heic":
			return target
		}
	}
	if m := reHTMLImage.FindStringSubmatch(body); len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func stripMarkdownImages(body string) string {
	s := reMDImage.ReplaceAllString(body, "")
	s = reWikiImage.ReplaceAllString(s, "")
	s = reHTMLImage.ReplaceAllString(s, "")
	return s
}

// PlainExcerpt returns a single-paragraph plain-text summary of body capped at
// maxRunes runes.
func PlainExcerpt(body string, maxRunes int) string {
	s := stripMarkdownImages(body)
	s = reMDLink.ReplaceAllString(s, "$1")
	s = reHTMLTag.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	var parts []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			continue
		}
		t = strings.TrimLeft(t, "#>-*+ ")
		t = strings.ReplaceAll(t, "**", "")
		t = strings.ReplaceAll(t, "__", "")
		t = strings.ReplaceAll(t, "~~", "")
		t = strings.ReplaceAll(t, "`", "")
		t = strings.TrimSpace(t)
		if t != "" {
			parts = append(parts, t)
		}
	}
	joined := strings.Join(parts, " ")
	if maxRunes > 0 {
		joined = truncateRunes(joined, maxRunes)
	}
	return joined
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}
