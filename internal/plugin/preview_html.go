package plugin

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

const PreviewCSP = "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src 'none'; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"

// SafePreviewHTML uses the same policy for viewing, clipboard and HTML export.
// CSS is deliberately conservative: no escapes, comments, at-rules or URL functions.
// This keeps theme rules without allowing CSS to fetch resources or execute code.
func SafePreviewHTML(source string) (string, error) {
	if len(source) > MaxResultItemBytes {
		return "", fmt.Errorf("plugin: HTML exceeds limit")
	}
	root, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	allowed := " html head body title style p div section article header footer main span strong b em i u s del mark small sub sup br hr h1 h2 h3 h4 h5 h6 blockquote pre code ul ol li table thead tbody tfoot tr th td caption colgroup col figure figcaption img a dl dt dd details summary kbd samp var abbr time "
	var clean func(*html.Node)
	clean = func(n *html.Node) {
		for ch := n.FirstChild; ch != nil; {
			next := ch.NextSibling
			if ch.Type == html.CommentNode || ch.Type == html.DoctypeNode || (ch.Type == html.ElementNode && (ch.Namespace != "" || !strings.Contains(allowed, " "+ch.Data+" "))) {
				// Unknown containers are unwrapped; active content is discarded entirely.
				if ch.Type == html.ElementNode && ch.Namespace == "" && !strings.Contains(" script iframe object embed svg math template noscript style link meta base ", " "+ch.Data+" ") {
					clean(ch)
					for ch.FirstChild != nil {
						child := ch.FirstChild
						ch.RemoveChild(child)
						n.InsertBefore(child, ch)
					}
				}
				n.RemoveChild(ch)
				ch = next
				continue
			}
			if ch.Type == html.ElementNode {
				attrs := ch.Attr[:0]
				for _, a := range ch.Attr {
					if a.Namespace != "" {
						continue
					}
					keep := false
					switch a.Key {
					case "class", "id", "title", "alt", "lang", "dir", "width", "height", "colspan", "rowspan", "align":
						keep = true
					case "href":
						u, err := url.Parse(a.Val)
						keep = ch.Data == "a" && err == nil && (strings.HasPrefix(a.Val, "#") || ((u.Scheme == "http" || u.Scheme == "https") && u.Host != "") || (u.Scheme == "mailto" && u.Opaque != ""))
					case "open":
						keep = ch.Data == "details"
					case "style":
						keep = safeThemeCSS(a.Val)
					case "src":
						lower := strings.ToLower(a.Val)
						keep = ch.Data == "img" && (strings.HasPrefix(lower, "data:image/png;base64,") || strings.HasPrefix(lower, "data:image/jpeg;base64,") || strings.HasPrefix(lower, "data:image/gif;base64,") || strings.HasPrefix(lower, "data:image/webp;base64,"))
					}
					if keep {
						attrs = append(attrs, a)
					}
				}
				ch.Attr = attrs
				if ch.Data == "style" {
					var css strings.Builder
					for t := ch.FirstChild; t != nil; t = t.NextSibling {
						css.WriteString(t.Data)
					}
					if !safeThemeCSS(css.String()) {
						n.RemoveChild(ch)
						ch = next
						continue
					}
				}
			}
			clean(ch)
			ch = next
		}
	}
	clean(root)
	var out bytes.Buffer
	// The policy is injected before any plugin-controlled content.
	var inject func(*html.Node)
	inject = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "head" {
			n.InsertBefore(&html.Node{Type: html.ElementNode, Data: "meta", Attr: []html.Attribute{{Key: "http-equiv", Val: "Content-Security-Policy"}, {Key: "content", Val: PreviewCSP}}}, n.FirstChild)
			n.InsertBefore(&html.Node{Type: html.ElementNode, Data: "meta", Attr: []html.Attribute{{Key: "charset", Val: "utf-8"}}}, n.FirstChild)
			return
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			inject(ch)
		}
	}
	inject(root)
	out.WriteString("<!doctype html>")
	if err := html.Render(&out, root); err != nil {
		return "", err
	}
	return out.String(), nil
}

func safeThemeCSS(s string) bool {
	lower := strings.ToLower(s)
	if strings.ContainsAny(lower, "\\@<>") {
		return false
	}
	for _, bad := range []string{"/*", "*/", "url", "expression", "-moz-binding", "behavior", "image-set", "image(", "src("} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	for _, r := range s {
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}
