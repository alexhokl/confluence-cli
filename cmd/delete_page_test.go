package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/alexhokl/confluence-cli/swagger"
)

// newTestAPIClient returns an API client which sends requests to serverURL.
func newTestAPIClient(t *testing.T, serverURL string) *swagger.APIClient {
	t.Helper()
	cfg := swagger.NewConfiguration()
	cfg.Servers = swagger.ServerConfigurations{
		swagger.ServerConfiguration{URL: serverURL},
	}
	return swagger.NewAPIClient(cfg)
}

func TestDeletePage(t *testing.T) {
	tests := []struct {
		name         string
		purge        bool
		serverStatus int
		errContains  string
	}{
		{
			name:         "moved to trash",
			serverStatus: http.StatusNoContent,
		},
		{
			name:         "purged",
			purge:        true,
			serverStatus: http.StatusNoContent,
		},
		{
			name:         "not found",
			serverStatus: http.StatusNotFound,
			errContains:  "page 123 not found",
		},
		{
			name:         "purge of page not in trash",
			purge:        true,
			serverStatus: http.StatusNotFound,
			errContains:  "not found in the trash",
		},
		{
			name:         "unauthorized",
			serverStatus: http.StatusUnauthorized,
			errContains:  "unauthorized",
		},
		{
			name:         "forbidden",
			serverStatus: http.StatusForbidden,
			errContains:  "forbidden",
		},
		{
			name:         "server error",
			serverStatus: http.StatusInternalServerError,
			errContains:  "failed to delete page 123",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete {
					t.Errorf("expected DELETE method, got %s", r.Method)
				}
				if r.URL.Path != "/pages/123" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				if got, want := r.URL.Query().Get("purge"), strconv.FormatBool(tt.purge); got != want {
					t.Errorf("expected purge=%q, got %q", want, got)
				}
				user, pass, ok := r.BasicAuth()
				if !ok || user != "user@example.com" || pass != "secret" {
					t.Errorf("unexpected basic auth %q %q %v", user, pass, ok)
				}
				w.WriteHeader(tt.serverStatus)
			}))
			defer server.Close()

			ctx := context.WithValue(context.Background(), swagger.ContextBasicAuth, swagger.BasicAuth{
				UserName: "user@example.com",
				Password: "secret",
			})

			err := deletePage(ctx, newTestAPIClient(t, server.URL), 123, tt.purge)
			if tt.errContains == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.errContains)
			}
			if !strings.Contains(err.Error(), tt.errContains) {
				t.Errorf("expected error containing %q, got %q", tt.errContains, err.Error())
			}
		})
	}
}

func TestDeletePageEmptyID(t *testing.T) {
	origID := deletePageOpts.id
	defer func() { deletePageOpts.id = origID }()

	deletePageOpts.id = 0

	err := runDeletePage(nil, nil)
	if err == nil {
		t.Fatal("expected error for empty page ID, got nil")
	}
	if err.Error() != "page ID is required" {
		t.Errorf("expected 'page ID is required' error, got: %s", err.Error())
	}
}

func TestDeletePageCommandMetadata(t *testing.T) {
	cmd := deletePageCmd

	if cmd.Use != "page" {
		t.Errorf("expected Use to be 'page', got '%s'", cmd.Use)
	}
	if cmd.Short == "" {
		t.Error("expected Short description to be set")
	}
	if cmd.Long == "" {
		t.Error("expected Long description to be set")
	}
	if cmd.RunE == nil {
		t.Error("expected RunE to be set")
	}

	idFlag := cmd.Flags().Lookup("id")
	if idFlag == nil {
		t.Fatal("expected 'id' flag to exist")
	}
	if idFlag.Shorthand != "i" {
		t.Errorf("expected 'id' flag shorthand to be 'i', got '%s'", idFlag.Shorthand)
	}

	purgeFlag := cmd.Flags().Lookup("purge")
	if purgeFlag == nil {
		t.Fatal("expected 'purge' flag to exist")
	}
	if purgeFlag.DefValue != "false" {
		t.Errorf("expected 'purge' flag default to be 'false', got '%s'", purgeFlag.DefValue)
	}
}
