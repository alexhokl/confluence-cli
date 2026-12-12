package cmd

import (
	"context"
	"fmt"
	"net/http"

	"github.com/alexhokl/confluence-cli/swagger"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

type deletePageOptions struct {
	id    int64
	purge bool
}

var deletePageOpts = deletePageOptions{}

var deletePageCmd = &cobra.Command{
	Use:   "page",
	Short: "Delete a page",
	Long: `Delete a Confluence page by its ID.

By default the page is moved to the trash of its space, where it can be
restored later. To permanently delete (purge) a page, run the command again
with --purge on the page once it is in the trash.

Child pages are not deleted; Confluence moves them up to the parent of the
deleted page.

Examples:
  # Move a page to the trash
  confluence-cli delete page -i 12345

  # Permanently delete a page that is already in the trash
  confluence-cli delete page -i 12345 --purge

**Permissions required**: permission to delete pages in the space, and
'Admin' permission for the space to purge.`,
	RunE: runDeletePage,
}

func init() {
	deleteCmd.AddCommand(deletePageCmd)
	deletePageCmd.Flags().Int64VarP(&deletePageOpts.id, "id", "i", 0, "Page ID (required)")
	deletePageCmd.Flags().BoolVar(&deletePageOpts.purge, "purge", false, "Permanently delete a page that is already in the trash")
	_ = deletePageCmd.MarkFlagRequired("id")
}

func runDeletePage(_ *cobra.Command, _ []string) error {
	if deletePageOpts.id == 0 {
		return fmt.Errorf("page ID is required")
	}

	ctx := context.WithValue(context.Background(), swagger.ContextBasicAuth, swagger.BasicAuth{
		UserName: viper.GetString("email"),
		Password: viper.GetString("api_key"),
	})

	if err := deletePage(ctx, newAPIClient(), deletePageOpts.id, deletePageOpts.purge); err != nil {
		return err
	}

	if deletePageOpts.purge {
		fmt.Printf("Page %d has been permanently deleted\n", deletePageOpts.id)
	} else {
		fmt.Printf("Page %d has been moved to the trash\n", deletePageOpts.id)
	}
	return nil
}

// deletePage moves the page with the given ID to the trash, or purges it
// from the trash when purge is true.
func deletePage(ctx context.Context, client *swagger.APIClient, id int64, purge bool) error {
	req := client.PageAPI.DeletePage(ctx, id)
	if purge {
		req = req.Purge(true)
	}

	resp, err := req.Execute()
	if resp == nil {
		return fmt.Errorf("failed to delete page %d: %w", id, err)
	}

	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		if purge {
			return fmt.Errorf("page %d not found in the trash (move it to the trash before purging)", id)
		}
		return fmt.Errorf("page %d not found", id)
	case http.StatusUnauthorized:
		return fmt.Errorf("unauthorized: check your credentials")
	case http.StatusForbidden:
		return fmt.Errorf("forbidden: you don't have permission to delete page %d", id)
	default:
		if err != nil {
			return fmt.Errorf("failed to delete page %d: %w", id, err)
		}
		return fmt.Errorf("failed to delete page %d: HTTP %d", id, resp.StatusCode)
	}
}
