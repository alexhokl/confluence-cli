package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdatePageFormatFlag(t *testing.T) {
	flag := updatePageCmd.Flags().Lookup("format")
	if flag == nil {
		t.Fatal("expected 'format' flag to exist")
	}
	if flag.Shorthand != "f" {
		t.Errorf("expected shorthand 'f', got '%s'", flag.Shorthand)
	}
	if flag.DefValue != updateFormatMarkdown {
		t.Errorf("expected default %q, got %q", updateFormatMarkdown, flag.DefValue)
	}
}

func TestRunUpdatePageInvalidFormat(t *testing.T) {
	originalID, originalFormat := updatePageID, updatePageFormat
	defer func() { updatePageID, updatePageFormat = originalID, originalFormat }()

	updatePageID = 123
	updatePageFormat = "html"
	err := runUpdatePage(nil, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid format") {
		t.Fatalf("expected invalid format error, got %v", err)
	}
}

func TestEditStorage(t *testing.T) {
	// Storage with a page link and a sized image, which the markdown
	// round-trip would not keep as they are.
	original := `<p>See <ac:link><ri:page ri:content-title="Other" /></ac:link>.</p>` +
		`<ac:image ac:width="300"><ri:attachment ri:filename="a.png" /></ac:image>`

	tests := []struct {
		name        string
		format      string
		edit        func(string) (string, error)
		want        string
		wantChanged bool
		errContains string
	}{
		{
			name:   "storage edit is sent unchanged",
			format: updateFormatStorage,
			edit: func(s string) (string, error) {
				return s + `<h2>New</h2>`, nil
			},
			want:        original + `<h2>New</h2>`,
			wantChanged: true,
		},
		{
			name:   "storage editor receives raw storage",
			format: updateFormatStorage,
			edit: func(s string) (string, error) {
				if s != original {
					return "", errors.New("editor did not get the raw storage")
				}
				return s, nil
			},
			wantChanged: false,
		},
		{
			name:        "storage editor error",
			format:      updateFormatStorage,
			edit:        func(string) (string, error) { return "", errors.New("boom") },
			errContains: "failed to edit content",
		},
		{
			name:        "markdown without change",
			format:      updateFormatMarkdown,
			edit:        func(s string) (string, error) { return s, nil },
			wantChanged: false,
		},
		{
			name:   "markdown with change",
			format: updateFormatMarkdown,
			edit: func(s string) (string, error) {
				return s + "\n\nAdded paragraph\n", nil
			},
			wantChanged: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed, err := editStorage(tt.format, original, tt.edit)
			if tt.errContains != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errContains) {
					t.Fatalf("expected error containing %q, got %v", tt.errContains, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tt.wantChanged)
			}
			if tt.want != "" && got != tt.want {
				t.Errorf("storage = %q, want %q", got, tt.want)
			}
			if tt.format == updateFormatMarkdown && changed && !strings.Contains(got, "Added paragraph") {
				t.Errorf("expected new paragraph in storage, got %q", got)
			}
		})
	}
}

func TestUpdatePageTitleFlag(t *testing.T) {
	flag := updatePageCmd.Flags().Lookup("title")
	if flag == nil {
		t.Fatal("expected 'title' flag to exist")
	}
	if flag.Shorthand != "t" {
		t.Errorf("expected shorthand 't', got '%s'", flag.Shorthand)
	}
	if flag.DefValue != "" {
		t.Errorf("expected empty default, got %q", flag.DefValue)
	}
}

func TestResolveTitle(t *testing.T) {
	tests := []struct {
		name        string
		current     string
		requested   string
		want        string
		wantRenamed bool
	}{
		{"no title given", "Old", "", "Old", false},
		{"blank title given", "Old", "   ", "Old", false},
		{"same title", "Old", "Old", "Old", false},
		{"new title", "Old", "New", "New", true},
		{"new title with spaces trimmed", "Old", "  New  ", "New", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, renamed := resolveTitle(tt.current, tt.requested)
			if got != tt.want || renamed != tt.wantRenamed {
				t.Errorf("resolveTitle(%q, %q) = (%q, %v), want (%q, %v)", tt.current, tt.requested, got, renamed, tt.want, tt.wantRenamed)
			}
		})
	}
}

func TestUpdatePageContentFlags(t *testing.T) {
	for _, name := range []string{"content-file", "no-edit"} {
		if updatePageCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected %q flag to exist", name)
		}
	}
}

func TestRunUpdatePageContentFileAndNoEdit(t *testing.T) {
	originalID, originalFile, originalNoEdit := updatePageID, updatePageContentFile, updatePageNoEdit
	defer func() {
		updatePageID, updatePageContentFile, updatePageNoEdit = originalID, originalFile, originalNoEdit
	}()

	updatePageID = 123
	updatePageContentFile = "page.md"
	updatePageNoEdit = true
	err := runUpdatePage(nil, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot be used together") {
		t.Fatalf("expected mutually exclusive error, got %v", err)
	}
}

func TestRunUpdatePageUnsupportedEditor(t *testing.T) {
	originalID, originalFile, originalNoEdit := updatePageID, updatePageContentFile, updatePageNoEdit
	defer func() {
		updatePageID, updatePageContentFile, updatePageNoEdit = originalID, originalFile, originalNoEdit
	}()
	t.Setenv("EDITOR", "true")

	updatePageID = 123
	updatePageContentFile = ""
	updatePageNoEdit = false
	err := runUpdatePage(nil, nil)
	if err == nil || !strings.Contains(err.Error(), "unsupported EDITOR") {
		t.Fatalf("expected unsupported EDITOR error before any API call, got %v", err)
	}
}

func TestContentEditor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.md")
	if err := os.WriteFile(path, []byte("# From file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := contentEditor(path, nil)("ignored current content")
	if err != nil || got != "# From file\n" {
		t.Errorf("content file: got %q, %v", got, err)
	}

	got, err = contentEditor(stdinContentFile, strings.NewReader("from stdin"))("ignored")
	if err != nil || got != "from stdin" {
		t.Errorf("stdin: got %q, %v", got, err)
	}

	if _, err := contentEditor(filepath.Join(t.TempDir(), "missing.md"), nil)("x"); err == nil {
		t.Error("missing content file: expected error")
	}
}

func TestEditStorageWithContentFile(t *testing.T) {
	// --content-file with --format storage sends the file as the new storage.
	path := filepath.Join(t.TempDir(), "page.xhtml")
	if err := os.WriteFile(path, []byte("<p>new</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, changed, err := editStorage(updateFormatStorage, "<p>old</p>", contentEditor(path, nil))
	if err != nil || !changed || got != "<p>new</p>" {
		t.Errorf("editStorage() = %q, %v, %v", got, changed, err)
	}
}
