package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const updatePageJSON = `{"id":"123","title":"Design","status":"current","version":{"number":4},
	"body":{"storage":{"representation":"storage","value":"<p>Hello</p>"}}}`

// setUpdatePageOptions sets the options of update page for the test.
func setUpdatePageOptions(t *testing.T, format, title, contentFile, message string, noEdit bool) {
	t.Helper()
	restore(t, &updatePageID)
	restore(t, &updatePageMessage)
	restore(t, &updatePageFormat)
	restore(t, &updatePageTitle)
	restore(t, &updatePageContentFile)
	restore(t, &updatePageNoEdit)
	updatePageID, updatePageFormat, updatePageTitle, updatePageContentFile, updatePageMessage, updatePageNoEdit = 123, format, title, contentFile, message, noEdit
}

func writeContentFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "content")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunUpdatePage(t *testing.T) {
	tests := []struct {
		name        string
		format      string
		title       string
		content     string
		noEdit      bool
		wantTitle   string
		wantStorage string
		want        []string
	}{
		{
			name: "markdown content", format: "md", content: "Hello **world**\n",
			wantTitle: "Design", wantStorage: "<strong>world</strong>",
			want: []string{"Page 'Design' (ID: 123) updated successfully (version 5)"},
		},
		{
			name: "storage content", format: "storage", content: "<p>New</p>",
			wantTitle: "Design", wantStorage: "<p>New</p>",
			want: []string{"updated successfully (version 5)"},
		},
		{
			name: "rename only", format: "md", title: "Design v2", noEdit: true,
			wantTitle: "Design v2", wantStorage: "<p>Hello</p>",
			want: []string{"Page 'Design' (ID: 123) renamed to 'Design v2'", "Page 'Design v2' (ID: 123) updated successfully"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentFile := ""
			if !tt.noEdit {
				contentFile = writeContentFile(t, tt.content)
			}
			setUpdatePageOptions(t, tt.format, tt.title, contentFile, "Fixed typos", tt.noEdit)
			site := useFakeSite(t)
			site.handleJSON("GET /api/v2/pages/123", updatePageJSON)
			site.handleJSON("PUT /api/v2/pages/123", `{"id":"123"}`)

			out, err := captureOutput(t, func() error { return runUpdatePage(nil, nil) })
			if err != nil {
				t.Fatalf("runUpdatePage() error = %v", err)
			}
			assertContains(t, out, tt.want...)

			body := decodeBody(t, site.lastRequestTo("PUT /api/v2/pages/123"))
			if body["id"] != "123" || body["status"] != "current" || body["title"] != tt.wantTitle {
				t.Errorf("body = %v", body)
			}
			version, _ := body["version"].(map[string]any)
			if version["number"] != float64(5) || version["message"] != "Fixed typos" {
				t.Errorf("version = %v, want number 5 and the message", version)
			}
			content, _ := body["body"].(map[string]any)
			if content["representation"] != "storage" || !strings.Contains(content["value"].(string), tt.wantStorage) {
				t.Errorf("body.body = %v, want storage containing %q", content, tt.wantStorage)
			}
		})
	}
}

func TestRunUpdatePageNoChanges(t *testing.T) {
	setUpdatePageOptions(t, "storage", "", writeContentFile(t, "<p>Hello</p>"), "", false)
	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/pages/123", updatePageJSON)

	out, err := captureOutput(t, func() error { return runUpdatePage(nil, nil) })
	if err != nil {
		t.Fatalf("runUpdatePage() error = %v", err)
	}
	assertContains(t, out, "No changes detected, page not updated")
	if n := len(site.requestsTo("PUT /api/v2/pages/123")); n != 0 {
		t.Errorf("PUT requests = %d, want none", n)
	}
}

func TestRunUpdatePageErrors(t *testing.T) {
	tests := []struct {
		name  string
		page  string
		file  string
		setup func(*fakeSite)
		want  string
	}{
		{name: "get fails", setup: func(s *fakeSite) { s.handleError("GET /api/v2/pages/123") }, want: "failed to get page"},
		{name: "no body", page: `{"id":"123","title":"Design","version":{"number":1}}`, want: "page has no body content"},
		{name: "no storage", page: `{"id":"123","title":"Design","version":{"number":1},"body":{"view":{"value":"x"}}}`, want: "page storage content not available"},
		{name: "content file missing", page: updatePageJSON, file: "missing", want: "failed to read content file"},
		{name: "update fails", page: updatePageJSON, setup: func(s *fakeSite) { s.handleError("PUT /api/v2/pages/123") }, want: "failed to update page"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := writeContentFile(t, "<p>Changed</p>")
			if tt.file != "" {
				file = filepath.Join(t.TempDir(), tt.file)
			}
			setUpdatePageOptions(t, "storage", "", file, "", false)
			site := useFakeSite(t)
			if tt.page != "" {
				site.handleJSON("GET /api/v2/pages/123", tt.page)
			}
			if tt.setup != nil {
				tt.setup(site)
			}
			_, err := captureOutput(t, func() error { return runUpdatePage(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}

func TestRunUpdatePageWithEditor(t *testing.T) {
	// An editor that replaces the content of the file it is given.
	useFakeEditor(t, "#!/bin/sh\nprintf '<p>From editor</p>' > \"$1\"\n")
	setUpdatePageOptions(t, "storage", "", "", "", false)
	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/pages/123", updatePageJSON)
	site.handleJSON("PUT /api/v2/pages/123", `{"id":"123"}`)

	if _, err := captureOutput(t, func() error { return runUpdatePage(nil, nil) }); err != nil {
		t.Fatalf("runUpdatePage() error = %v", err)
	}
	content, _ := decodeBody(t, site.lastRequestTo("PUT /api/v2/pages/123"))["body"].(map[string]any)
	if content["value"] != "<p>From editor</p>" {
		t.Errorf("updated content = %v", content["value"])
	}
}
