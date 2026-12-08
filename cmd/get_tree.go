package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"

	"github.com/alexhokl/confluence-cli/swagger"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var getTreeSpaceID int64
var getTreeSpaceKey string
var getTreeTitle string
var getTreeParentID string

var getTreeCmd = &cobra.Command{
	Use:   "tree",
	Short: "Show page tree of a space",
	Long: `Display a hierarchical tree view of all pages in a Confluence space.

The tree shows the parent-child relationships between pages, with indentation
indicating the nesting level. Folders that contain pages are shown as
"[folder] <title>", with their pages nested under them.

If --parent-id is specified, only the subtree starting from that page (or folder)
will be shown.

If --title is specified, only branches containing pages with matching titles
(partial match, case-insensitive) will be shown. This includes the matching
pages, their ancestors (path to root), and their descendants.

Examples:
  # Show page tree by space ID
  confluence-cli get tree --space-id 12345

  # Show page tree by space key
  confluence-cli get tree --space-key MYSPACE

  # Show subtree starting from a specific page
  confluence-cli get tree --space-key MYSPACE --parent-id 67890

  # Show only branches with pages matching "guide" in the title
  confluence-cli get tree --space-key MYSPACE --title guide`,
	RunE: runGetTree,
}

func init() {
	getCmd.AddCommand(getTreeCmd)
	getTreeCmd.Flags().Int64Var(&getTreeSpaceID, "space-id", 0, "Space ID")
	getTreeCmd.Flags().StringVarP(&getTreeSpaceKey, "space-key", "s", "", "Space key (e.g., MYSPACE)")
	getTreeCmd.Flags().StringVarP(&getTreeTitle, "title", "t", "", "Filter by page title (partial match, case-insensitive)")
	getTreeCmd.Flags().StringVarP(&getTreeParentID, "parent-id", "p", "", "Show subtree starting from this page or folder ID")
}

func runGetTree(_ *cobra.Command, _ []string) error {
	if getTreeSpaceID == 0 && getTreeSpaceKey == "" {
		return fmt.Errorf("either --space-id or --space-key must be specified")
	}

	if getTreeSpaceID != 0 && getTreeSpaceKey != "" {
		return fmt.Errorf("only one of --space-id or --space-key should be specified, not both")
	}

	ctx := context.Background()
	client := newAPIClient()

	ctx = context.WithValue(ctx, swagger.ContextBasicAuth, swagger.BasicAuth{
		UserName: viper.GetString("email"),
		Password: viper.GetString("api_key"),
	})

	// Resolve space ID from space key if needed
	spaceID := getTreeSpaceID
	if getTreeSpaceKey != "" {
		resolvedID, err := getSpaceIDByKey(ctx, client, getTreeSpaceKey)
		if err != nil {
			return err
		}
		spaceID = resolvedID
	}

	// Fetch all pages in the space
	pages, err := fetchAllPagesInSpace(ctx, client, spaceID)
	if err != nil {
		return err
	}

	// Folders are not returned with the pages, so fetch the ones pages sit in
	folders, err := fetchParentFolders(ctx, client, pages)
	if err != nil {
		return err
	}

	// Build and print the tree
	printPageTree(pages, folders, getTreeTitle, getTreeParentID)
	return nil
}

// fetchAllPagesInSpace retrieves all pages in a space with pagination.
func fetchAllPagesInSpace(ctx context.Context, client *swagger.APIClient, spaceID int64) ([]swagger.PageBulk, error) {
	var allPages []swagger.PageBulk
	var cursor string
	limit := int32(100) // Use larger limit for efficiency

	for {
		req := client.PageAPI.GetPagesInSpace(ctx, spaceID).
			Limit(limit).
			Status([]string{"current"}) // Only get current (published) pages

		if cursor != "" {
			req = req.Cursor(cursor)
		}

		result, _, err := req.Execute()
		if err != nil {
			return nil, fmt.Errorf("failed to fetch pages: %w", err)
		}

		allPages = append(allPages, result.GetResults()...)

		// Check if there are more pages
		links, hasLinks := result.GetLinksOk()
		if !hasLinks || !links.HasNext() {
			break
		}

		// Extract cursor from the next URL
		nextURL := links.GetNext()
		cursor, err = extractCursor(nextURL)
		if err != nil {
			return nil, fmt.Errorf("failed to parse pagination cursor: %w", err)
		}
	}

	return allPages, nil
}

// folderInfo holds the fields of a folder needed to place it in the tree.
// It is decoded from the response body instead of swagger.CreateFolder200Response
// because the API returns createdAt as a number, which the generated model
// (expecting a date-time string) fails to decode.
type folderInfo struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	ParentID   string `json:"parentId"`
	ParentType string `json:"parentType"`
}

// fetchParentFolders retrieves the folders that hold the given pages, including
// folders nested in other folders. The API has no endpoint listing the folders of
// a space, so folders are looked up one by one from the parent IDs of the pages.
func fetchParentFolders(ctx context.Context, client *swagger.APIClient, pages []swagger.PageBulk) ([]folderInfo, error) {
	known := make(map[string]bool)
	for _, page := range pages {
		known[page.GetId()] = true
	}

	// Queue the folder parents that are not already known
	var queue []string
	enqueue := func(parentID string, parentType string) {
		if parentID == "" || parentType != string(swagger.PARENT_CONTENT_TYPE_FOLDER) || known[parentID] {
			return
		}
		known[parentID] = true
		queue = append(queue, parentID)
	}
	for _, page := range pages {
		enqueue(page.GetParentId(), string(page.GetParentType()))
	}

	var folders []folderInfo
	for len(queue) > 0 {
		folderID := queue[0]
		queue = queue[1:]

		id, err := strconv.ParseInt(folderID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid folder ID %q: %w", folderID, err)
		}
		folder, err := fetchFolder(ctx, client, id)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch folder %s: %w", folderID, err)
		}
		folders = append(folders, folder)
		enqueue(folder.ParentID, folder.ParentType)
	}

	return folders, nil
}

// fetchFolder retrieves a folder by ID. A decode error of the generated model is
// ignored when the request succeeded, as the fields are read from the body.
func fetchFolder(ctx context.Context, client *swagger.APIClient, id int64) (folderInfo, error) {
	_, httpResp, err := client.FolderAPI.GetFolderById(ctx, id).Execute()
	if httpResp == nil || httpResp.StatusCode >= 300 {
		return folderInfo{}, err
	}
	body, readErr := io.ReadAll(httpResp.Body)
	if readErr != nil {
		return folderInfo{}, fmt.Errorf("failed to read response: %w", readErr)
	}
	var folder folderInfo
	if jsonErr := json.Unmarshal(body, &folder); jsonErr != nil {
		return folderInfo{}, fmt.Errorf("failed to decode folder: %w", jsonErr)
	}
	return folder, nil
}

// pageNode represents a node in the page tree.
type pageNode struct {
	id       string
	title    string
	folder   bool // the node is a folder, not a page
	children []*pageNode
	matched  bool // indicates if this node or any descendant matches the filter
}

// treeItem is a page or folder with its parent, used to build the tree.
type treeItem struct {
	id       string
	title    string
	parentID string
	folder   bool
}

// printPageTree builds a tree structure from pages and the folders holding them,
// and prints it.
// If parentID is non-empty, only the subtree starting from that page or folder is shown.
// If titleFilter is non-empty, only branches containing matching pages are shown.
func printPageTree(pages []swagger.PageBulk, folders []folderInfo, titleFilter string, parentID string) {
	color.NoColor = noColor

	if len(pages) == 0 {
		fmt.Println("No pages found in this space")
		return
	}

	items := make([]treeItem, 0, len(pages)+len(folders))
	for _, page := range pages {
		items = append(items, treeItem{id: page.GetId(), title: page.GetTitle(), parentID: page.GetParentId()})
	}
	for _, folder := range folders {
		items = append(items, treeItem{id: folder.ID, title: folder.Title, parentID: folder.ParentID, folder: true})
	}

	// Create nodes for each page and folder
	nodeMap := make(map[string]*pageNode)
	for _, item := range items {
		nodeMap[item.id] = &pageNode{
			id:       item.id,
			title:    item.title,
			folder:   item.folder,
			children: make([]*pageNode, 0),
			matched:  false,
		}
	}

	// Build tree structure by linking children to parents
	var rootNodes []*pageNode
	for _, item := range items {
		node := nodeMap[item.id]
		pageParentID := item.parentID

		if pageParentID == "" {
			// No parent - this is a root node
			rootNodes = append(rootNodes, node)
		} else if parentNode, exists := nodeMap[pageParentID]; exists {
			// Parent exists in our page set
			parentNode.children = append(parentNode.children, node)
		} else {
			// Parent doesn't exist in our set (might be in different space or deleted)
			// Treat as root node
			rootNodes = append(rootNodes, node)
		}
	}

	// Sort root nodes and all children alphabetically by title
	sortNodes(rootNodes)

	// If parent ID is specified, find that node and use it as the root
	if parentID != "" {
		parentNode, exists := nodeMap[parentID]
		if !exists {
			fmt.Printf("Page or folder with ID '%s' not found in this space\n", parentID)
			return
		}
		// Use the parent node as the single root
		rootNodes = []*pageNode{parentNode}
	}

	// If title filter is specified, mark matching nodes and filter the tree
	if titleFilter != "" {
		// Mark nodes that match the filter (and their descendants)
		for _, root := range rootNodes {
			markMatchingNodes(root, titleFilter)
		}

		// Filter to only include branches with matches
		rootNodes = filterMatchedBranches(rootNodes)

		if len(rootNodes) == 0 {
			fmt.Printf("No pages found matching '%s'\n", titleFilter)
			return
		}
	}

	// Create color functions for tree output
	yellow := color.New(color.FgYellow).SprintFunc()
	cyan := color.New(color.FgCyan).SprintFunc()

	// Print the tree
	for i, root := range rootNodes {
		isLast := i == len(rootNodes)-1
		printNode(root, "", isLast, yellow, cyan)
	}
}

// markMatchingNodes marks nodes that match the title filter or have matching descendants.
// When a node matches, all its descendants are also marked.
// Returns true if this node or any descendant matches.
func markMatchingNodes(node *pageNode, titleFilter string) bool {
	// Check if this node's title matches
	nodeMatches := containsIgnoreCase(node.title, titleFilter)

	// If this node matches, mark all descendants
	if nodeMatches {
		markAllDescendants(node)
		return true
	}

	// Check if any children match (recursively)
	childMatches := false
	for _, child := range node.children {
		if markMatchingNodes(child, titleFilter) {
			childMatches = true
		}
	}

	// Mark this node if it has matching descendants
	node.matched = childMatches
	return node.matched
}

// markAllDescendants marks a node and all its descendants as matched.
func markAllDescendants(node *pageNode) {
	node.matched = true
	for _, child := range node.children {
		markAllDescendants(child)
	}
}

// filterMatchedBranches returns only nodes that are marked as matched.
// It also recursively filters children.
func filterMatchedBranches(nodes []*pageNode) []*pageNode {
	var result []*pageNode
	for _, node := range nodes {
		if node.matched {
			// Create a copy with filtered children
			filteredNode := &pageNode{
				id:       node.id,
				title:    node.title,
				folder:   node.folder,
				children: filterMatchedBranches(node.children),
				matched:  node.matched,
			}
			result = append(result, filteredNode)
		}
	}
	return result
}

// sortNodes sorts a slice of nodes alphabetically by title, and recursively sorts children.
func sortNodes(nodes []*pageNode) {
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].title < nodes[j].title
	})
	for _, node := range nodes {
		sortNodes(node.children)
	}
}

// printNode prints a single node and its children with proper tree formatting.
func printNode(node *pageNode, prefix string, isLast bool, yellow func(a ...interface{}) string, cyan func(a ...interface{}) string) {
	// Choose the appropriate connector
	connector := "├── "
	if isLast {
		connector = "└── "
	}

	// Print this node with colored ID; folders are marked so they are not taken for pages
	title := node.title
	if node.folder {
		title = cyan("[folder]") + " " + title
	}
	fmt.Printf("%s%s%s %s\n", cyan(prefix), cyan(connector), title, yellow("(ID: "+node.id+")"))

	// Determine the prefix for children
	childPrefix := prefix
	if isLast {
		childPrefix += "    "
	} else {
		childPrefix += "│   "
	}

	// Print children
	for i, child := range node.children {
		childIsLast := i == len(node.children)-1
		printNode(child, childPrefix, childIsLast, yellow, cyan)
	}
}
