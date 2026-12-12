package cmd

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestRunMovePageAgainstSite(t *testing.T) {
	restore(t, &movePageOpts)
	movePageOpts = movePageOptions{id: 5, parentID: 9}
	site := useFakeSite(t)
	site.handleJSON("PUT /rest/api/content/5/move/append/9", `{"pageId":"5"}`)

	out, err := captureOutput(t, func() error { return runMovePage(nil, nil) })
	if err != nil {
		t.Fatalf("runMovePage() error = %v", err)
	}
	assertContains(t, out, "Page 5 has been moved under page 9")
	if r := site.lastRequestTo("PUT /rest/api/content/5/move/append/9"); r.User != "user@example.com" {
		t.Errorf("basic auth user = %q", r.User)
	}

	site.handleStatus("PUT /rest/api/content/5/move/append/9", http.StatusForbidden, "")
	_, err = captureOutput(t, func() error { return runMovePage(nil, nil) })
	assertErrorContains(t, err, "forbidden")
}

func TestRunCreateAttachmentAgainstSite(t *testing.T) {
	restore(t, &createAttachmentPageID)
	restore(t, &createAttachmentFile)
	restore(t, &createAttachmentComment)
	file := filepath.Join(t.TempDir(), "diagram.png")
	if err := os.WriteFile(file, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	createAttachmentPageID, createAttachmentFile, createAttachmentComment = 123, file, "v2"

	site := useFakeSite(t)
	site.handle("PUT /rest/api/content/123/child/attachment", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm() error = %v", err)
		}
		if r.FormValue("comment") != "v2" || r.FormValue("minorEdit") != "true" {
			t.Errorf("form = %v", r.MultipartForm.Value)
		}
		f, header, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("FormFile() error = %v", err)
		}
		content, _ := io.ReadAll(f)
		if header.Filename != "diagram.png" || string(content) != "PNG" {
			t.Errorf("file = %s %q", header.Filename, content)
		}
		writeJSON(w, `{"results":[{"id":"att9","title":"diagram.png"}]}`)
	})

	out, err := captureOutput(t, func() error { return runCreateAttachment(nil, nil) })
	if err != nil {
		t.Fatalf("runCreateAttachment() error = %v", err)
	}
	assertContains(t, out, "Attachment 'diagram.png' uploaded to page 123 (ID: att9)")
}

func TestRunCreateAttachmentErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		file string
		body string
		code int
		want string
	}{
		{name: "directory", file: t.TempDir(), want: "is a directory"},
		{name: "missing file", file: filepath.Join(t.TempDir(), "missing"), want: "failed to read file"},
		{name: "invalid JSON", file: file, code: http.StatusOK, body: `not json`, want: "failed to parse response"},
		{name: "no result", file: file, code: http.StatusOK, body: `{"results":[]}`, want: "no attachment returned"},
		{name: "upload rejected", file: file, code: http.StatusRequestEntityTooLarge, body: `too big`, want: "status 413"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &createAttachmentPageID)
			restore(t, &createAttachmentFile)
			createAttachmentPageID, createAttachmentFile = 123, tt.file
			site := useFakeSite(t)
			if tt.code != 0 {
				site.handleStatus("PUT /rest/api/content/123/child/attachment", tt.code, tt.body)
			}
			_, err := captureOutput(t, func() error { return runCreateAttachment(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}

// useAttachmentSite serves the attachments of page 123 (a.png with a
// download link, nolink.bin without) and the download of a.png.
func useAttachmentSite(t *testing.T) *fakeSite {
	t.Helper()
	site := useFakeSite(t)
	site.handle("GET /api/v2/pages/123/attachments", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("filename") {
		case "a.png":
			writeJSON(w, `{"results":[{"id":"att1","title":"a.png","downloadLink":"/download/attachments/123/a.png"}],"_links":{}}`)
		case "nolink.bin":
			writeJSON(w, `{"results":[{"id":"att2","title":"nolink.bin"}],"_links":{}}`)
		default:
			writeJSON(w, `{"results":[],"_links":{}}`)
		}
	})
	site.handle("GET /download/attachments/123/a.png", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "PNGDATA")
	})
	return site
}

func TestRunGetAttachmentAgainstSite(t *testing.T) {
	restore(t, &getAttachmentOpts)
	dir := t.TempDir()
	t.Chdir(dir)
	useAttachmentSite(t)

	getAttachmentOpts = getAttachmentOptions{pageID: 123, name: "a.png"}
	out, err := captureOutput(t, func() error { return runGetAttachment(nil, nil) })
	if err != nil {
		t.Fatalf("runGetAttachment() error = %v", err)
	}
	assertContains(t, out, "Attachment 'a.png' of page 123 saved to a.png (7 bytes)")
	if data, _ := os.ReadFile(filepath.Join(dir, "a.png")); string(data) != "PNGDATA" {
		t.Errorf("saved content = %q", data)
	}

	// The existing file is kept without --force.
	_, err = captureOutput(t, func() error { return runGetAttachment(nil, nil) })
	assertErrorContains(t, err, "already exists")

	// --force and --output overwrite another path.
	output := filepath.Join(dir, "out.png")
	if err := os.WriteFile(output, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	getAttachmentOpts = getAttachmentOptions{pageID: 123, name: "a.png", output: output, force: true}
	if _, err := captureOutput(t, func() error { return runGetAttachment(nil, nil) }); err != nil {
		t.Fatalf("runGetAttachment(--force) error = %v", err)
	}
	if data, _ := os.ReadFile(output); string(data) != "PNGDATA" {
		t.Errorf("overwritten content = %q", data)
	}
}

func TestRunGetAttachmentErrors(t *testing.T) {
	tests := []struct {
		name   string
		opts   getAttachmentOptions
		output string
		want   string
	}{
		{name: "not found", opts: getAttachmentOptions{pageID: 123, name: "missing.png"}, want: "attachment 'missing.png' not found on page 123"},
		{name: "no download link", opts: getAttachmentOptions{pageID: 123, name: "nolink.bin"}, want: "has no download link"},
		{name: "output directory missing", opts: getAttachmentOptions{pageID: 123, name: "a.png", force: true}, output: "missing/dir/a.png", want: "failed to write"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &getAttachmentOpts)
			t.Chdir(t.TempDir())
			useAttachmentSite(t)
			getAttachmentOpts = tt.opts
			getAttachmentOpts.output = tt.output
			_, err := captureOutput(t, func() error { return runGetAttachment(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}
