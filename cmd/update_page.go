package cmd

import (
	"bytes"
	"context"
	"fmt"
	stdhtml "html"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/alexhokl/confluence-cli/swagger"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var updatePageID int64
var updatePageMessage string
var updatePageFormat string
var updatePageTitle string

// Formats of the content opened in the editor by "update page".
const (
	updateFormatMarkdown = "md"
	updateFormatStorage  = "storage"
)

var updatePageCmd = &cobra.Command{
	Use:   "page",
	Short: "Update page content",
	Long: `Update a Confluence page by its ID using your default editor.

This command fetches the page content, converts it to GitHub-flavored Markdown,
opens it in your default editor (specified by $EDITOR environment variable),
and upon saving, converts the markdown back to Confluence storage format and
updates the page if changes were made.

With --format storage, the editor gets the page's Confluence storage format
(XHTML) as it is, and the edited content is sent back unchanged. Use it for
edits the markdown conversion cannot express or would alter, such as page
links (ac:link), image sizes, table layouts and macro bodies.

--title renames the page in the same update. To rename a page without
editing its content, use an editor that leaves the file as it is:
EDITOR=true confluence-cli update page -i <id> --title "<new title>".

The editor is determined by the $EDITOR environment variable. If not set,
the command will fail with an error.

Example:
  # Update page with ID 12345
  confluence-cli update page --id 12345

  # Update page with a version message
  confluence-cli update page --id 12345 --message "Fixed typos"

  # Edit the storage format (XHTML) instead of markdown
  confluence-cli update page --id 12345 --format storage

  # Rename the page without changing its content
  EDITOR=true confluence-cli update page --id 12345 --title "New title"`,
	RunE: runUpdatePage,
}

func init() {
	updateCmd.AddCommand(updatePageCmd)
	updatePageCmd.Flags().Int64VarP(&updatePageID, "id", "i", 0, "Page ID (required)")
	updatePageCmd.Flags().StringVarP(&updatePageMessage, "message", "m", "", "Version message for the update")
	updatePageCmd.Flags().StringVarP(&updatePageFormat, "format", "f", updateFormatMarkdown, "Format of the content to edit (md, storage)")
	updatePageCmd.Flags().StringVarP(&updatePageTitle, "title", "t", "", "New title of the page (default: keep the current title)")
	updatePageCmd.MarkFlagRequired("id")
}

func runUpdatePage(_ *cobra.Command, _ []string) error {
	if updatePageID == 0 {
		return fmt.Errorf("page ID is required")
	}

	if updatePageFormat != updateFormatMarkdown && updatePageFormat != updateFormatStorage {
		return fmt.Errorf("invalid format %q: must be %s or %s", updatePageFormat, updateFormatMarkdown, updateFormatStorage)
	}

	// Check for $EDITOR environment variable
	editor := os.Getenv("EDITOR")
	if editor == "" {
		return fmt.Errorf("$EDITOR environment variable is not set")
	}

	ctx := context.Background()
	client := newAPIClient()

	ctx = context.WithValue(ctx, swagger.ContextBasicAuth, swagger.BasicAuth{
		UserName: viper.GetString("email"),
		Password: viper.GetString("api_key"),
	})

	// Fetch the page
	page, _, err := client.PageAPI.GetPageById(ctx, updatePageID).
		BodyFormat(swagger.PRIMARY_BODY_REPRESENTATION_SINGLE_STORAGE).
		Execute()
	if err != nil {
		return fmt.Errorf("failed to get page: %w", err)
	}

	// Extract page metadata
	pageTitle := page.GetTitle()
	pageStatus := page.GetStatus()
	pageVersion := page.GetVersion()
	currentVersionNumber := pageVersion.GetNumber()

	// Extract storage content
	body, ok := page.GetBodyOk()
	if !ok || body == nil {
		return fmt.Errorf("page has no body content")
	}

	if !body.HasStorage() {
		return fmt.Errorf("page storage content not available")
	}

	storageBody := body.GetStorage()
	originalStorage := storageBody.GetValue()

	newStorage, changed, err := editStorage(updatePageFormat, originalStorage, func(content string) (string, error) {
		return openEditor(editor, content)
	})
	if err != nil {
		return err
	}
	newTitle, renamed := resolveTitle(pageTitle, updatePageTitle)
	if !changed && !renamed {
		fmt.Println("No changes detected, page not updated")
		return nil
	}
	if !changed {
		newStorage = originalStorage
	}

	// Prepare update request
	newVersion := int32(currentVersionNumber + 1)
	version := swagger.NewUpdatePageRequestVersion()
	version.SetNumber(newVersion)
	if updatePageMessage != "" {
		version.SetMessage(updatePageMessage)
	}

	bodyWrite := swagger.NewPageBodyWrite()
	bodyWrite.SetRepresentation("storage")
	bodyWrite.SetValue(newStorage)

	updateRequest := swagger.NewUpdatePageRequest(
		strconv.FormatInt(updatePageID, 10),
		string(pageStatus),
		newTitle,
		swagger.PageBodyWriteAsCreatePageRequestBody(bodyWrite),
		*version,
	)

	// Update the page
	_, _, err = client.PageAPI.UpdatePage(ctx, updatePageID).
		UpdatePageRequest(*updateRequest).
		Execute()
	if err != nil {
		return fmt.Errorf("failed to update page: %w", err)
	}

	if renamed {
		fmt.Printf("Page '%s' (ID: %d) renamed to '%s'\n", pageTitle, updatePageID, newTitle)
	}
	fmt.Printf("Page '%s' (ID: %d) updated successfully (version %d)\n", newTitle, updatePageID, newVersion)
	return nil
}

// resolveTitle returns the title to send with the update and whether it
// renames the page. An empty or blank requested title keeps the current one.
func resolveTitle(current, requested string) (string, bool) {
	requested = strings.TrimSpace(requested)
	if requested == "" || requested == current {
		return current, false
	}
	return requested, true
}

// editStorage lets edit change the page content in the given format (md or
// storage) and returns the new storage content and whether it differs from
// originalStorage.
func editStorage(format, originalStorage string, edit func(string) (string, error)) (string, bool, error) {
	if format == updateFormatStorage {
		modified, err := edit(originalStorage)
		if err != nil {
			return "", false, fmt.Errorf("failed to edit content: %w", err)
		}
		return modified, modified != originalStorage, nil
	}

	// Convert storage format to markdown
	originalMarkdown, err := convertStorageToMarkdown(originalStorage)
	if err != nil {
		return "", false, fmt.Errorf("failed to convert page to markdown: %w", err)
	}

	modifiedMarkdown, err := edit(originalMarkdown)
	if err != nil {
		return "", false, fmt.Errorf("failed to edit content: %w", err)
	}

	// Convert markdown back to storage format
	newStorage, err := convertMarkdownToStorage(modifiedMarkdown)
	if err != nil {
		return "", false, fmt.Errorf("failed to convert markdown to storage format: %w", err)
	}

	// Normalise the original storage through the same markdown round-trip so
	// that the comparison is between two values produced by the same pipeline.
	// Comparing raw markdown strings is insufficient: entities such as &amp; and
	// &gt; are decoded to & and > by convertStorageToMarkdown, so the markdown
	// strings can be identical while the resulting storage strings differ (the
	// new pipeline unescapes those entities, the original does not).
	normalizedOriginalStorage, err := convertMarkdownToStorage(originalMarkdown)
	if err != nil {
		return "", false, fmt.Errorf("failed to normalize original storage: %w", err)
	}

	if normalizedOriginalStorage == newStorage {
		return "", false, nil
	}

	return restoreOriginalImages(newStorage, originalStorage), true, nil
}

// openEditor opens the specified editor with the content and returns the modified content.
func openEditor(editor, content string) (string, error) {
	// Create a temporary file
	tmpFile, err := os.CreateTemp("", "confluence-page-*.md")
	if err != nil {
		return "", fmt.Errorf("failed to create temporary file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	// Write content to temporary file
	if _, err := tmpFile.WriteString(content); err != nil {
		tmpFile.Close()
		return "", fmt.Errorf("failed to write to temporary file: %w", err)
	}
	tmpFile.Close()

	// Open editor
	cmd := exec.Command(editor, tmpPath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor exited with error: %w", err)
	}

	// Read modified content
	modifiedContent, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("failed to read modified content: %w", err)
	}

	return string(modifiedContent), nil
}

// htmlCodeBlockPattern matches HTML code blocks produced by goldmark.
// Captures an optional language class and the code content.
// Examples:
//
//	<pre><code class="language-sql">SELECT 1;\n</code></pre>
//	<pre><code>func main() {}\n</code></pre>
var htmlCodeBlockPattern = regexp.MustCompile(`(?s)<pre><code(?:\s+class="language-([^"]+)")?>(.+?)</code></pre>`)

// htmlImagePattern matches XHTML self-closing img tags produced by goldmark.
// Captures the src and alt attribute values.
// Examples:
//
//	<img src="screenshot.png" alt="caption" />
//	<img src="diagram.png" alt="" />
var htmlImagePattern = regexp.MustCompile(`<img\s+src="([^"]+)"\s+alt="([^"]*?)"\s*/>`)

// convertMarkdownToStorage converts GitHub-flavored Markdown to Confluence storage format (XHTML).
func convertMarkdownToStorage(markdown string) (string, error) {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM, // GitHub Flavored Markdown (tables, strikethrough, autolinks, task lists)
		),
		goldmark.WithRendererOptions(
			html.WithXHTML(), // Output XHTML for Confluence compatibility
		),
	)

	var buf bytes.Buffer
	if err := md.Convert([]byte(markdown), &buf); err != nil {
		return "", fmt.Errorf("failed to convert markdown to HTML: %w", err)
	}

	// Convert macro markers back to Confluence macros. Markers in code are
	// left as text, so this runs before code blocks become code macros.
	withMacros, err := convertMarkersToMacros(buf.String())
	if err != nil {
		return "", fmt.Errorf("failed to convert macro markers: %w", err)
	}

	// Post-process: convert <pre><code> blocks to Confluence code macros so that
	// code is rendered with syntax highlighting in Confluence instead of as plain
	// preformatted text.
	result := postprocessStorageContent(withMacros)

	return result, nil
}

// postprocessStorageContent converts standard HTML elements to their Confluence
// storage format equivalents:
//   - <pre><code> blocks → ac:structured-macro code blocks
//   - <img> tags → ac:image blocks with ri:attachment
//   - &gt; and &amp; HTML entities in text → literal > and & characters
//
// Code block content is HTML-unescaped when it is wrapped in CDATA, because
// CDATA is raw text and Confluence would otherwise show entities such as &lt;
// and &gt; literally (e.g. arrows in an ASCII diagram).
func postprocessStorageContent(content string) string {
	// Convert <pre><code> blocks to Confluence code macros.
	// This must happen first so that code content is wrapped in CDATA before
	// we unescape &gt; entities, preventing double-processing of code blocks.
	content = htmlCodeBlockPattern.ReplaceAllStringFunc(content, func(match string) string {
		submatches := htmlCodeBlockPattern.FindStringSubmatch(match)
		if len(submatches) < 3 {
			return match
		}
		lang := submatches[1]
		code := stdhtml.UnescapeString(submatches[2])

		if lang != "" {
			return fmt.Sprintf(
				`<ac:structured-macro ac:name="code"><ac:parameter ac:name="language">%s</ac:parameter><ac:plain-text-body><![CDATA[%s]]></ac:plain-text-body></ac:structured-macro>`,
				lang, code,
			)
		}
		return fmt.Sprintf(
			`<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[%s]]></ac:plain-text-body></ac:structured-macro>`,
			code,
		)
	})

	// Convert <img> tags to Confluence ac:image blocks with ri:attachment.
	// If alt is empty or equal to the filename (the default set during preprocessing),
	// omit ac:alt so Confluence treats it as having no caption.
	content = htmlImagePattern.ReplaceAllStringFunc(content, func(match string) string {
		submatches := htmlImagePattern.FindStringSubmatch(match)
		if len(submatches) < 3 {
			return match
		}
		src := submatches[1]
		alt := submatches[2]

		if alt != "" && alt != src {
			return fmt.Sprintf(
				`<ac:image ac:alt="%s"><ri:attachment ri:filename="%s"/></ac:image>`,
				alt, src,
			)
		}
		return fmt.Sprintf(
			`<ac:image><ri:attachment ri:filename="%s"/></ac:image>`,
			src,
		)
	})

	// Unescape &gt; and &amp; HTML entities back to their literal characters in
	// text content, but leave content inside CDATA sections untouched.
	// Goldmark escapes literal ">" and "&" to "&gt;" / "&amp;" when rendering to
	// HTML, but Confluence storage format (XHTML) renders those entities as the
	// literal strings "&gt;" / "&amp;" on the page.
	content = unescapeEntitiesOutsideCDATA(content)

	return content
}

// storageImagePattern matches a complete Confluence ac:image element, including
// attributes and child elements (such as ac:adf-mark) that markdown cannot represent.
var storageImagePattern = regexp.MustCompile(`(?s)<ac:image[^>]*>.*?</ac:image>`)

// restoreOriginalImages replaces each ac:image generated from markdown with the
// original page's ac:image markup when the markdown left that image unchanged.
// The markdown round-trip keeps only the filename and alt text, so without this
// an update drops width, alignment, layout and borders. Confluence then renders
// an image at its original size, which for some SVGs is 1x1 pixels.
// Images whose filename or alt text was edited keep the generated markup.
func restoreOriginalImages(newStorage, originalStorage string) string {
	originalsByGenerated := make(map[string][]string)
	for _, original := range storageImagePattern.FindAllString(originalStorage, -1) {
		generated := postprocessStorageContent(preprocessConfluenceContent(original))
		originalsByGenerated[generated] = append(originalsByGenerated[generated], original)
	}

	return storageImagePattern.ReplaceAllStringFunc(newStorage, func(generated string) string {
		originals := originalsByGenerated[generated]
		if len(originals) == 0 {
			return generated
		}
		originalsByGenerated[generated] = originals[1:]
		return originals[0]
	})
}

// cdataPattern matches CDATA sections used in Confluence storage format.
var cdataPattern = regexp.MustCompile(`(?s)<!\[CDATA\[.*?\]\]>`)

// unescapeEntitiesOutsideCDATA replaces &gt; → > and &amp; → & everywhere in s
// except inside <![CDATA[...]]> sections, whose content is already raw text.
func unescapeEntitiesOutsideCDATA(s string) string {
	// Find all CDATA sections and build the result by processing the gaps
	// between them (where entity unescaping is safe) while copying CDATA
	// sections verbatim.
	var b strings.Builder
	last := 0
	for _, loc := range cdataPattern.FindAllStringIndex(s, -1) {
		// Unescape the segment before this CDATA section.
		segment := s[last:loc[0]]
		segment = strings.ReplaceAll(segment, "&gt;", ">")
		segment = strings.ReplaceAll(segment, "&amp;", "&")
		b.WriteString(segment)
		// Copy the CDATA section verbatim.
		b.WriteString(s[loc[0]:loc[1]])
		last = loc[1]
	}
	// Unescape any trailing segment after the last CDATA section.
	tail := s[last:]
	tail = strings.ReplaceAll(tail, "&gt;", ">")
	tail = strings.ReplaceAll(tail, "&amp;", "&")
	b.WriteString(tail)
	return b.String()
}
