package cmd

import (
	"errors"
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
