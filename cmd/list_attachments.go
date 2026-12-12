package cmd

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/alexhokl/confluence-cli/swagger"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var listAttachmentsPageID int64

var listAttachmentsCmd = &cobra.Command{
	Use:   "attachments",
	Short: "List attachments of a page",
	Long: `List the attachments of a Confluence page: ID, file name, media type and
size in bytes.

Examples:
  # List attachments of page with ID 12345
  confluence-cli list attachments -i 12345`,
	RunE: runListAttachments,
}

func init() {
	listCmd.AddCommand(listAttachmentsCmd)
	listAttachmentsCmd.Flags().Int64VarP(&listAttachmentsPageID, "page-id", "i", 0, "Page ID (required)")
	_ = listAttachmentsCmd.MarkFlagRequired("page-id")
}

func runListAttachments(_ *cobra.Command, _ []string) error {
	if listAttachmentsPageID == 0 {
		return fmt.Errorf("page ID is required")
	}

	ctx := context.WithValue(context.Background(), swagger.ContextBasicAuth, swagger.BasicAuth{
		UserName: viper.GetString("email"),
		Password: viper.GetString("api_key"),
	})

	attachments, err := listPageAttachments(ctx, newAPIClient(), listAttachmentsPageID, "")
	if err != nil {
		return err
	}

	if len(attachments) == 0 {
		fmt.Printf("Page %d has no attachments\n", listAttachmentsPageID)
		return nil
	}

	printAttachments(attachments)
	return nil
}

// listPageAttachments returns all attachments of a page, following
// pagination. A non-empty filename limits the result to attachments with
// that file name.
func listPageAttachments(ctx context.Context, client *swagger.APIClient, pageID int64, filename string) ([]swagger.AttachmentBulk, error) {
	var attachments []swagger.AttachmentBulk
	var cursor string

	for {
		req := client.AttachmentAPI.GetPageAttachments(ctx, pageID).Limit(250)
		if filename != "" {
			req = req.Filename(filename)
		}
		if cursor != "" {
			req = req.Cursor(cursor)
		}

		result, _, err := req.Execute()
		if err != nil {
			return nil, fmt.Errorf("failed to list attachments of page %d: %w", pageID, err)
		}
		attachments = append(attachments, result.GetResults()...)

		links, ok := result.GetLinksOk()
		if !ok || !links.HasNext() {
			return attachments, nil
		}
		cursor, err = extractCursor(links.GetNext())
		if err != nil {
			return nil, fmt.Errorf("failed to parse pagination cursor: %w", err)
		}
		if cursor == "" {
			return attachments, nil
		}
	}
}

func printAttachments(attachments []swagger.AttachmentBulk) {
	color.NoColor = noColor

	yellow := color.New(color.FgYellow).SprintFunc()
	cyan := color.New(color.FgCyan).SprintFunc()

	tw := newTableWriter(os.Stdout, 0, 2)
	tw.row(yellow("ID"), yellow("TITLE"), yellow("MEDIA TYPE"), yellow("SIZE"))
	for _, att := range attachments {
		tw.row(
			cyan(att.GetId()),
			att.GetTitle(),
			att.GetMediaType(),
			strconv.FormatInt(att.GetFileSize(), 10),
		)
	}
	tw.flush()
}
