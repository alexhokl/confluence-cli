package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"

	"github.com/alexhokl/confluence-cli/swagger"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

type getAttachmentOptions struct {
	pageID int64
	name   string
	output string
	force  bool
}

var getAttachmentOpts = getAttachmentOptions{}

var getAttachmentCmd = &cobra.Command{
	Use:   "attachment",
	Short: "Download an attachment of a page",
	Long: `Download an attachment of a Confluence page by its file name.

The file is saved as --output, or under its own name in the current directory.
An existing file is not overwritten unless --force is given.

Examples:
  # Download diagram.png of page 12345 to ./diagram.png
  confluence-cli get attachment --page-id 12345 --name diagram.png

  # Download to another path
  confluence-cli get attachment --page-id 12345 --name diagram.png -o /tmp/old-diagram.png`,
	RunE: runGetAttachment,
}

func init() {
	getCmd.AddCommand(getAttachmentCmd)
	getAttachmentCmd.Flags().Int64VarP(&getAttachmentOpts.pageID, "page-id", "i", 0, "Page ID (required)")
	getAttachmentCmd.Flags().StringVarP(&getAttachmentOpts.name, "name", "n", "", "File name of the attachment (required)")
	getAttachmentCmd.Flags().StringVarP(&getAttachmentOpts.output, "output", "o", "", "Path to save the file to (default: the attachment name)")
	getAttachmentCmd.Flags().BoolVar(&getAttachmentOpts.force, "force", false, "Overwrite the output file if it exists")
	_ = getAttachmentCmd.MarkFlagRequired("page-id")
	_ = getAttachmentCmd.MarkFlagRequired("name")
}

func runGetAttachment(_ *cobra.Command, _ []string) error {
	if getAttachmentOpts.pageID == 0 {
		return fmt.Errorf("page ID is required")
	}
	if getAttachmentOpts.name == "" {
		return fmt.Errorf("attachment name is required")
	}

	output := getAttachmentOpts.output
	if output == "" {
		output = getAttachmentOpts.name
	}
	if !getAttachmentOpts.force {
		if _, err := os.Stat(output); err == nil {
			return fmt.Errorf("file %s already exists (use --force to overwrite)", output)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("failed to check output file: %w", err)
		}
	}

	ctx := context.WithValue(context.Background(), swagger.ContextBasicAuth, swagger.BasicAuth{
		UserName: viper.GetString("email"),
		Password: viper.GetString("api_key"),
	})

	data, err := getAttachment(
		ctx,
		newAPIClient(),
		&http.Client{},
		confluenceBaseURL(),
		viper.GetString("email"),
		viper.GetString("api_key"),
		getAttachmentOpts.pageID,
		getAttachmentOpts.name,
	)
	if err != nil {
		return err
	}

	if err := os.WriteFile(output, data, 0o600); err != nil {
		return fmt.Errorf("failed to write %s: %w", output, err)
	}

	fmt.Printf("Attachment '%s' of page %d saved to %s (%d bytes)\n", getAttachmentOpts.name, getAttachmentOpts.pageID, output, len(data))
	return nil
}

// getAttachment finds the attachment of a page by its file name and returns
// its content.
func getAttachment(
	ctx context.Context,
	client *swagger.APIClient,
	httpClient *http.Client,
	baseURL, email, apiKey string,
	pageID int64,
	name string,
) ([]byte, error) {
	attachments, err := listPageAttachments(ctx, client, pageID, name)
	if err != nil {
		return nil, err
	}

	for _, att := range attachments {
		if att.GetTitle() != name {
			continue
		}
		link := att.GetDownloadLink()
		if link == "" {
			return nil, fmt.Errorf("attachment '%s' of page %d has no download link", name, pageID)
		}
		return downloadAttachment(ctx, httpClient, baseURL, email, apiKey, link)
	}

	return nil, fmt.Errorf("attachment '%s' not found on page %d", name, pageID)
}
