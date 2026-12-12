package plugin

import (
	"encoding/json"
	"fmt"
	"mime"
	"slices"
	"strings"
	"unicode"
)

const (
	MaxResultItemBytes  = 16 << 20
	MaxResultTotalBytes = 32 << 20
	MaxPanelStdoutBytes = 48 << 20
)

type Preview struct {
	Title          string          `json:"title"`
	HTML           string          `json:"html"`
	Text           string          `json:"text,omitempty"`
	Filename       string          `json:"filename,omitempty"`
	Fields         []SettingField  `json:"fields,omitempty"`
	Values         map[string]any  `json:"values,omitempty"`
	RefreshCommand string          `json:"refreshCommand,omitempty"`
	Actions        []PreviewAction `json:"actions,omitempty"`
}
type PreviewAction struct {
	Title   string         `json:"title"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}
type Clipboard struct {
	HTML string `json:"html,omitempty"`
	Text string `json:"text,omitempty"`
}
type File struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Data      []byte `json:"data"`
}

// SafeExportName accepts only portable, single-component filenames.
func SafeExportName(s string) bool {
	if s == "" || len(s) > 240 || strings.TrimSpace(s) != s || strings.HasSuffix(s, ".") || strings.ContainsAny(s, `/\\:<>"|?*`) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	base := strings.ToUpper(strings.SplitN(s, ".", 2)[0])
	if base == "" || base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" {
		return false
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
		return false
	}
	return true
}

// ValidateResponse is also used by the UI so alternative runtimes cannot bypass permissions.
func ValidateResponse(m Manifest, r *Response) error {
	if r == nil {
		return nil
	}
	has := func(p Permission) bool { return slices.Contains(m.Permissions, p) }
	if len(r.Files) > 0 && !has(PermUIPanel) {
		return fmt.Errorf("plugin: files require %s", PermUIPanel)
	}
	// Include metadata, values and action arguments in the aggregate budget.
	metadata := *r
	metadata.Files = make([]File, len(r.Files))
	for i, f := range r.Files {
		metadata.Files[i] = File{Name: f.Name, MediaType: f.MediaType}
	}
	metadata.Clipboard = nil
	if r.Preview != nil {
		p := *r.Preview
		p.HTML = ""
		p.Text = ""
		metadata.Preview = &p
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	total := len(encoded)
	if total > MaxResultTotalBytes {
		return fmt.Errorf("plugin: result metadata exceeds limit")
	}
	add := func(n int) error {
		if n > MaxResultItemBytes {
			return fmt.Errorf("plugin: result item exceeds %d bytes", MaxResultItemBytes)
		}
		total += n
		if total > MaxResultTotalBytes {
			return fmt.Errorf("plugin: results exceed %d bytes", MaxResultTotalBytes)
		}
		return nil
	}
	command := func(id string) bool {
		return slices.ContainsFunc(m.Contributes.Commands, func(c Command) bool { return c.ID == id })
	}
	if p := r.Preview; p != nil {
		if !has(PermUIPanel) {
			return fmt.Errorf("plugin: preview requires %s", PermUIPanel)
		}
		if err := add(len(p.HTML) + len(p.Text)); err != nil {
			return err
		}
		if p.Filename != "" && !SafeExportName(p.Filename) {
			return fmt.Errorf("plugin: unsafe preview filename")
		}
		if p.RefreshCommand != "" && !command(p.RefreshCommand) {
			return fmt.Errorf("plugin: undeclared refresh command")
		}
		if len(p.Fields) > 64 || len(p.Actions) > 32 {
			return fmt.Errorf("plugin: too many preview controls")
		}
		seen := map[string]bool{}
		for _, f := range p.Fields {
			if !settingID.MatchString(f.ID) || seen[f.ID] || f.Title == "" {
				return fmt.Errorf("plugin: invalid preview field")
			}
			seen[f.ID] = true
			switch f.Type {
			case "string", "textarea", "bool":
			case "select":
				if len(f.Options) == 0 || len(f.Options) > 256 {
					return fmt.Errorf("plugin: invalid select options")
				}
			default:
				return fmt.Errorf("plugin: unsupported preview field %q", f.Type)
			}
		}
		for _, a := range p.Actions {
			if a.Title == "" || !command(a.Command) {
				return fmt.Errorf("plugin: undeclared preview action")
			}
		}
	}
	if c := r.Clipboard; c != nil {
		if !has(PermClipboardWrite) {
			return fmt.Errorf("plugin: clipboard requires %s", PermClipboardWrite)
		}
		if err := add(len(c.HTML) + len(c.Text)); err != nil {
			return err
		}
	}
	if len(r.Files) > 32 {
		return fmt.Errorf("plugin: too many export files")
	}
	for _, f := range r.Files {
		if !SafeExportName(f.Name) {
			return fmt.Errorf("plugin: unsafe export filename")
		}
		if _, _, err := mime.ParseMediaType(f.MediaType); err != nil {
			return fmt.Errorf("plugin: invalid media type")
		}
		if err := add(len(f.Data)); err != nil {
			return err
		}
	}
	return nil
}
