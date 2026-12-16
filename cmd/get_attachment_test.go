package cmd

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newAttachmentServer serves a page's attachment list (API v2, under /api)
// and the download of a.png (under /wiki).
func newAttachmentServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/pages/123/attachments", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("filename")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Query().Get("cursor") == "" && name == "":
			_, _ = fmt.Fprint(w, `{"results":[{"id":"att1","title":"a.png","mediaType":"image/png","fileSize":3,"downloadLink":"/download/attachments/123/a.png"}],"_links":{"next":"/wiki/api/v2/pages/123/attachments?cursor=c2"}}`)
		case r.URL.Query().Get("cursor") == "c2":
			_, _ = fmt.Fprint(w, `{"results":[{"id":"att2","title":"b.zip","mediaType":"application/zip","fileSize":10}],"_links":{}}`)
		case name == "a.png":
			_, _ = fmt.Fprint(w, `{"results":[{"id":"att1","title":"a.png","downloadLink":"/download/attachments/123/a.png"}],"_links":{}}`)
		default:
			_, _ = fmt.Fprint(w, `{"results":[],"_links":{}}`)
		}
	})
	mux.HandleFunc("/wiki/download/attachments/123/a.png", func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "user@example.com" || pass != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, "PNG")
	})
	return httptest.NewServer(mux)
}

func TestListPageAttachmentsPaginates(t *testing.T) {
	server := newAttachmentServer(t)
	defer server.Close()

	got, err := listPageAttachments(context.Background(), newTestAPIClient(t, server.URL+"/api"), 123, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0].GetTitle() != "a.png" || got[1].GetTitle() != "b.zip" {
		t.Fatalf("unexpected attachments: %+v", got)
	}
}

func TestGetAttachment(t *testing.T) {
	server := newAttachmentServer(t)
	defer server.Close()
	client := newTestAPIClient(t, server.URL+"/api")

	data, err := getAttachment(context.Background(), client, server.Client(), server.URL+"/wiki", "user@example.com", "key", 123, "a.png")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(data) != "PNG" {
		t.Errorf("data = %q, want %q", data, "PNG")
	}

	_, err = getAttachment(context.Background(), client, server.Client(), server.URL+"/wiki", "user@example.com", "key", 123, "missing.png")
	if err == nil || !strings.Contains(err.Error(), "not found on page 123") {
		t.Errorf("expected not found error, got %v", err)
	}

	_, err = getAttachment(context.Background(), client, server.Client(), server.URL+"/wiki", "user@example.com", "wrong", 123, "a.png")
	if err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Errorf("expected status 401 error, got %v", err)
	}
}

func TestRunGetAttachmentValidation(t *testing.T) {
	original := getAttachmentOpts
	defer func() { getAttachmentOpts = original }()

	existing := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(existing, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		opts     getAttachmentOptions
		errorMsg string
	}{
		{"missing page ID", getAttachmentOptions{name: "a.png"}, "page ID is required"},
		{"missing name", getAttachmentOptions{pageID: 123}, "attachment name is required"},
		{"existing output", getAttachmentOptions{pageID: 123, name: "a.png", output: existing}, "already exists"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getAttachmentOpts = tt.opts
			err := runGetAttachment(nil, nil)
			if err == nil || !strings.Contains(err.Error(), tt.errorMsg) {
				t.Fatalf("expected error containing %q, got %v", tt.errorMsg, err)
			}
		})
	}
}
