package cmd

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestNewAPIClientAndBaseURL(t *testing.T) {
	restore(t, &siteURL)
	siteURL = ""
	useViperOrganization(t, "my-org")
	if got, want := confluenceBaseURL(), "https://my-org.atlassian.net/wiki"; got != want {
		t.Errorf("confluenceBaseURL() = %q, want %q", got, want)
	}
	servers := newAPIClient().GetConfig().Servers
	if len(servers) != 1 || servers[0].URL != "https://my-org.atlassian.net/wiki/api/v2" {
		t.Errorf("newAPIClient() servers = %+v", servers)
	}

	siteURL = "http://127.0.0.1:1"
	if got := confluenceBaseURL(); got != siteURL {
		t.Errorf("confluenceBaseURL() with siteURL = %q, want %q", got, siteURL)
	}
}

func TestRunListSpaces(t *testing.T) {
	restore(t, &listSpacesLimit)
	restore(t, &listSpacesType)
	restore(t, &listSpacesStatus)
	listSpacesLimit, listSpacesType, listSpacesStatus = 2, "global", "current"

	site := useFakeSite(t)
	site.handle("GET /api/v2/spaces", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("limit") != "2" || q.Get("type") != "global" || q.Get("status") != "current" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if q.Get("cursor") == "" {
			writeJSON(w, `{"results":[{"id":"1","key":"ENG","name":"Engineering","type":"global","status":"current"}],
				"_links":{"next":"/wiki/api/v2/spaces?cursor=c2"}}`)
			return
		}
		writeJSON(w, `{"results":[{"id":"2","key":"OLD","name":"Archive","type":"global","status":"archived"}],"_links":{}}`)
	})

	out, err := captureOutput(t, func() error { return runListSpaces(nil, nil) })
	if err != nil {
		t.Fatalf("runListSpaces() error = %v", err)
	}
	assertContains(t, out, "KEY", "ENG", "Engineering", "current", "OLD", "Archive", "archived")
	if n := len(site.requestsTo("GET /api/v2/spaces")); n != 2 {
		t.Errorf("requests = %d, want 2 (two pages)", n)
	}
	if r := site.lastRequestTo("GET /api/v2/spaces"); r.User != "user@example.com" || r.Pass != "secret" {
		t.Errorf("basic auth = %q/%q", r.User, r.Pass)
	}
}

func TestRunListSpacesError(t *testing.T) {
	site := useFakeSite(t)
	site.handleError("GET /api/v2/spaces")
	_, err := captureOutput(t, func() error { return runListSpaces(nil, nil) })
	assertErrorContains(t, err, "failed to list spaces")
}

const listPagesPage1 = `{"results":[
	{"id":"11","title":"Design Notes","status":"current","spaceId":"100","parentId":"10"},
	{"id":"12","title":"Meeting","status":"draft","spaceId":"100"}],
	"_links":{"next":"/wiki/api/v2/pages?cursor=p2"}}`

const listPagesPage2 = `{"results":[{"id":"13","title":"Old design","status":"archived","spaceId":"100"}],"_links":{}}`

func TestRunListPages(t *testing.T) {
	tests := []struct {
		name     string
		spaceID  int64
		spaceKey string
		title    string
		path     string
		want     []string
		notWant  []string
	}{
		{name: "all pages", path: "/api/v2/pages", want: []string{"Design Notes", "Meeting", "Old design", "archived"}},
		{name: "filtered by title", path: "/api/v2/pages", title: "DESIGN", want: []string{"Design Notes", "Old design"}, notWant: []string{"Meeting"}},
		{name: "space ID", spaceID: 100, path: "/api/v2/spaces/100/pages", want: []string{"Design Notes"}},
		{name: "space key", spaceKey: "ENG", path: "/api/v2/spaces/100/pages", want: []string{"Design Notes"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &listPagesLimit)
			restore(t, &listPagesSpaceID)
			restore(t, &listPagesSpaceKey)
			restore(t, &listPagesStatus)
			restore(t, &listPagesTitle)
			listPagesLimit, listPagesSpaceID, listPagesSpaceKey, listPagesStatus, listPagesTitle = 2, tt.spaceID, tt.spaceKey, "current", tt.title

			site := useFakeSite(t)
			site.handle("GET /api/v2/spaces", func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("keys"); got != "ENG" {
					t.Errorf("keys = %q, want ENG", got)
				}
				writeJSON(w, `{"results":[{"id":"100","key":"ENG"}]}`)
			})
			site.handle("GET "+tt.path, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if q.Get("limit") != "2" || q.Get("status") != "current" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				if q.Get("cursor") == "p2" {
					writeJSON(w, listPagesPage2)
					return
				}
				writeJSON(w, strings.Replace(listPagesPage1, "/wiki/api/v2/pages", "/wiki"+tt.path, 1))
			})

			out, err := captureOutput(t, func() error { return runListPages(nil, nil) })
			if err != nil {
				t.Fatalf("runListPages() error = %v", err)
			}
			assertContains(t, out, append([]string{"TITLE"}, tt.want...)...)
			for _, s := range tt.notWant {
				if strings.Contains(out, s) {
					t.Errorf("output contains %q:\n%s", s, out)
				}
			}
		})
	}
}

func TestRunListPagesErrors(t *testing.T) {
	tests := []struct {
		name     string
		spaceKey string
		setup    func(*fakeSite)
		want     string
	}{
		{name: "listing fails", setup: func(s *fakeSite) { s.handleError("GET /api/v2/pages") }, want: "failed to list pages"},
		{name: "space lookup fails", spaceKey: "ENG", setup: func(s *fakeSite) { s.handleError("GET /api/v2/spaces") }, want: "failed to look up space by key"},
		{name: "space not found", spaceKey: "ENG", setup: func(s *fakeSite) { s.handleJSON("GET /api/v2/spaces", `{"results":[]}`) }, want: "space with key 'ENG' not found"},
		{name: "invalid space ID", spaceKey: "ENG", setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"abc","key":"ENG"}]}`)
		}, want: "invalid space ID format"},
		{name: "bad cursor", setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/pages", `{"results":[],"_links":{"next":"%zz"}}`)
		}, want: "failed to parse pagination cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &listPagesSpaceID)
			restore(t, &listPagesSpaceKey)
			restore(t, &listPagesTitle)
			listPagesSpaceID, listPagesSpaceKey, listPagesTitle = 0, tt.spaceKey, ""
			site := useFakeSite(t)
			tt.setup(site)
			_, err := captureOutput(t, func() error { return runListPages(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}

func TestRunListAttachments(t *testing.T) {
	restore(t, &listAttachmentsPageID)
	listAttachmentsPageID = 123
	site := useFakeSite(t)
	site.handle("GET /api/v2/pages/123/attachments", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") == "" {
			writeJSON(w, `{"results":[{"id":"att1","title":"a.png","mediaType":"image/png","fileSize":3}],
				"_links":{"next":"/wiki/api/v2/pages/123/attachments?cursor=c2"}}`)
			return
		}
		writeJSON(w, `{"results":[{"id":"att2","title":"b.zip","mediaType":"application/zip","fileSize":1024}],"_links":{}}`)
	})

	out, err := captureOutput(t, func() error { return runListAttachments(nil, nil) })
	if err != nil {
		t.Fatalf("runListAttachments() error = %v", err)
	}
	assertContains(t, out, "MEDIA TYPE", "att1", "a.png", "image/png", "att2", "b.zip", "1024")
}

func TestRunListAttachmentsNoneAndErrors(t *testing.T) {
	restore(t, &listAttachmentsPageID)

	listAttachmentsPageID = 0
	_, err := captureOutput(t, func() error { return runListAttachments(nil, nil) })
	assertErrorContains(t, err, "page ID is required")

	listAttachmentsPageID = 123
	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/pages/123/attachments", `{"results":[],"_links":{}}`)
	out, err := captureOutput(t, func() error { return runListAttachments(nil, nil) })
	if err != nil {
		t.Fatalf("runListAttachments() error = %v", err)
	}
	assertContains(t, out, "Page 123 has no attachments")

	site.handleError("GET /api/v2/pages/123/attachments")
	_, err = captureOutput(t, func() error { return runListAttachments(nil, nil) })
	assertErrorContains(t, err, "failed to list attachments of page 123")
}

func TestRunCreatePage(t *testing.T) {
	tests := []struct {
		name       string
		spaceID    int64
		spaceKey   string
		parentID   int64
		wantSpace  string
		wantParent any
	}{
		{name: "space ID", spaceID: 100, wantSpace: "100"},
		{name: "space key and parent", spaceKey: "ENG", parentID: 10, wantSpace: "100", wantParent: "10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &createPageTitle)
			restore(t, &createPageSpaceID)
			restore(t, &createPageSpaceKey)
			restore(t, &createPageParentID)
			createPageTitle, createPageSpaceID, createPageSpaceKey, createPageParentID = "New Page", tt.spaceID, tt.spaceKey, tt.parentID

			site := useFakeSite(t)
			site.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"100","key":"ENG"}]}`)
			site.handleJSON("POST /api/v2/pages", `{"id":"555","title":"New Page"}`)

			out, err := captureOutput(t, func() error { return runCreatePage(nil, nil) })
			if err != nil {
				t.Fatalf("runCreatePage() error = %v", err)
			}
			assertContains(t, out, "Page 'New Page' created successfully (ID: 555)")

			body := decodeBody(t, site.lastRequestTo("POST /api/v2/pages"))
			if body["spaceId"] != tt.wantSpace || body["title"] != "New Page" || body["status"] != "current" {
				t.Errorf("body = %v", body)
			}
			if body["parentId"] != tt.wantParent {
				t.Errorf("parentId = %v, want %v", body["parentId"], tt.wantParent)
			}
			if b, _ := body["body"].(map[string]any); b["representation"] != "storage" {
				t.Errorf("body.body = %v, want storage representation", body["body"])
			}
		})
	}
}

func TestRunCreatePageErrors(t *testing.T) {
	tests := []struct {
		name     string
		spaceKey string
		setup    func(*fakeSite)
		want     string
	}{
		{name: "space not found", spaceKey: "NOPE", setup: func(s *fakeSite) { s.handleJSON("GET /api/v2/spaces", `{"results":[]}`) }, want: "space with key 'NOPE' not found"},
		{name: "create fails", spaceKey: "ENG", setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"100","key":"ENG"}]}`)
			s.handleError("POST /api/v2/pages")
		}, want: "failed to create page"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &createPageTitle)
			restore(t, &createPageSpaceID)
			restore(t, &createPageSpaceKey)
			restore(t, &createPageParentID)
			createPageTitle, createPageSpaceID, createPageSpaceKey, createPageParentID = "New Page", 0, tt.spaceKey, 0
			site := useFakeSite(t)
			tt.setup(site)
			_, err := captureOutput(t, func() error { return runCreatePage(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}

func TestRunDeleteSpaceAgainstSite(t *testing.T) {
	tests := []struct {
		status int
		want   string
		errMsg string
	}{
		{status: http.StatusAccepted, want: "Space 'ENG' has been deleted successfully"},
		{status: http.StatusNoContent, want: "Space 'ENG' has been deleted successfully"},
		{status: http.StatusNotFound, errMsg: "space 'ENG' not found"},
		{status: http.StatusUnauthorized, errMsg: "unauthorized"},
		{status: http.StatusForbidden, errMsg: "forbidden"},
		{status: http.StatusInternalServerError, errMsg: "HTTP 500"},
	}
	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			restore(t, &deleteSpaceKey)
			deleteSpaceKey = "ENG"
			site := useFakeSite(t)
			site.handleStatus("DELETE /rest/api/space/ENG", tt.status, "")

			out, err := captureOutput(t, func() error { return runDeleteSpace(nil, nil) })
			if tt.errMsg != "" {
				assertErrorContains(t, err, tt.errMsg)
				return
			}
			if err != nil {
				t.Fatalf("runDeleteSpace() error = %v", err)
			}
			assertContains(t, out, tt.want)
			if r := site.lastRequestTo("DELETE /rest/api/space/ENG"); r.User != "user@example.com" || r.Pass != "secret" {
				t.Errorf("basic auth = %q/%q", r.User, r.Pass)
			}
		})
	}
}

func TestRunDeletePageAgainstSite(t *testing.T) {
	tests := []struct {
		purge bool
		want  string
	}{
		{purge: false, want: "Page 123 has been moved to the trash"},
		{purge: true, want: "Page 123 has been permanently deleted"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			restore(t, &deletePageOpts)
			deletePageOpts = deletePageOptions{id: 123, purge: tt.purge}
			site := useFakeSite(t)
			site.handleStatus("DELETE /api/v2/pages/123", http.StatusNoContent, "")

			out, err := captureOutput(t, func() error { return runDeletePage(nil, nil) })
			if err != nil {
				t.Fatalf("runDeletePage() error = %v", err)
			}
			assertContains(t, out, tt.want)
			q, _ := url.ParseQuery(site.lastRequestTo("DELETE /api/v2/pages/123").Query)
			if tt.purge && q.Get("purge") != "true" {
				t.Errorf("purge = %q, want true", q.Get("purge"))
			}
		})
	}

	restore(t, &deletePageOpts)
	deletePageOpts = deletePageOptions{id: 123}
	site := useFakeSite(t)
	site.handleStatus("DELETE /api/v2/pages/123", http.StatusNotFound, "")
	_, err := captureOutput(t, func() error { return runDeletePage(nil, nil) })
	assertErrorContains(t, err, "page 123 not found")
}

func TestInitConfigReadsConfigFile(t *testing.T) {
	restore(t, &cfgFile)
	restore(t, &siteURL)
	siteURL = ""
	viper.Reset()
	t.Cleanup(viper.Reset)
	cfgFile = filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfgFile, []byte("email: me@example.com\napi_key: k\norganization: acme\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	initConfig()

	if err := validateConfiguration(nil, nil); err != nil {
		t.Errorf("validateConfiguration() after initConfig error = %v", err)
	}
	if got := confluenceBaseURL(); got != "https://acme.atlassian.net/wiki" {
		t.Errorf("confluenceBaseURL() = %q", got)
	}
}
