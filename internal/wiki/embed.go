package wiki

import (
	"path"
	"strings"
)

type Embed struct {
	Start, End int
	Target     string
	Heading    string
	Label      string
}

func isNonNoteEmbedTarget(target string) bool {
	lower := strings.ToLower(strings.TrimSpace(target))
	if strings.HasSuffix(lower, ".db.md") || strings.HasSuffix(lower, ".excalidraw.svg") || strings.HasSuffix(lower, ".excalidraw") {
		return true
	}
	switch strings.ToLower(path.Ext(lower)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".avif", ".tif", ".tiff", ".heic", ".heif",
		".pdf", ".epub", ".html", ".htm", ".mdz",
		".mp4", ".mov", ".webm", ".mp3", ".wav", ".m4a", ".ogg", ".flac", ".zip":
		return true
	}
	return false
}

const cardEmbedPrefix = "卡片/"

// ParseCardRef parses a whole-card embed reference such as "卡片/费曼学习法"
// (without a "#heading" fragment and excluding non-note media files).
func ParseCardRef(raw string) (target string, ok bool) {
	ref, _, _ := strings.Cut(strings.TrimSpace(raw), "|")
	if strings.ContainsRune(ref, '#') {
		return "", false
	}
	target = strings.TrimSpace(ref)
	if target == "" || strings.ContainsAny(target, "[]\r\n\x00:") {
		return "", false
	}
	norm := strings.TrimPrefix(strings.ReplaceAll(target, `\`, "/"), "/")
	if !strings.HasPrefix(norm, cardEmbedPrefix) || len(norm) <= len(cardEmbedPrefix) || isNonNoteEmbedTarget(norm) {
		return "", false
	}
	// Decode only characters escaped by card filenames. A percent-encoded
	// slash never changes the directory being referenced.
	target = strings.NewReplacer("%23", "#", "%5B", "[", "%5D", "]", "%7C", "|", "%25", "%").Replace(target)
	return target, true
}

// IsCardEmbedRef reports whether raw is a whole knowledge-card embed reference.
func IsCardEmbedRef(raw string) bool {
	_, ok := ParseCardRef(raw)
	return ok
}

func ParseSectionRef(raw string) (target, heading string, ok bool) {
	ref, _, _ := strings.Cut(strings.TrimSpace(raw), "|")
	target, heading, ok = strings.Cut(ref, "#")
	if !ok {
		if cardTarget, isCard := ParseCardRef(raw); isCard {
			return cardTarget, "", true
		}
		return "", "", false
	}
	target, heading = strings.TrimSpace(target), strings.TrimSpace(heading)
	if target == "" || heading == "" || strings.ContainsAny(target, "[]\r\n\x00:") || strings.ContainsAny(heading, "[]\r\n\x00") || isNonNoteEmbedTarget(target) {
		return "", "", false
	}
	return target, heading, true
}

func Embeds(text string) []Embed {
	var out []Embed
	comments := htmlCommentSpans(text)
	fence := ""
	inline := 0
	for offset := 0; offset < len(text); {
		end := strings.IndexByte(text[offset:], '\n')
		if end < 0 {
			end = len(text) - offset
		}
		line := text[offset : offset+end]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[0]
			count := 0
			for count < len(trimmed) && trimmed[count] == marker {
				count++
			}
			if fence == "" {
				fence = trimmed[:count]
			} else if marker == fence[0] && count >= len(fence) {
				fence = ""
			}
		} else if fence == "" && !strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "\t") {
			for index := 0; index < len(line); {
				if line[index] == '\\' {
					index += min(2, len(line)-index)
					continue
				}
				if line[index] == '`' {
					stop := index + 1
					for stop < len(line) && line[stop] == '`' {
						stop++
					}
					if inline == 0 {
						inline = stop - index
					} else if inline == stop-index {
						inline = 0
					}
					index = stop
					continue
				}
				if inline != 0 || !strings.HasPrefix(line[index:], "![[") {
					index++
					continue
				}
				stop := strings.Index(line[index+3:], "]]")
				if stop < 0 {
					break
				}
				stop += index + 5
				raw := line[index+3 : stop-2]
				target, heading, ok := ParseSectionRef(raw)
				_, hidden := inSpans(offset+index, comments)
				if ok && !hidden {
					_, label, _ := strings.Cut(raw, "|")
					out = append(out, Embed{offset + index, offset + stop, target, heading, label})
				}
				index = stop
			}
		}
		offset += end + 1
	}
	return out
}
