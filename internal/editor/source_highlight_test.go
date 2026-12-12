package editor

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSourceHighlightRangesBoundsAndTokens(t *testing.T) {
	src := strings.Join([]string{
		"---",
		"title: 源码模式测试",
		"tags: [go, markdown]",
		"---",
		"",
		"# 标题 Heading",
		"",
		"> [!NOTE] 提示块",
		"> 引用内容 **加粗** 与 `code` 和 $x^2 + y^2$",
		"",
		"- [x] 任务项 [[双链页面]] #标签/子标签",
		"1. 有序列表 [链接](https://example.com)",
		"",
		"<!-- 多行注释开始",
		"注释第二行 --> 后续 <kbd>⌘S</kbd>",
		"",
		"```go",
		"func main() { return }",
		"```",
		"",
		"$$",
		"\\frac{a}{b}",
		"$$",
		"---",
	}, "\n")

	pg := pageOf(Page{}, ui.LightTheme())
	pg.Tokens = CodeTokens{
		Comment:  s.Hex("#6A737D"),
		Keyword:  s.Hex("#D73A49"),
		String:   s.Hex("#032F62"),
		Number:   s.Hex("#005CC5"),
		Type:     s.Hex("#6F42C1"),
		Function: s.Hex("#22863A"),
	}

	var cache SourceHighlightCache
	totalRunes := utf8.RuneCountInString(src)
	all := cache.VisibleRanges(src, pg, 0, 100)
	if len(all) == 0 {
		t.Fatal("expected syntax highlight ranges for Markdown source")
	}

	runes := []rune(src)
	hasColor := map[s.Color]bool{}
	for _, r := range all {
		if r.Start < 0 || r.End <= r.Start || r.End > totalRunes {
			t.Fatalf("out-of-bounds range %+v (totalRunes=%d)", r, totalRunes)
		}
		hasColor[r.Color] = true
	}
	for name, col := range map[string]s.Color{
		"keyword":  pg.Tokens.Keyword,
		"comment":  pg.Tokens.Comment,
		"string":   pg.Tokens.String,
		"type":     pg.Tokens.Type,
		"function": pg.Tokens.Function,
		"number":   pg.Tokens.Number,
	} {
		if !hasColor[col] {
			t.Errorf("missing token color %s in highlighted Markdown ranges", name)
		}
	}

	// Verify CJK rune offsets match exact substrings (not byte offsets).
	foundHeading := false
	foundKbd := false
	for _, r := range all {
		seg := string(runes[r.Start:r.End])
		if seg == " 标题 Heading" && r.Color == pg.Tokens.Keyword && r.Weight == 600 {
			foundHeading = true
		}
		if seg == "<kbd>" && r.Color == pg.Tokens.Keyword {
			foundKbd = true
		}
	}
	if !foundHeading {
		t.Error("heading range did not align with exact CJK rune offsets")
	}
	if !foundKbd {
		t.Error("inline <kbd> HTML tag after multiline comment was not highlighted")
	}

	// Visible slice subset returns strictly fewer ranges and matches cache hit.
	subset := cache.VisibleRanges(src, pg, 5, 7)
	if len(subset) == 0 || len(subset) >= len(all) {
		t.Fatalf("expected non-empty strict subset for lines 5..7, got %d of %d", len(subset), len(all))
	}
}

func TestSourceHighlightReusesOnlyValidPrefix(t *testing.T) {
	pg := pageOf(Page{}, ui.LightTheme())
	var cache SourceHighlightCache
	raw := "---\ntitle: 原文\n---\n# 标题\n```go\n/* 注释\n续 */ return 1\n```\n<!-- 开\n合 --> **重要**\n$$\n公式\n$$\n末尾"
	check := func(first, last int) {
		t.Helper()
		var cold SourceHighlightCache
		got := cache.VisibleRanges(raw, pg, first, last)
		if want := cold.VisibleRanges(raw, pg, first, last); !slices.Equal(got, want) {
			t.Fatalf("stale tokens for lines %d..%d in %q", first, last, raw)
		}
	}
	check(0, 3)
	if len(cache.highlighted) != 4 {
		t.Fatalf("lexed %d lines for the first four", len(cache.highlighted))
	}
	for _, edit := range [][2]string{
		{"原文", "新😀文"},
		{"\n---\n#", "\n省略结束符\n#"},
		{"省略结束符", "..."},
		{"```go", "```python"},
		{"```\n<!--", "~~~\n<!--"},
		{"~~~\n<!--", "```\n<!--"},
		{"合 -->", "尚未闭合"},
		{"尚未闭合", "重新闭合 -->"},
		{"$$\n公式", "$\n公式"},
		{"# 标题", "\n前缀\n# 多行标题"},
	} {
		raw = strings.Replace(raw, edit[0], edit[1], 1)
		check(6, 13)
	}
	pg = pageOf(Page{}, ui.DarkTheme())
	check(0, 30)
	raw = strings.Replace(raw, "前缀", "再次修改", 1)
	check(0, 4)
	if len(cache.highlighted) != 5 {
		t.Fatalf("editing near the start lexed past the requested window: %d", len(cache.highlighted))
	}
	check(10, 30)
}
