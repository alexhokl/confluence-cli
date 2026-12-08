---
name: confluence-cli
description: Use when the user asks to manage, read, create, update, or list Confluence pages and spaces, or to upload attachments or images to a page, directly from the terminal.
---

# confluence-cli Skill

This skill provides `opencode` with the ability to interact with Atlassian Confluence Cloud via the local `confluence-cli` application.

## Plan / Ask Mode (Read-Only)

Before executing any command, check whether a `<system-reminder>` block containing `Plan mode ACTIVE` is present in your current context. If it is, you are in **read-only mode** and MUST NOT execute any command that creates, updates, or deletes data.

**Forbidden in read-only mode:**
- `confluence-cli create page`
- `confluence-cli create attachment`
- `confluence-cli update page` (either format)
- `confluence-cli move page`
- `confluence-cli delete page` / `confluence-cli delete space`
- Any command that writes or modifies content in Confluence

**Allowed in read-only mode:**
- `confluence-cli get page` / `confluence-cli list pages`
- `confluence-cli list spaces` / `confluence-cli search`
- `confluence-cli list attachments` / `confluence-cli get attachment` (writes only a local file)
- Any read-only fetch or inspection command

If the user requests a mutating operation while in read-only mode, respond:
> "I am currently in plan/read-only mode. I can describe what this operation would do, but I will not execute it until plan mode ends."

## Prerequisites
1. The `confluence-cli` binary must be compiled and available in the system's `PATH`. If not compiled, it can be built from source in the repository using `task install` or `go build -o confluence-cli .`.
2. A configuration file must exist at `~/.config/confluence-cli/config.yaml` containing:
   ```yaml
   email: user@domain.com
   api_key: your_confluence_api_token
   organization: your_confluence_domain
   ```
   *(Note: The organization is the subdomain of your Atlassian URL, e.g., for `https://my-org.atlassian.net`, use `my-org`). Alternatively, configuration can be provided via environment variables (`CONFLUENCE_CLI_EMAIL`, `CONFLUENCE_CLI_API_KEY`, `CONFLUENCE_CLI_ORGANIZATION`).*

## How to use this skill
When the user asks to manage or fetch Confluence items, follow these steps:
1. Verify `confluence-cli` is accessible by running `confluence-cli --help`.
2. Formulate the appropriate command based on the user's intent using the examples below.
3. Execute the command using the `bash` tool.

## Key Commands & Workflows

### 1. Fetching Information
To get a single page's content:
```bash
confluence-cli get page -i <page-id> [--format <storage|atlas_doc_format|view|md>] [--no-images] [--view]
```

To list pages (supports filtering by space, status, and title):
```bash
confluence-cli list pages --space-key <KEY> --status <current|archived|trashed> --title "<partial title>"
```

To list spaces:
```bash
confluence-cli list spaces --limit <limit> --type <global|personal> --status <current|archived>
```

To get the page tree of a space:
```bash
confluence-cli get tree --space-key <KEY> [--title "<partial title>"] [--parent-id <page-or-folder-id>]
```
Folders that hold pages appear as `[folder] <title> (ID: <id>)` with their pages nested under them; count pages with the lines that do not contain `[folder]`.

To list the attachments of a page (ID, file name, media type, size):
```bash
confluence-cli list attachments -i <page-id>
```

To download an attachment by its file name (saved as `./<name>` unless `-o` is given; an existing file is kept unless `--force`):
```bash
confluence-cli get attachment --page-id <page-id> --name <file> [-o <path>] [--force]
```
To copy an image from one page to another, download it with `get attachment`, then upload it with `create attachment` (section 4).

### 2. Creating Resources
To create a new page, use the `create page` command. 
**Note:** This command only creates an *empty* published page. To add content, you must immediately follow up with an `update page` command (see below).
```bash
confluence-cli create page -t "<page title>" --space-key <KEY>
```
*Optional flags:* `--space-id <id>`, `--parent-id <id>` (to create as a child page).

### 3. Updating Resources (IMPORTANT NON-INTERACTIVE WORKFLOW)
The `update page` command works by converting Confluence storage format to Markdown, opening it in a text editor (via the `$EDITOR` environment variable), and converting it back upon save. 

Because `opencode` is non-interactive, **you cannot use interactive editors like `vim` or `nano`**. Instead, you must mock the `$EDITOR` using a bash script that overwrites the provided file path with your new Markdown content.

**Example Agent Workflow for Updating a Page:**
```bash
# 1. Write the new markdown content to a file
cat << 'EOF' > new_content.md
# Updated Page Title
Here is the new content formatted in **Markdown**.
EOF

# 2. Create a mock editor script that dumps the new content into the file path passed by the CLI
cat << 'EOF' > mock_editor.sh
#!/bin/bash
cat new_content.md > "$1"
EOF
chmod +x mock_editor.sh

# 3. Run the update command using the mock editor
EDITOR=./mock_editor.sh confluence-cli update page --id <page-id> -m "Updated via opencode"
```

### Renaming a page
`--title` renames the page in the same update as a content edit. To rename only, use an editor that leaves the file as it is:
```bash
EDITOR=true confluence-cli update page --id <page-id> --title "<new title>" -m "<message>"
```

### Editing the storage format
`update page --format storage` opens the page's storage format (Confluence XHTML) instead of markdown, and sends the edited content back unchanged. Prefer it when:
- the page holds page links (`<ac:link><ri:page .../></ac:link>`), image sizes, table layouts or anything else the markdown conversion would alter;
- the edit is a precise insertion or replacement in a long page.

Back up the storage first (`get page -i <id> --format storage > backup.xml`). The mock `$EDITOR` can be a script that edits the file in place, e.g. a Python script that asserts each anchor occurs once and replaces it:
```bash
EDITOR=./edit_storage.sh confluence-cli update page --id <page-id> --format storage -m "<message>"
```
A page link to another page in the same space is `<ac:link><ri:page ri:content-title="<exact title>" /></ac:link>`; an attached image is `<ac:image><ri:attachment ri:filename="<file>" /></ac:image>`.

### Macros in Markdown
`get page --format md` and `update page` write Confluence macros other than code blocks (status, jira, expand, info, toc, ...) as markers, and `update page` turns them back into macros:
```markdown
Owner: {{status:title=IM|colour=Purple}}  See {{jira:server=System Jira|serverId=<id>|key=GSC-123}}

{{expand:@data-layout=wide|title=More details}}

Markdown content of the macro body.

{{/expand}}
```
- Keep every marker you do not change exactly as it is, including `serverId` and `@` attributes.
- A macro with a body starts and ends with a marker in a paragraph of its own (blank lines around it); the end marker is `{{/name}}`.
- Parameters are `name=value` separated by `|`; `%`, `|`, `{`, `}` and `=` in a value are written as `%25`, `%7C`, `%7B`, `%7D` and `%3D`.
- Markers inside code spans or code blocks stay as text.

### 4. Attaching Images
To show an image (e.g. a `.png` diagram) on a page, upload it as an attachment first, then reference it by file name in the page markdown:
```bash
# 1. Upload; the file name becomes the attachment name
confluence-cli create attachment --page-id <page-id> --file diagram.png [--comment "<version comment>"]

# 2. Add ![alt text](diagram.png) to the markdown via the update page workflow above
```
- Upload before referencing it; a reference to a missing attachment renders as a broken image.
- Uploading a file with the same name as an existing attachment creates a new version of it, so the page shows the new image without a markdown change.

### 5. Moving a Page
To make a page the last child of another page (its child pages move with it):
```bash
confluence-cli move page -i <page-id> --parent-id <new-parent-id>
```

### 6. Deleting Resources
To delete a page (moves it to the space's trash, where it can be restored; child pages move up to the deleted page's parent):
```bash
confluence-cli delete page -i <page-id>
```

To permanently delete (purge) a page that is already in the trash (requires admin privileges for the space):
```bash
confluence-cli delete page -i <page-id> --purge
```

To permanently delete a space (requires admin privileges for the space):
```bash
confluence-cli delete space -k <space-key>
```
