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
`update page` replaces a page's content. As an agent, always pass the new content with `--content-file <path>` (or `--content-file -` for standard input); this skips the interactive editor, which only runs for a human at a terminal. The content is Markdown by default and storage format (Confluence XHTML) with `--format storage`; it replaces the whole page body.

**Example Agent Workflow for Updating a Page:**
```bash
# 1. Start from the current content
confluence-cli get page -i <page-id> --format md --no-images > page.md

# 2. Edit page.md, then send it back
confluence-cli update page --id <page-id> --content-file page.md -m "<message>"
```

### Renaming a page
`--title` renames the page, together with `--content-file` or, to rename only, with `--no-edit`:
```bash
confluence-cli update page --id <page-id> --title "<new title>" --no-edit -m "<message>"
```

### Editing the storage format
`update page --format storage` takes the page's storage format (Confluence XHTML) instead of markdown, and sends it unchanged. Prefer it when:
- the page holds page links (`<ac:link><ri:page .../></ac:link>`), image sizes, table layouts or anything else the markdown conversion would alter;
- the edit is a precise insertion or replacement in a long page.

Back up the storage first and edit a copy, e.g. with a Python script that asserts each anchor occurs once and replaces it:
```bash
confluence-cli get page -i <page-id> --format storage > backup.xml
cp backup.xml page.xml   # edit page.xml
confluence-cli update page --id <page-id> --format storage --content-file page.xml -m "<message>"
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
