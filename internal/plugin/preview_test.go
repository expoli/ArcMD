package plugin

import (
	"strings"
	"testing"
)

func previewManifest() Manifest {
	return Manifest{Permissions: []Permission{PermUIPanel, PermClipboardWrite}, Contributes: Contributes{Commands: []Command{{ID: "refresh"}, {ID: "send"}}}}
}
func TestPreviewResponsePermissionsAndBounds(t *testing.T) {
	m := previewManifest()
	tests := []struct {
		name  string
		r     *Response
		perms []Permission
	}{
		{"preview permission", &Response{Preview: &Preview{}}, nil},
		{"file permission", &Response{Files: []File{{Name: "a.zip", MediaType: "application/zip"}}}, nil},
		{"clipboard permission", &Response{Clipboard: &Clipboard{}}, []Permission{PermUIPanel}},
		{"unknown action", &Response{Preview: &Preview{Actions: []PreviewAction{{Title: "Send", Command: "unknown"}}}}, m.Permissions},
		{"unknown refresh", &Response{Preview: &Preview{RefreshCommand: "unknown"}}, m.Permissions},
		{"unsafe path", &Response{Files: []File{{Name: "../a.zip", MediaType: "application/zip"}}}, m.Permissions},
		{"single item", &Response{Preview: &Preview{HTML: strings.Repeat("x", MaxResultItemBytes+1)}}, m.Permissions},
		{"total", &Response{Preview: &Preview{HTML: strings.Repeat("x", MaxResultItemBytes)}, Clipboard: &Clipboard{Text: strings.Repeat("x", MaxResultItemBytes)}}, m.Permissions},
		{"metadata", &Response{Preview: &Preview{Values: map[string]any{"css": strings.Repeat("x", MaxResultTotalBytes+1)}}}, m.Permissions},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m.Permissions = tc.perms
			if err := ValidateResponse(m, tc.r); err == nil {
				t.Fatal("accepted invalid result")
			}
		})
	}
	m = previewManifest()
	if err := ValidateResponse(m, &Response{Preview: &Preview{HTML: "<p>ok</p>", RefreshCommand: "refresh", Fields: []SettingField{{ID: "css", Title: "CSS", Type: "textarea"}}}, Files: []File{{Name: "export.zip", MediaType: "application/zip", Data: []byte("zip")}}}); err != nil {
		t.Fatal(err)
	}
}
func TestPreviewSafeFilename(t *testing.T) {
	for _, name := range []string{"../x", "a/b", "a\\b", "CON.txt", "lpt1.zip", "a:", "..", "a\n.txt", "file.", " file"} {
		if SafeExportName(name) {
			t.Errorf("accepted %q", name)
		}
	}
	for _, name := range []string{"文章.html", "archive.zip", "preview.html"} {
		if !SafeExportName(name) {
			t.Errorf("rejected %q", name)
		}
	}
}
func TestPluginPreviewLinksAndContainers(t *testing.T) {
	out, err := SafePreviewHTML(`<details open><summary>Summary</summary><custom-box>Body <kbd>Enter</kbd></custom-box></details><a href="https://example.com/a">HTTPS</a><a href="http://example.com">HTTP</a><a href="mailto:a@example.com">Mail</a><a href="#section">Anchor</a><a href="javascript:alert(1)">Bad</a><iframe>Hidden danger</iframe>`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`href="https://example.com/a"`, `href="http://example.com"`, `href="mailto:a@example.com"`, `href="#section"`, "Summary", "Body", "<kbd>Enter</kbd>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	for _, bad := range []string{"javascript:", "Hidden danger", "custom-box"} {
		if strings.Contains(out, bad) {
			t.Errorf("retained %q", bad)
		}
	}
}

func TestPreviewHTMLSanitizer(t *testing.T) {
	raw := `<style>p { color: red; }</style><p style="font-size:16px" onclick="evil()">Hello<img src="data:image/png;base64,YQ=="></p><script>alert(1)</script><link rel="stylesheet" href="https://evil/a.css"><iframe src="file:///etc/passwd"></iframe><img src="file:///etc/passwd"><img src="https://evil/x"><style>@import 'https://evil';</style><div style="background:u\\72l(https://evil)">safe</div><svg onload="evil()"></svg><meta http-equiv="refresh" content="0;url=https://evil">`
	out, err := SafePreviewHTML(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "onclick", "<iframe", "https://evil", "file:///", "@import", "<svg", "onload", "u\\72l"} {
		if strings.Contains(out, bad) {
			t.Errorf("unsafe output contains %q", bad)
		}
	}
	for _, good := range []string{"p { color: red; }", "font-size:16px", "data:image/png;base64,YQ==", "Content-Security-Policy"} {
		if !strings.Contains(out, good) {
			t.Errorf("missing %q", good)
		}
	}
	again, err := SafePreviewHTML(out)
	if err != nil {
		t.Fatal(err)
	}
	if again != out {
		t.Fatal("sanitizer is not idempotent")
	}
}
