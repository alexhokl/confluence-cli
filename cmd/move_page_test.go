package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMovePageFlags(t *testing.T) {
	for _, tt := range []struct{ name, shorthand string }{
		{"id", "i"},
		{"parent-id", "p"},
	} {
		flag := movePageCmd.Flags().Lookup(tt.name)
		if flag == nil {
			t.Fatalf("expected '%s' flag to exist", tt.name)
		}
		if flag.Shorthand != tt.shorthand {
			t.Errorf("expected '%s' shorthand '%s', got '%s'", tt.name, tt.shorthand, flag.Shorthand)
		}
	}
}

func TestRunMovePageValidation(t *testing.T) {
	original := movePageOpts
	defer func() { movePageOpts = original }()

	tests := []struct {
		name     string
		opts     movePageOptions
		errorMsg string
	}{
		{"missing page ID", movePageOptions{parentID: 2}, "page ID is required"},
		{"missing parent ID", movePageOptions{id: 1}, "parent page ID is required"},
		{"same page", movePageOptions{id: 1, parentID: 1}, "cannot be moved under itself"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			movePageOpts = tt.opts
			err := runMovePage(nil, nil)
			if err == nil || !strings.Contains(err.Error(), tt.errorMsg) {
				t.Fatalf("expected error containing %q, got %v", tt.errorMsg, err)
			}
		})
	}
}

func TestMovePage(t *testing.T) {
	tests := []struct {
		name         string
		serverStatus int
		errContains  string
	}{
		{name: "moved", serverStatus: http.StatusOK},
		{name: "not found", serverStatus: http.StatusNotFound, errContains: "page 123 or parent page 456 not found"},
		{name: "unauthorized", serverStatus: http.StatusUnauthorized, errContains: "unauthorized"},
		{name: "forbidden", serverStatus: http.StatusForbidden, errContains: "forbidden"},
		{name: "bad request", serverStatus: http.StatusBadRequest, errContains: "status 400"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut {
					t.Errorf("expected PUT, got %s", r.Method)
				}
				if r.URL.Path != "/rest/api/content/123/move/append/456" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				if user, pass, ok := r.BasicAuth(); !ok || user != "user@example.com" || pass != "key" {
					t.Errorf("unexpected basic auth %q %q %v", user, pass, ok)
				}
				if r.Header.Get("X-Atlassian-Token") != "no-check" {
					t.Error("expected X-Atlassian-Token: no-check")
				}
				w.WriteHeader(tt.serverStatus)
			}))
			defer server.Close()

			err := movePage(context.Background(), server.Client(), server.URL, "user@example.com", "key", 123, 456)
			if tt.errContains == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.errContains) {
				t.Fatalf("expected error containing %q, got %v", tt.errContains, err)
			}
		})
	}
}
