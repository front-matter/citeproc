package poc

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/front-matter/citeproc"
)

const refs = `[
 {"id": "doe2020a", "type": "book", "title": "Antelopes", "publisher": "Acme",
  "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}},
 {"id": "doe2020b", "type": "book", "title": "Zebras", "publisher": "Acme",
  "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}},
 {"id": "roe1999", "type": "article-journal", "title": "An article", "container-title": "Journal",
  "author": [{"family": "Roe", "given": "Rick"}], "issued": {"date-parts": [[1999]]}, "page": "1-9"},
 {"id": "uncited", "type": "book", "title": "Never cited", "author": [{"family": "Zed"}], "issued": {"date-parts": [[2001]]}}
]`

func convert(t *testing.T, md string) (string, []string) {
	t.Helper()
	items, err := citeproc.ParseItems(strings.NewReader(refs))
	if err != nil {
		t.Fatal(err)
	}
	style, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	var warnings []string
	m := goldmark.New(goldmark.WithExtensions(
		extension.Linkify, // must not turn citations into mailto links
		&Extension{Items: items, Style: style, Warn: func(s string) { warnings = append(warnings, s) }},
	))
	var out bytes.Buffer
	if err := m.Convert([]byte(md), &out); err != nil {
		t.Fatal(err)
	}
	return out.String(), warnings
}

func TestCitations(t *testing.T) {
	tests := []struct {
		name, md, want string
	}{
		{"parenthetical", "Text [@roe1999].",
			`<p>Text <span class="citation" data-cites="roe1999">(<a href="#ref-roe1999" role="doc-biblioref">Roe, 1999</a>)</span>.</p>`},
		// APA sorts the cites; each cite links to its own entry.
		{"two items with locator and prefix", "Text [see @roe1999, p. 3; @doe2020a].",
			`<p>Text <span class="citation" data-cites="roe1999 doe2020a">(<a href="#ref-doe2020a" role="doc-biblioref">Doe, 2020</a>; see <a href="#ref-roe1999" role="doc-biblioref">Roe, 1999, p. 3</a>)</span>.</p>`},
		{"suppress author", "Roe says [-@roe1999].",
			`<p>Roe says <span class="citation" data-cites="roe1999">(<a href="#ref-roe1999" role="doc-biblioref">1999</a>)</span>.</p>`},
		{"narrative with locator", "As @roe1999 [p. 33] shows.",
			`<p>As <span class="citation" data-cites="roe1999"><a href="#ref-roe1999" role="doc-biblioref">Roe</a> (<a href="#ref-roe1999" role="doc-biblioref">1999, p. 33</a>)</span> shows.</p>`},
		{"year suffixes across the document", "First [@doe2020a], then [@doe2020b].",
			`<p>First <span class="citation" data-cites="doe2020a">(<a href="#ref-doe2020a" role="doc-biblioref">Doe, 2020a</a>)</span>, then <span class="citation" data-cites="doe2020b">(<a href="#ref-doe2020b" role="doc-biblioref">Doe, 2020b</a>)</span>.</p>`},
		{"email is not a citation", "Write to me@example.org.",
			`<p>Write to <a href="mailto:me@example.org">me@example.org</a>.</p>`},
		{"link is not a citation", "A [@roe1999](https://example.org) link.",
			`<p>A <a href="https://example.org">@roe1999</a> link.</p>`},
		{"cross-reference is not a citation", "See @fig-1.", `<p>See @fig-1.</p>`},
		{"unknown and known key", "Text [@nope; @roe1999, chap. 2].",
			`<p>Text <span class="citation" data-cites="nope roe1999"><strong>nope?</strong>(<a href="#ref-roe1999" role="doc-biblioref">Roe, 1999, Chapter 2</a>)</span>.</p>`},
		{"locator with suffix", "Text [@roe1999, pp. 3-5, emphasis added].",
			`<p>Text <span class="citation" data-cites="roe1999">(<a href="#ref-roe1999" role="doc-biblioref">Roe, 1999, pp. 3–5</a>, emphasis added)</span>.</p>`},
		{"unknown key", "Text [@nope].",
			`<p>Text <span class="citation" data-cites="nope"><strong>nope?</strong></span>.</p>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := convert(t, tt.md)
			first, _, _ := strings.Cut(got, "\n")
			if first != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", first, tt.want)
			}
		})
	}
}

func TestBibliography(t *testing.T) {
	got, warnings := convert(t, "First [@doe2020b], then @roe1999 and [@nope].\n")
	want := `<div id="refs" class="references csl-bib-body hanging-indent" role="list">
<div id="ref-doe2020b" class="csl-entry" role="listitem">Doe, J. (2020). <i>Zebras</i>. Acme.</div>
<div id="ref-roe1999" class="csl-entry" role="listitem">Roe, R. (1999). An article. <i>Journal</i>, 1–9.</div>
</div>
`
	if !strings.HasSuffix(got, want) {
		t.Errorf("got:\n%s\nwant suffix:\n%s", got, want)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], `"nope"`) {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestNoCitationsNoBibliography(t *testing.T) {
	got, _ := convert(t, "Plain text.")
	if strings.Contains(got, "refs") {
		t.Errorf("got %q", got)
	}
}
