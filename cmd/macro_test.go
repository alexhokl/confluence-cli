package cmd

import (
	"strings"
	"testing"
)

func TestConvertMacrosToMarkers(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "status macro",
			input:    `<p>Owner: <ac:structured-macro ac:name="status" ac:schema-version="1" ac:macro-id="abc"><ac:parameter ac:name="title">IM</ac:parameter><ac:parameter ac:name="colour">Purple</ac:parameter></ac:structured-macro></p>`,
			expected: `<p>Owner: {{status:title=IM|colour=Purple}}</p>`,
		},
		{
			name:     "jira macro",
			input:    `<ac:structured-macro ac:name="jira" ac:schema-version="1"><ac:parameter ac:name="server">System Jira</ac:parameter><ac:parameter ac:name="key">GSC-1</ac:parameter></ac:structured-macro>`,
			expected: `{{jira:server=System Jira|key=GSC-1}}`,
		},
		{
			name:     "self-closing macro without parameters",
			input:    `<ac:structured-macro ac:name="toc" ac:schema-version="1" />`,
			expected: `{{toc}}`,
		},
		{
			name:     "preserved attribute",
			input:    `<ac:structured-macro ac:name="toc" ac:schema-version="1" data-layout="default" ac:local-id="x"><ac:parameter ac:name="maxLevel">7</ac:parameter></ac:structured-macro>`,
			expected: `{{toc:@data-layout=default|maxLevel=7}}`,
		},
		{
			name:     "macro with body",
			input:    `<ac:structured-macro ac:name="expand"><ac:parameter ac:name="title">More</ac:parameter><ac:rich-text-body><p>Body</p></ac:rich-text-body></ac:structured-macro>`,
			expected: `<p>{{expand:title=More}}</p><p>Body</p><p>{{/expand}}</p>`,
		},
		{
			name:     "nested macros",
			input:    `<ac:structured-macro ac:name="expand"><ac:parameter ac:name="title">Outer</ac:parameter><ac:rich-text-body><ac:structured-macro ac:name="info"><ac:rich-text-body><p>Note <ac:structured-macro ac:name="status"><ac:parameter ac:name="title">PM</ac:parameter></ac:structured-macro></p></ac:rich-text-body></ac:structured-macro></ac:rich-text-body></ac:structured-macro>`,
			expected: `<p>{{expand:title=Outer}}</p><p>{{info}}</p><p>Note {{status:title=PM}}</p><p>{{/info}}</p><p>{{/expand}}</p>`,
		},
		{
			name:     "special characters are encoded",
			input:    `<ac:structured-macro ac:name="status"><ac:parameter ac:name="title">a|b=c {d} 100%</ac:parameter></ac:structured-macro>`,
			expected: `{{status:title=a%7Cb%3Dc %7Bd%7D 100%25}}`,
		},
		{
			name:     "entities are decoded and escaped again for HTML",
			input:    `<ac:structured-macro ac:name="expand"><ac:parameter ac:name="title">A &amp; B</ac:parameter><ac:rich-text-body><p>x</p></ac:rich-text-body></ac:structured-macro>`,
			expected: `<p>{{expand:title=A &amp; B}}</p><p>x</p><p>{{/expand}}</p>`,
		},
		{
			name:     "unnamed parameter",
			input:    `<ac:structured-macro ac:name="anchor"><ac:parameter ac:name="">top</ac:parameter></ac:structured-macro>`,
			expected: `{{anchor:top}}`,
		},
		{
			name:     "self-closing empty parameters do not swallow the parameters after them",
			input:    `<ac:structured-macro ac:name="drawio"><ac:parameter ac:name="width">1081</ac:parameter><ac:parameter ac:name="links" /><ac:parameter ac:name="tbstyle" /><ac:parameter ac:name="height">341</ac:parameter></ac:structured-macro>`,
			expected: `{{drawio:width=1081|links=|tbstyle=|height=341}}`,
		},
		{
			name:     "self-closing empty parameter without a space",
			input:    `<ac:structured-macro ac:name="drawio"><ac:parameter ac:name="links"/><ac:parameter ac:name="height">341</ac:parameter></ac:structured-macro>`,
			expected: `{{drawio:links=|height=341}}`,
		},
		{
			name:     "content without macros is unchanged",
			input:    `<p>Plain {text}</p>`,
			expected: `<p>Plain {text}</p>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := convertMacrosToMarkers(tt.input)
			if got != tt.expected {
				t.Errorf("convertMacrosToMarkers() =\n%s\nwant\n%s", got, tt.expected)
			}
		})
	}
}

func TestConvertMarkersToMacros(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "inline macro",
			input:    `<p>Owner: {{status:title=IM|colour=Purple}}</p>`,
			expected: `<p>Owner: <ac:structured-macro ac:name="status" ac:schema-version="1"><ac:parameter ac:name="title">IM</ac:parameter><ac:parameter ac:name="colour">Purple</ac:parameter></ac:structured-macro></p>`,
		},
		{
			name:     "macro with body and attribute",
			input:    "<p>{{expand:@data-layout=wide|title=More}}</p>\n<p>Body</p>\n<p>{{/expand}}</p>",
			expected: "<ac:structured-macro ac:name=\"expand\" ac:schema-version=\"1\" data-layout=\"wide\"><ac:parameter ac:name=\"title\">More</ac:parameter><ac:rich-text-body>\n<p>Body</p>\n</ac:rich-text-body></ac:structured-macro>",
		},
		{
			name:     "macro alone in a paragraph without end marker has no body",
			input:    `<p>{{toc:maxLevel=7}}</p>`,
			expected: `<p><ac:structured-macro ac:name="toc" ac:schema-version="1"><ac:parameter ac:name="maxLevel">7</ac:parameter></ac:structured-macro></p>`,
		},
		{
			name:     "decoded and escaped parameter values",
			input:    `<p>{{status:title=A &amp; B%7Cc}}</p>`,
			expected: `<p><ac:structured-macro ac:name="status" ac:schema-version="1"><ac:parameter ac:name="title">A &amp; B|c</ac:parameter></ac:structured-macro></p>`,
		},
		{
			name:     "markers in code are left as text",
			input:    `<p>Use <code>{{status:title=X}}</code></p><pre><code>{{info}}</code></pre>`,
			expected: `<p>Use <code>{{status:title=X}}</code></p><pre><code>{{info}}</code></pre>`,
		},
		{
			name:     "text in single braces is not a marker",
			input:    `<p>{client}_Swagger</p>`,
			expected: `<p>{client}_Swagger</p>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := convertMarkersToMacros(tt.input)
			if err != nil {
				t.Fatalf("convertMarkersToMacros() error = %v", err)
			}
			if got != tt.expected {
				t.Errorf("convertMarkersToMacros() =\n%s\nwant\n%s", got, tt.expected)
			}
		})
	}
}

func TestConvertMarkersToMacrosErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "end marker without start marker", input: `<p>{{/expand}}</p>`},
		{name: "end marker of a different macro", input: `<p>{{info}}</p><p>x</p><p>{{/expand}}</p>`},
		{name: "end marker inside text", input: `<p>text {{/expand}}</p>`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := convertMarkersToMacros(tt.input); err == nil {
				t.Error("convertMarkersToMacros() expected an error")
			}
		})
	}
}

func TestMacroRoundTripWithEmptyParameters(t *testing.T) {
	// A draw.io macro as Confluence stores it: empty parameters are self-closing
	// and are followed by parameters with a value.
	storage := `<ac:structured-macro ac:name="drawio" ac:schema-version="1" data-layout="default"><ac:parameter ac:name="diagramName">database_tables.permission</ac:parameter><ac:parameter ac:name="width">1081</ac:parameter><ac:parameter ac:name="links" /><ac:parameter ac:name="tbstyle" /><ac:parameter ac:name="height">341</ac:parameter></ac:structured-macro><p>Text</p>`

	markdown, err := convertStorageToMarkdown(storage)
	if err != nil {
		t.Fatalf("convertStorageToMarkdown() error = %v", err)
	}
	wantMarker := `{{drawio:@data-layout=default|diagramName=database\_tables.permission|width=1081|links=|tbstyle=|height=341}}`
	if !strings.Contains(markdown, wantMarker) {
		t.Errorf("markdown does not contain %q:\n%s", wantMarker, markdown)
	}

	got, err := convertMarkdownToStorage(markdown)
	if err != nil {
		t.Fatalf("convertMarkdownToStorage() error = %v", err)
	}
	want := `<ac:structured-macro ac:name="drawio" ac:schema-version="1" data-layout="default">` +
		`<ac:parameter ac:name="diagramName">database_tables.permission</ac:parameter>` +
		`<ac:parameter ac:name="width">1081</ac:parameter>` +
		`<ac:parameter ac:name="links"></ac:parameter>` +
		`<ac:parameter ac:name="tbstyle"></ac:parameter>` +
		`<ac:parameter ac:name="height">341</ac:parameter>` +
		`</ac:structured-macro>`
	if !strings.Contains(got, want) {
		t.Errorf("storage does not contain\n%s\ngot\n%s", want, got)
	}
}

func TestMacroRoundTrip(t *testing.T) {
	storage := `<h1>Title</h1>` +
		`<ac:structured-macro ac:name="toc" ac:schema-version="1" data-layout="default"><ac:parameter ac:name="maxLevel">7</ac:parameter></ac:structured-macro>` +
		`<p>Owner: <ac:structured-macro ac:name="status" ac:schema-version="1"><ac:parameter ac:name="title">IM</ac:parameter><ac:parameter ac:name="colour">Purple</ac:parameter></ac:structured-macro></p>` +
		`<ac:structured-macro ac:name="expand" ac:schema-version="1" data-layout="wide"><ac:parameter ac:name="breakoutWidth">1800</ac:parameter><ac:parameter ac:name="title">Integration Types</ac:parameter><ac:rich-text-body>` +
		`<ac:structured-macro ac:name="info" ac:schema-version="1"><ac:rich-text-body><p>See <ac:structured-macro ac:name="jira" ac:schema-version="1"><ac:parameter ac:name="server">System Jira</ac:parameter><ac:parameter ac:name="key">GSC-18883</ac:parameter></ac:structured-macro></p></ac:rich-text-body></ac:structured-macro>` +
		`<ul><li><p>Item with <code>{ClientName}_API</code></p></li></ul>` +
		`</ac:rich-text-body></ac:structured-macro>`

	markdown, err := convertStorageToMarkdown(storage)
	if err != nil {
		t.Fatalf("convertStorageToMarkdown() error = %v", err)
	}
	for _, want := range []string{
		"{{toc:@data-layout=default|maxLevel=7}}",
		"{{status:title=IM|colour=Purple}}",
		"{{expand:@data-layout=wide|breakoutWidth=1800|title=Integration Types}}",
		"{{jira:server=System Jira|key=GSC-18883}}",
		"{{/info}}",
		"{{/expand}}",
	} {
		if !strings.Contains(markdown, want) {
			t.Errorf("markdown does not contain %q:\n%s", want, markdown)
		}
	}

	got, err := convertMarkdownToStorage(markdown)
	if err != nil {
		t.Fatalf("convertMarkdownToStorage() error = %v", err)
	}
	for _, want := range []string{
		`<ac:structured-macro ac:name="toc" ac:schema-version="1" data-layout="default"><ac:parameter ac:name="maxLevel">7</ac:parameter></ac:structured-macro>`,
		`<ac:structured-macro ac:name="status" ac:schema-version="1"><ac:parameter ac:name="title">IM</ac:parameter><ac:parameter ac:name="colour">Purple</ac:parameter></ac:structured-macro>`,
		`<ac:structured-macro ac:name="expand" ac:schema-version="1" data-layout="wide"><ac:parameter ac:name="breakoutWidth">1800</ac:parameter><ac:parameter ac:name="title">Integration Types</ac:parameter><ac:rich-text-body>`,
		`<ac:structured-macro ac:name="info" ac:schema-version="1"><ac:rich-text-body>`,
		`<ac:structured-macro ac:name="jira" ac:schema-version="1"><ac:parameter ac:name="server">System Jira</ac:parameter><ac:parameter ac:name="key">GSC-18883</ac:parameter></ac:structured-macro>`,
		`<code>{ClientName}_API</code>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("storage does not contain %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "<ac:rich-text-body>") != 2 || strings.Count(got, "</ac:rich-text-body></ac:structured-macro>") != 2 {
		t.Errorf("expected two macros with a body:\n%s", got)
	}
	if strings.Index(got, `ac:name="info"`) > strings.Index(got, "<ul>") || strings.Index(got, "<ul>") > strings.LastIndex(got, "</ac:rich-text-body>") {
		t.Errorf("macro bodies are not nested as in the original:\n%s", got)
	}
}
