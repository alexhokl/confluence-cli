package cmd

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
)

// noKittyTerminal makes supportsKittyGraphics return false for the test.
func noKittyTerminal(t *testing.T) {
	t.Helper()
	t.Setenv("TERM_PROGRAM", "Apple_Terminal")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("KITTY_WINDOW_ID", "")
}

const pageJSON = `{"id":"123","title":"Design","spaceId":"100",
	"body":{"storage":{"representation":"storage","value":"<h1>Design</h1><p>Hello <strong>world</strong></p><p><ac:image><ri:attachment ri:filename=\"a.png\" /></ac:image></p>"},
	        "view":{"representation":"view","value":"<p>rendered</p>"}},
	"_links":{"base":"https://site.example/wiki"}}`

func TestRunGetPage(t *testing.T) {
	tests := []struct {
		name       string
		format     string
		wantFormat string
		want       []string
	}{
		{name: "storage", format: "storage", wantFormat: "storage", want: []string{"<h1>Design</h1>"}},
		{name: "view", format: "view", wantFormat: "view", want: []string{"<p>rendered</p>"}},
		{name: "markdown", format: "md", wantFormat: "storage", want: []string{"# Design", "Hello **world**", "![a.png](a.png)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			noKittyTerminal(t)
			restore(t, &getPageOpts)
			getPageOpts = getPageOptions{id: 123, format: tt.format}
			site := useFakeSite(t)
			site.handle("GET /api/v2/pages/123", func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("body-format"); got != tt.wantFormat {
					t.Errorf("body-format = %q, want %q", got, tt.wantFormat)
				}
				writeJSON(w, pageJSON)
			})

			out, err := captureOutput(t, func() error { return runGetPage(nil, nil) })
			if err != nil {
				t.Fatalf("runGetPage() error = %v", err)
			}
			assertContains(t, out, tt.want...)
		})
	}
}

func TestRunGetPageErrors(t *testing.T) {
	tests := []struct {
		name  string
		opts  getPageOptions
		setup func(*fakeSite)
		want  string
	}{
		{name: "no ID", opts: getPageOptions{format: "storage"}, want: "page ID is required"},
		{name: "invalid format", opts: getPageOptions{id: 123, format: "pdf"}, want: "invalid format 'pdf'"},
		{name: "API error", opts: getPageOptions{id: 123, format: "storage"}, setup: func(s *fakeSite) {
			s.handleError("GET /api/v2/pages/123")
		}, want: "failed to get page"},
		{name: "format not available", opts: getPageOptions{id: 123, format: "atlas_doc_format"}, setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/pages/123", pageJSON)
		}, want: "content not available in 'atlas_doc_format' format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			noKittyTerminal(t)
			restore(t, &getPageOpts)
			getPageOpts = tt.opts
			site := useFakeSite(t)
			if tt.setup != nil {
				tt.setup(site)
			}
			_, err := captureOutput(t, func() error { return runGetPage(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}

// useOpenURL replaces openURL with a function recording the URL, returning
// err, for the duration of the test.
func useOpenURL(t *testing.T, err error) *string {
	t.Helper()
	var opened string
	original := openURL
	openURL = func(url string) error {
		opened = url
		return err
	}
	t.Cleanup(func() { openURL = original })
	return &opened
}

func TestRunGetPageView(t *testing.T) {
	tests := []struct {
		name string
		page string
		want string
	}{
		{name: "base link of the page", page: pageJSON, want: "https://site.example/wiki/spaces/ENG/pages/123"},
		{name: "configured site", page: `{"id":"123","spaceId":"100"}`, want: "/spaces/ENG/pages/123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &getPageOpts)
			getPageOpts = getPageOptions{id: 123, format: "storage", view: true}
			opened := useOpenURL(t, nil)
			site := useFakeSite(t)
			site.handleJSON("GET /api/v2/pages/123", tt.page)
			site.handleJSON("GET /api/v2/spaces/100", `{"id":"100","key":"ENG"}`)

			if _, err := captureOutput(t, func() error { return runGetPage(nil, nil) }); err != nil {
				t.Fatalf("runGetPage(--view) error = %v", err)
			}
			if !strings.HasSuffix(*opened, tt.want) {
				t.Errorf("opened %q, want it to end with %q", *opened, tt.want)
			}
			if tt.name == "configured site" && !strings.HasPrefix(*opened, siteURL) {
				t.Errorf("opened %q, want it to start with the site URL %q", *opened, siteURL)
			}
		})
	}
}

func TestRunGetPageViewErrors(t *testing.T) {
	tests := []struct {
		name    string
		page    string
		setup   func(*fakeSite)
		openErr error
		want    string
	}{
		{name: "invalid space ID", page: `{"id":"123","spaceId":"abc"}`, want: "invalid space ID"},
		{name: "space lookup fails", page: `{"id":"123","spaceId":"100"}`, setup: func(s *fakeSite) {
			s.handleError("GET /api/v2/spaces/100")
		}, want: "failed to get space"},
		{name: "browser fails", page: `{"id":"123","spaceId":"100"}`, setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/spaces/100", `{"id":"100","key":"ENG"}`)
		}, openErr: errors.New("no browser"), want: "no browser"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &getPageOpts)
			getPageOpts = getPageOptions{id: 123, format: "storage", view: true}
			useOpenURL(t, tt.openErr)
			site := useFakeSite(t)
			site.handleJSON("GET /api/v2/pages/123", tt.page)
			if tt.setup != nil {
				tt.setup(site)
			}
			_, err := captureOutput(t, func() error { return runGetPage(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}

// testImage returns a 2x1 image encoded in the given format.
func testImage(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 2, 1), []color.Color{color.Black, color.White})
	img.SetColorIndex(1, 0, 1)
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatalf("encode %s: %v", format, err)
	}
	return buf.Bytes()
}

// kittyPayload returns the concatenated base64 payloads of the Kitty
// graphics escape sequences in out, and the control data of each sequence.
func kittyPayload(t *testing.T, out string) ([]byte, []string) {
	t.Helper()
	var payload strings.Builder
	var controls []string
	for _, seq := range strings.Split(out, "\x1b_G")[1:] {
		seq = strings.SplitN(seq, "\x1b\\", 2)[0]
		control, data, ok := strings.Cut(seq, ";")
		if !ok {
			t.Fatalf("escape sequence without payload: %q", seq)
		}
		controls = append(controls, control)
		payload.WriteString(data)
	}
	decoded, err := base64.StdEncoding.DecodeString(payload.String())
	if err != nil {
		t.Fatalf("payload is not base64: %v", err)
	}
	return decoded, controls
}

func TestDisplayImageKittySendsPNG(t *testing.T) {
	for _, format := range []string{"png", "jpeg", "gif"} {
		t.Run(format, func(t *testing.T) {
			out, err := captureOutput(t, func() error { return displayImageKitty(testImage(t, format)) })
			if err != nil {
				t.Fatalf("displayImageKitty() error = %v", err)
			}
			data, controls := kittyPayload(t, out)
			if len(controls) != 1 || controls[0] != "a=T,f=100,m=0" {
				t.Errorf("controls = %v, want [a=T,f=100,m=0]", controls)
			}
			// f=100 tells the terminal the data is PNG, whatever the source format.
			if _, got, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || got != "png" {
				t.Errorf("payload format = %q (%v), want png", got, err)
			}
		})
	}
}

func TestDisplayImageKittyChunks(t *testing.T) {
	// A noisy image large enough that its base64 PNG exceeds one 4096-byte chunk.
	img := image.NewGray(image.Rect(0, 0, 100, 100))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(rng.IntN(256))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	out, err := captureOutput(t, func() error { return displayImageKitty(buf.Bytes()) })
	if err != nil {
		t.Fatalf("displayImageKitty() error = %v", err)
	}
	data, controls := kittyPayload(t, out)
	if !bytes.Equal(data, buf.Bytes()) {
		t.Error("reassembled payload differs from the PNG")
	}
	if len(controls) < 2 {
		t.Fatalf("got %d chunks, want several", len(controls))
	}
	if controls[0] != "a=T,f=100,m=1" {
		t.Errorf("first control = %q", controls[0])
	}
	for i, c := range controls[1:] {
		want := "m=1"
		if i == len(controls)-2 {
			want = "m=0"
		}
		if c != want {
			t.Errorf("control of chunk %d = %q, want %q", i+1, c, want)
		}
	}
}

func TestDisplayImageKittyUnsupportedFormat(t *testing.T) {
	// A BMP header is not decodable by the registered decoders.
	if err := displayImageKitty([]byte("BM\x00\x00")); err == nil {
		t.Error("displayImageKitty(BMP) error = nil, want error")
	}
}

func TestBuildAttachmentMaps(t *testing.T) {
	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/pages/123/attachments", `{"results":[
		{"id":"att1","title":"a.png","mediaType":"image/png","downloadLink":"/download/a.png","fileId":"f1"},
		{"title":"untitled-id.txt"},
		{"id":"att3"}]}`)

	maps, err := buildAttachmentMaps(newAPIClient(), basicAuthContext(), 123)
	if err != nil {
		t.Fatalf("buildAttachmentMaps() error = %v", err)
	}
	info := maps.byTitle["a.png"]
	if info.id != "att1" || info.mediaType != "image/png" || info.downloadLink != "/download/a.png" || info.fileID != "f1" {
		t.Errorf("byTitle[a.png] = %+v", info)
	}
	if maps.byID["att1"].title != "a.png" || maps.byFileID["f1"].id != "att1" {
		t.Errorf("maps = %+v", maps)
	}
	if len(maps.byID) != 2 || len(maps.byTitle) != 2 || len(maps.byFileID) != 1 {
		t.Errorf("map sizes = %d/%d/%d, want 2/2/1", len(maps.byID), len(maps.byTitle), len(maps.byFileID))
	}

	site.handleError("GET /api/v2/pages/123/attachments")
	if _, err := buildAttachmentMaps(newAPIClient(), basicAuthContext(), 123); err == nil {
		t.Error("buildAttachmentMaps() error = nil, want error")
	}
}

func TestRunGetPageWithImages(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "kitty")
	restore(t, &getPageOpts)
	getPageOpts = getPageOptions{id: 123, format: "md"}
	pngData := testImage(t, "png")

	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/pages/123", `{"id":"123","body":{"storage":{"value":
		"<p>Before</p><p><ac:image ac:alt=\"Diagram\"><ri:attachment ri:filename=\"a.png\" /></ac:image></p><p><ac:image><ri:attachment ri:filename=\"broken.png\" /></ac:image> after</p><p><ac:image><ri:attachment ri:filename=\"doc.pdf\" /></ac:image></p>"}}}`)
	site.handleJSON("GET /api/v2/pages/123/attachments", `{"results":[
		{"id":"att1","title":"a.png","mediaType":"image/png","downloadLink":"/download/attachments/123/a.png"},
		{"id":"att2","title":"broken.png","mediaType":"image/png","downloadLink":"/download/attachments/123/broken.png"},
		{"id":"att3","title":"doc.pdf","mediaType":"application/pdf","downloadLink":"/download/attachments/123/doc.pdf"}]}`)
	site.handle("GET /download/attachments/123/a.png", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(pngData)
	})
	site.handleStatus("GET /download/attachments/123/broken.png", http.StatusNotFound, "")

	out, err := captureOutput(t, func() error { return runGetPage(nil, nil) })
	if err != nil {
		t.Fatalf("runGetPage() error = %v", err)
	}
	data, _ := kittyPayload(t, out)
	if !bytes.Equal(data, pngData) {
		t.Error("a.png was not displayed with the Kitty protocol")
	}
	// The alt text is printed as a caption; images that cannot be shown stay
	// as markdown.
	assertContains(t, out, "Before", "![broken.png](broken.png) after", "![doc.pdf](doc.pdf)")
	if r := site.lastRequestTo("GET /download/attachments/123/a.png"); r.User != "user@example.com" {
		t.Errorf("download basic auth user = %q", r.User)
	}
}

func TestRunGetPageWithImagesAttachmentsFail(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "kitty")
	restore(t, &getPageOpts)
	getPageOpts = getPageOptions{id: 123, format: "md"}
	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/pages/123", pageJSON)
	site.handleError("GET /api/v2/pages/123/attachments")

	out, err := captureOutput(t, func() error { return runGetPage(nil, nil) })
	if err != nil {
		t.Fatalf("runGetPage() error = %v", err)
	}
	assertContains(t, out, "Warning: could not fetch attachments", "# Design", "![a.png](a.png)")
}

func TestFetchAndDisplayImageErrors(t *testing.T) {
	site := useFakeSite(t)
	site.handleStatus("GET /download/x.png", http.StatusForbidden, "")
	site.handle("GET /download/notimage.png", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "not an image")
	})
	for _, link := range []string{"/download/x.png", "/download/notimage.png"} {
		if _, err := captureOutput(t, func() error { return fetchAndDisplayImage(link) }); err == nil {
			t.Errorf("fetchAndDisplayImage(%s) error = nil, want error", link)
		}
	}
}
