package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

type movePageOptions struct {
	id       int64
	parentID int64
}

var movePageOpts = movePageOptions{}

var movePageCmd = &cobra.Command{
	Use:   "page",
	Short: "Move a page under another parent page",
	Long: `Move a Confluence page so that it becomes the last child of another page.

Child pages of the moved page move with it. The new parent may be in another
space, in which case the page moves to that space.

Examples:
  # Make page 12345 a child of page 67890
  confluence-cli move page -i 12345 --parent-id 67890

**Permissions required**: permission to edit the page and to add pages under
the new parent.`,
	RunE: runMovePage,
}

func init() {
	moveCmd.AddCommand(movePageCmd)
	movePageCmd.Flags().Int64VarP(&movePageOpts.id, "id", "i", 0, "ID of the page to move (required)")
	movePageCmd.Flags().Int64VarP(&movePageOpts.parentID, "parent-id", "p", 0, "ID of the new parent page (required)")
	_ = movePageCmd.MarkFlagRequired("id")
	_ = movePageCmd.MarkFlagRequired("parent-id")
}

func runMovePage(_ *cobra.Command, _ []string) error {
	if movePageOpts.id == 0 {
		return fmt.Errorf("page ID is required")
	}
	if movePageOpts.parentID == 0 {
		return fmt.Errorf("parent page ID is required")
	}
	if movePageOpts.id == movePageOpts.parentID {
		return fmt.Errorf("a page cannot be moved under itself")
	}

	err := movePage(
		context.Background(),
		&http.Client{},
		confluenceBaseURL(),
		viper.GetString("email"),
		viper.GetString("api_key"),
		movePageOpts.id,
		movePageOpts.parentID,
	)
	if err != nil {
		return err
	}

	fmt.Printf("Page %d has been moved under page %d\n", movePageOpts.id, movePageOpts.parentID)
	return nil
}

// movePage makes a page the last child of parentID via REST API v1, as API
// v2 has no endpoint for moving a page.
func movePage(
	ctx context.Context,
	httpClient *http.Client,
	baseURL, email, apiKey string,
	id, parentID int64,
) error {
	url := fmt.Sprintf("%s/rest/api/content/%d/move/append/%d", baseURL, id, parentID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.SetBasicAuth(email, apiKey)
	req.Header.Set("X-Atlassian-Token", "no-check")
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to move page %d: %w", id, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	body, _ := io.ReadAll(resp.Body)
	switch resp.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("page %d or parent page %d not found", id, parentID)
	case http.StatusUnauthorized:
		return fmt.Errorf("unauthorized: check your credentials")
	case http.StatusForbidden:
		return fmt.Errorf("forbidden: you don't have permission to move page %d under page %d", id, parentID)
	default:
		return fmt.Errorf("failed to move page %d: status %d: %s", id, resp.StatusCode, string(body))
	}
}
