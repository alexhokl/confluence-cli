package cmd

import (
	"net/http"
	"strings"
	"testing"
)

// useTreeSite serves space ENG (ID 100) with pages over two result pages:
// Home, a Guide under folder 50, and a Child under Guide.
func useTreeSite(t *testing.T) *fakeSite {
	t.Helper()
	site := useFakeSite(t)
	site.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"100","key":"ENG"}]}`)
	site.handle("GET /api/v2/spaces/100/pages", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("status") != "current" || q.Get("limit") != "100" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if q.Get("cursor") == "" {
			writeJSON(w, `{"results":[
				{"id":"1","title":"Home","spaceId":"100"},
				{"id":"2","title":"Guide","spaceId":"100","parentId":"50","parentType":"folder"}],
				"_links":{"next":"/wiki/api/v2/spaces/100/pages?cursor=n2"}}`)
			return
		}
		writeJSON(w, `{"results":[{"id":"3","title":"Child","spaceId":"100","parentId":"2","parentType":"page"}],"_links":{}}`)
	})
	// The folder model of the API returns createdAt as a number.
	site.handleJSON("GET /api/v2/folders/50", `{"id":"50","title":"Docs","createdAt":1700000000000}`)
	return site
}

func TestRunGetTree(t *testing.T) {
	tests := []struct {
		name     string
		spaceID  int64
		spaceKey string
		title    string
		want     []string
		notWant  []string
	}{
		{name: "space key", spaceKey: "ENG", want: []string{"Home", "[folder] Docs", "Guide", "Child"}},
		{name: "space ID", spaceID: 100, want: []string{"Home", "[folder] Docs", "Guide", "Child"}},
		{name: "title filter", spaceKey: "ENG", title: "child", want: []string{"[folder] Docs", "Guide", "Child"}, notWant: []string{"Home"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &getTreeSpaceID)
			restore(t, &getTreeSpaceKey)
			restore(t, &getTreeTitle)
			restore(t, &getTreeParentID)
			getTreeSpaceID, getTreeSpaceKey, getTreeTitle, getTreeParentID = tt.spaceID, tt.spaceKey, tt.title, ""
			useTreeSite(t)

			out, err := captureOutput(t, func() error { return runGetTree(nil, nil) })
			if err != nil {
				t.Fatalf("runGetTree() error = %v", err)
			}
			assertContains(t, out, tt.want...)
			for _, s := range tt.notWant {
				if strings.Contains(out, s) {
					t.Errorf("output contains %q:\n%s", s, out)
				}
			}
			// Child is nested deeper than Guide, which is under the folder.
			if indent(out, "Child") <= indent(out, "Guide") || indent(out, "Guide") <= indent(out, "[folder] Docs") {
				t.Errorf("unexpected nesting:\n%s", out)
			}
		})
	}
}

// indent returns the column at which s starts on its line of out, or -1.
func indent(out, s string) int {
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, s); i >= 0 {
			return i
		}
	}
	return -1
}

func TestRunGetTreeErrors(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*fakeSite)
		want  string
	}{
		{name: "space lookup fails", setup: func(s *fakeSite) { s.handleError("GET /api/v2/spaces") }, want: "failed to look up space by key"},
		{name: "pages fail", setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"100","key":"ENG"}]}`)
			s.handleError("GET /api/v2/spaces/100/pages")
		}, want: "failed to fetch pages"},
		{name: "bad cursor", setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"100","key":"ENG"}]}`)
			s.handleJSON("GET /api/v2/spaces/100/pages", `{"results":[],"_links":{"next":"%zz"}}`)
		}, want: "failed to parse pagination cursor"},
		{name: "folder fails", setup: func(s *fakeSite) {
			s.handleJSON("GET /api/v2/spaces", `{"results":[{"id":"100","key":"ENG"}]}`)
			s.handleJSON("GET /api/v2/spaces/100/pages", `{"results":[{"id":"2","title":"Guide","parentId":"50","parentType":"folder"}],"_links":{}}`)
			s.handleError("GET /api/v2/folders/50")
		}, want: "50"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore(t, &getTreeSpaceID)
			restore(t, &getTreeSpaceKey)
			getTreeSpaceID, getTreeSpaceKey = 0, "ENG"
			site := useFakeSite(t)
			tt.setup(site)
			_, err := captureOutput(t, func() error { return runGetTree(nil, nil) })
			assertErrorContains(t, err, tt.want)
		})
	}
}
