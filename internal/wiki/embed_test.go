package wiki

import "testing"

func TestSectionEmbedReferences(t *testing.T) {
	text := "![[笔记#架构]]\n![[notes/计划.md#进度|说明]]\n![[image.png]]"
	refs := Embeds(text)
	if len(refs) != 2 || refs[0].Target != "笔记" || refs[0].Heading != "架构" || refs[1].Heading != "进度" {
		t.Fatalf("unexpected references: %+v", refs)
	}
	got, changed := Rename(text, "笔记", "设计")
	if !changed || got != "![[设计#架构]]\n![[notes/计划.md#进度|说明]]\n![[image.png]]" {
		t.Fatalf("rename: %q", got)
	}
}

func TestSectionEmbedHeadingAllowsColon(t *testing.T) {
	target, heading, ok := ParseSectionRef("AuditSource#API: v2")
	if !ok || target != "AuditSource" || heading != "API: v2" {
		t.Fatalf("ParseSectionRef() = %q, %q, %v", target, heading, ok)
	}
}

func TestSectionEmbedsIgnoreLiteralSyntax(t *testing.T) {
	for _, text := range []string{
		"`![[Note#Title]]`",
		"``![[Note#Title]]``",
		"```md\n![[Note#Title]]\n```",
		"~~~\n![[Note#Title]]\n~~~",
		"    ![[Note#Title]]",
		"\\![[Note#Title]]",
		"<!-- ![[Note#Title]] -->",
		"![[photo.png#Title]]",
		"![[file.pdf#page=2]]",
		"![[board.excalidraw.svg#x]]",
		"![[book.epub#chapter=1]]",
		"![[guide.html#details]]",
		"![[tasks.db.md#main]]",
		"![[archive.mdz#intro]]",
	} {
		if refs := Embeds(text); len(refs) != 0 {
			t.Errorf("literal %q: %+v", text, refs)
		}
	}
}

func TestSectionEmbedAllowsDottedNoteNames(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		target  string
		heading string
	}{
		{"2026.11.30#总结", "2026.11.30", "总结"},
		{"Source.v2#Details", "Source.v2", "Details"},
		{"notes/01.架构#概览", "notes/01.架构", "概览"},
		{"Node.js#Install", "Node.js", "Install"},
	} {
		target, heading, ok := ParseSectionRef(tc.raw)
		if !ok || target != tc.target || heading != tc.heading {
			t.Errorf("ParseSectionRef(%q) = %q, %q, %v; want %q, %q, true", tc.raw, target, heading, ok, tc.target, tc.heading)
		}
	}
}

func TestOpenEmbed(t *testing.T) {
	start, typed, embed, ok := Open("![[日记模板#这")
	if !ok || !embed || start != 1 || typed != "日记模板#这" {
		t.Fatalf("Open embed = %d %q %v %v", start, typed, embed, ok)
	}
	_, _, embed, ok = Open("[[日记模板")
	if !ok || embed {
		t.Fatalf("Open link flagged as embed")
	}
}

func TestCardEmbedReferences(t *testing.T) {
	text := "![[卡片/费曼学习法]]\n![[卡片/费曼学习法|摘要]]\n![[卡片/photo.png]]"
	refs := Embeds(text)
	if len(refs) != 2 || refs[0].Target != "卡片/费曼学习法" || refs[0].Heading != "" || refs[1].Label != "摘要" {
		t.Fatalf("unexpected card embeds: %+v", refs)
	}
	if !IsCardEmbedRef("卡片/费曼学习法") || IsCardEmbedRef("卡片/photo.png") || IsCardEmbedRef("笔记#标题") {
		t.Fatalf("IsCardEmbedRef mismatch")
	}
	got, changed := Rename(text, "卡片/费曼学习法", "卡片/费曼技巧")
	if !changed || got != "![[卡片/费曼技巧]]\n![[卡片/费曼技巧|摘要]]\n![[卡片/photo.png]]" {
		t.Fatalf("card rename: %q", got)
	}
}
