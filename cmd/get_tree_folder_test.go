package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/alexhokl/confluence-cli/swagger"
)

// newTreePage returns a page with a parent of the given type (empty parentID for a root page).
func newTreePage(id, title, parentID string, parentType swagger.ParentContentType) swagger.PageBulk {
	page := swagger.NewPageBulk()
	page.SetId(id)
	page.SetTitle(title)
	if parentID != "" {
		page.SetParentId(parentID)
		page.SetParentType(parentType)
	}
	return *page
}

// newTreeFolder returns a folder with a parent of the given type.
func newTreeFolder(id, title, parentID string, parentType swagger.ParentContentType) folderInfo {
	return folderInfo{ID: id, Title: title, ParentID: parentID, ParentType: string(parentType)}
}

// capturePageTree runs printPageTree and returns what it printed.
func capturePageTree(t *testing.T, pages []swagger.PageBulk, folders []folderInfo, titleFilter, parentID string) string {
	t.Helper()
	oldNoColor := noColor
	noColor = true
	defer func() { noColor = oldNoColor }()

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	printPageTree(pages, folders, titleFilter, parentID)
	_ = w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("failed to read output: %v", err)
	}
	return buf.String()
}

func TestPrintPageTreeWithFolders(t *testing.T) {
	const (
		page   = swagger.PARENT_CONTENT_TYPE_PAGE
		folder = swagger.PARENT_CONTENT_TYPE_FOLDER
	)
	// Root > Architecture > [folder] Tracking > [folder] Nested > Deep Page
	//                                         > Registration
	pages := []swagger.PageBulk{
		newTreePage("1", "Root", "", ""),
		newTreePage("2", "Architecture", "1", page),
		newTreePage("3", "Registration", "10", folder),
		newTreePage("4", "Deep Page", "11", folder),
		newTreePage("5", "Other", "1", page),
	}
	folders := []folderInfo{
		newTreeFolder("10", "Tracking", "2", page),
		newTreeFolder("11", "Nested", "10", folder),
	}

	tests := []struct {
		name        string
		titleFilter string
		parentID    string
		expected    []string
		unexpected  []string
	}{
		{
			name: "folders nest under their parent page",
			expected: []string{
				"└── Root (ID: 1)",
				"    ├── Architecture (ID: 2)",
				"    │   └── [folder] Tracking (ID: 10)",
				"    │       ├── [folder] Nested (ID: 11)",
				"    │       │   └── Deep Page (ID: 4)",
				"    │       └── Registration (ID: 3)",
				"    └── Other (ID: 5)",
			},
		},
		{
			name:       "parent ID of a page includes pages inside folders",
			parentID:   "2",
			expected:   []string{"Architecture", "[folder] Tracking", "Registration", "Deep Page"},
			unexpected: []string{"Root", "Other"},
		},
		{
			name:       "parent ID of a folder",
			parentID:   "10",
			expected:   []string{"└── [folder] Tracking (ID: 10)", "Registration", "Deep Page"},
			unexpected: []string{"Architecture"},
		},
		{
			name:        "title filter keeps the folder path",
			titleFilter: "deep",
			expected:    []string{"Root", "Architecture", "[folder] Tracking", "[folder] Nested", "Deep Page"},
			unexpected:  []string{"Registration", "Other"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := capturePageTree(t, pages, folders, tt.titleFilter, tt.parentID)
			for _, s := range tt.expected {
				if !strings.Contains(output, s) {
					t.Errorf("expected output to contain %q, got:\n%s", s, output)
				}
			}
			for _, s := range tt.unexpected {
				if strings.Contains(output, s) {
					t.Errorf("expected output NOT to contain %q, got:\n%s", s, output)
				}
			}
		})
	}
}

func TestFetchParentFolders(t *testing.T) {
	// Folder 10 (under page 2) holds folder 11; folder 20 sits at the space root.
	serverFolders := map[string]folderInfo{
		"10": newTreeFolder("10", "Tracking", "2", swagger.PARENT_CONTENT_TYPE_PAGE),
		"11": newTreeFolder("11", "Nested", "10", swagger.PARENT_CONTENT_TYPE_FOLDER),
		"20": newTreeFolder("20", "Top Folder", "", ""),
	}
	requests := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/folders/")
		requests[id]++
		folder, ok := serverFolders[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// The real API returns createdAt as a number, which the generated model cannot decode
		body := map[string]any{
			"id":        folder.ID,
			"type":      "folder",
			"title":     folder.Title,
			"createdAt": 1700000000000,
		}
		if folder.ParentID != "" {
			body["parentId"] = folder.ParentID
			body["parentType"] = folder.ParentType
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Errorf("failed to encode folder: %v", err)
		}
	}))
	defer server.Close()

	pages := []swagger.PageBulk{
		newTreePage("2", "Architecture", "1", swagger.PARENT_CONTENT_TYPE_PAGE),
		newTreePage("3", "Deep Page", "11", swagger.PARENT_CONTENT_TYPE_FOLDER),
		newTreePage("4", "Also Deep", "11", swagger.PARENT_CONTENT_TYPE_FOLDER),
		newTreePage("5", "Under Top", "20", swagger.PARENT_CONTENT_TYPE_FOLDER),
		newTreePage("6", "Under Whiteboard", "30", swagger.PARENT_CONTENT_TYPE_WHITEBOARD),
	}

	folders, err := fetchParentFolders(context.Background(), newTestAPIClient(t, server.URL), pages)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	got := map[string]bool{}
	for _, f := range folders {
		got[f.ID] = true
		if want := serverFolders[f.ID]; f != want {
			t.Errorf("expected folder %+v, got %+v", want, f)
		}
	}
	for _, id := range []string{"10", "11", "20"} {
		if !got[id] {
			t.Errorf("expected folder %s to be fetched, got %v", id, got)
		}
		if requests[id] != 1 {
			t.Errorf("expected folder %s to be requested once, got %d", id, requests[id])
		}
	}
	if len(folders) != 3 {
		t.Errorf("expected 3 folders, got %d", len(folders))
	}
	if requests["30"] != 0 {
		t.Errorf("expected whiteboard parent not to be requested as a folder")
	}
}

func TestFetchParentFoldersError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	pages := []swagger.PageBulk{newTreePage("3", "Page", "11", swagger.PARENT_CONTENT_TYPE_FOLDER)}
	_, err := fetchParentFolders(context.Background(), newTestAPIClient(t, server.URL), pages)
	if err == nil || !strings.Contains(err.Error(), "failed to fetch folder 11") {
		t.Fatalf("expected error about folder 11, got %v", err)
	}
}
