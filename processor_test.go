package citeproc_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/front-matter/citeproc"
)

// processorItems are synthetic: two books by one author in one year (for
// year-suffixes), an article with three authors (for et al.) and an item
// that is never cited.
const processorItems = `[
 {"id": "doe1", "citation-key": "doe2000a", "type": "book", "title": "First book",
  "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2000]]}, "publisher": "Acme"},
 {"id": "doe2", "citation-key": "doe2000b", "type": "book", "title": "Second book",
  "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2000]]}, "publisher": "Acme"},
 {"id": "smith", "citation-key": "smith2001", "type": "article-journal", "title": "An article",
  "container-title": "Journal", "volume": "3", "page": "1-10",
  "author": [{"family": "Smith", "given": "Ann"}, {"family": "Jones", "given": "Bob"}, {"family": "Brown", "given": "Cy"}],
  "issued": {"date-parts": [[2001]]}},
 {"id": "zed", "citation-key": "zed1999", "type": "book", "title": "Uncited",
  "author": [{"family": "Zed", "given": "Al"}], "issued": {"date-parts": [[1999]]}}
]`

func newProcessor(t *testing.T, style string) *citeproc.Processor {
	t.Helper()
	st, err := citeproc.LoadStyle(citeproc.Styles, style)
	if err != nil {
		t.Fatal(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(processorItems))
	if err != nil {
		t.Fatal(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func cite(items ...citeproc.CitationItem) citeproc.Citation {
	return citeproc.Citation{Items: items}
}

func TestProcessorCitations(t *testing.T) {
	tests := []struct {
		style     string
		citations []citeproc.Citation
		want      []string
	}{
		{"apa", []citeproc.Citation{
			cite(citeproc.CitationItem{Key: "doe2000a"}, citeproc.CitationItem{Key: "doe2000b"}),
			cite(citeproc.CitationItem{Key: "smith2001", Locator: "5", Prefix: "see "}),
			cite(citeproc.CitationItem{Key: "doe2000b", SuppressAuthor: true}),
			cite(citeproc.CitationItem{Key: "doe2000a", AuthorOnly: true}),
		}, []string{
			"(Doe, 2000a, 2000b)",
			"(see Smith et al., 2001, p. 5)",
			"(2000b)",
			"Doe",
		}},
		{"vancouver", []citeproc.Citation{
			cite(citeproc.CitationItem{Key: "smith2001"}),
			cite(citeproc.CitationItem{Key: "doe2000a"}, citeproc.CitationItem{Key: "doe2000b"}),
			cite(citeproc.CitationItem{Key: "smith2001"}),
		}, []string{"(1)", "(2,3)", "(1)"}},
		// MLA adds the title only for an author with two cited works.
		{"modern-language-association", []citeproc.Citation{
			cite(citeproc.CitationItem{Key: "doe2000a"}),
			cite(citeproc.CitationItem{Key: "smith2001", Locator: "5"}),
			cite(citeproc.CitationItem{Key: "doe2000a"}, citeproc.CitationItem{Key: "doe2000b"}),
		}, []string{"(Doe, First Book)", "(Smith et al. 5)", "(Doe, First Book; Doe, Second Book)"}},
	}
	for _, tt := range tests {
		t.Run(tt.style, func(t *testing.T) {
			p := newProcessor(t, tt.style)
			var got []*citeproc.RenderedCitation
			for _, c := range tt.citations {
				r, err := p.Cite(c)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, r)
			}
			for i, r := range got {
				if s := r.Format(citeproc.Text); s != tt.want[i] {
					t.Errorf("citation %d = %q, want %q", i, s, tt.want[i])
				}
			}
		})
	}
}

func TestProcessorBibliography(t *testing.T) {
	p := newProcessor(t, "apa")
	for _, key := range []string{"smith2001", "doe2000b", "doe2000a"} {
		if _, err := p.Cite(cite(citeproc.CitationItem{Key: key})); err != nil {
			t.Fatal(err)
		}
	}
	bib := p.Bibliography()
	want := "Doe, J. (2000a). First book. Acme.\n" +
		"Doe, J. (2000b). Second book. Acme.\n" +
		"Smith, A., Jones, B., & Brown, C. (2001). An article. Journal, 3, 1–10."
	if got := bib.Format(citeproc.Text); got != want {
		t.Errorf("Text:\n%s\nwant:\n%s", got, want)
	}
	if !bib.Meta.HangingIndent {
		t.Error("APA bibliography should have a hanging indent")
	}
	var keys []string
	for _, e := range bib.Entries {
		keys = append(keys, e.Key)
	}
	if got := strings.Join(keys, " "); got != "doe2000a doe2000b smith2001" {
		t.Errorf("entry keys = %s", got)
	}
	html := bib.Format(citeproc.HTML)
	for _, s := range []string{`<div class="csl-bib-body">`, `<div class="csl-entry">Doe, J. (2000a). <i>First book</i>. Acme.</div>`, "&#38;"} {
		if !strings.Contains(html, s) {
			t.Errorf("HTML misses %q:\n%s", s, html)
		}
	}
}

func TestProcessorSecondFieldAlign(t *testing.T) {
	p := newProcessor(t, "vancouver")
	if _, err := p.Cite(cite(citeproc.CitationItem{Key: "doe2000a"})); err != nil {
		t.Fatal(err)
	}
	bib := p.Bibliography()
	if bib.Meta.SecondFieldAlign != "flush" {
		t.Errorf("SecondFieldAlign = %q", bib.Meta.SecondFieldAlign)
	}
	if got, want := bib.Entries[0].Format(citeproc.Text), "1. Doe J. First book. Acme; 2000."; got != want {
		t.Errorf("Text = %q, want %q", got, want)
	}
	if got := bib.Entries[0].Format(citeproc.HTML); !strings.HasPrefix(got, `<div class="csl-left-margin">1.</div><div class="csl-right-inline">Doe J.`) {
		t.Errorf("HTML = %q", got)
	}
}

func TestProcessorNocite(t *testing.T) {
	keys := func(p *citeproc.Processor) string {
		var ks []string
		for _, e := range p.Bibliography().Entries {
			ks = append(ks, e.Key)
		}
		return strings.Join(ks, " ")
	}
	tests := []struct {
		name   string
		nocite []string
		want   string
	}{
		{"cited only", nil, "smith2001"},
		{"one key", []string{"zed1999"}, "smith2001 zed1999"},
		{"cited key again", []string{"smith2001"}, "smith2001"},
		{"all", []string{"*"}, "doe2000a doe2000b smith2001 zed1999"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newProcessor(t, "apa")
			if _, err := p.Cite(cite(citeproc.CitationItem{Key: "smith2001"})); err != nil {
				t.Fatal(err)
			}
			if err := p.Nocite(tt.nocite...); err != nil {
				t.Fatal(err)
			}
			if got := keys(p); got != tt.want {
				t.Errorf("entries = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestProcessorUnknownKey(t *testing.T) {
	p := newProcessor(t, "apa")
	if _, err := p.Cite(cite(citeproc.CitationItem{Key: "nope"})); !errors.Is(err, citeproc.ErrUnknownItem) {
		t.Errorf("Cite: err = %v, want ErrUnknownItem", err)
	}
	if err := p.Nocite("nope"); !errors.Is(err, citeproc.ErrUnknownItem) {
		t.Errorf("Nocite: err = %v, want ErrUnknownItem", err)
	}
}

// Citations registered later change earlier ones: the second work by Doe
// gives the first a year-suffix.
func TestProcessorLateDisambiguation(t *testing.T) {
	p := newProcessor(t, "apa")
	first, err := p.Cite(cite(citeproc.CitationItem{Key: "doe2000a"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := first.Format(citeproc.Text); got != "(Doe, 2000)" {
		t.Errorf("before = %q", got)
	}
	if _, err := p.Cite(cite(citeproc.CitationItem{Key: "doe2000b"})); err != nil {
		t.Fatal(err)
	}
	if got := first.Format(citeproc.Text); got != "(Doe, 2000a)" {
		t.Errorf("after = %q", got)
	}
}

func TestProcessorDependentStyle(t *testing.T) {
	st, err := citeproc.ParseStyle([]byte(`<style xmlns="http://purl.org/net/xbiblio/csl" version="1.0" class="in-text">
  <info><title>Dependent</title><id>dep</id>
    <link href="http://www.zotero.org/styles/apa" rel="independent-parent"/>
  </info>
</style>`))
	if err != nil {
		t.Fatal(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := citeproc.NewProcessor(st, items, citeproc.Options{}); !errors.Is(err, citeproc.ErrDependentStyle) {
		t.Errorf("err = %v, want ErrDependentStyle", err)
	}
}

func ExampleProcessor() {
	st, err := citeproc.LoadStyle(citeproc.Styles, "apa")
	if err != nil {
		panic(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(`[
	  {"id": "doe", "type": "book", "title": "A book", "publisher": "Acme",
	   "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2000]]}}
	]`))
	if err != nil {
		panic(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
	if err != nil {
		panic(err)
	}
	c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: "doe", Locator: "12"}}})
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Format(citeproc.Text))
	fmt.Println(p.Bibliography().Format(citeproc.HTML))
	// Output:
	// (Doe, 2000, p. 12)
	// <div class="csl-bib-body"><div class="csl-entry">Doe, J. (2000). <i>A book</i>. Acme.</div></div>
}

// FuzzProcessor cites every item of a fuzzed CSL-JSON input, twice and in
// pairs, with each embedded style, and checks that rendering doesn't
// panic.
func FuzzProcessor(f *testing.F) {
	f.Add([]byte(processorItems))
	f.Add([]byte(`[{"id":"a","type":"book","author":[{"family":"Doe"}],"issued":{"date-parts":[[2000]]}},{"id":"b","type":"book","author":[{"family":"Doe"}],"issued":{"date-parts":[[2000]]}}]`))
	f.Add([]byte(`[{"id":"a"},{"id":"b","author":[{"literal":"X"}]}]`))
	var styles []*citeproc.Style
	for _, name := range []string{"apa", "vancouver", "modern-language-association"} {
		st, err := citeproc.LoadStyle(citeproc.Styles, name)
		if err != nil {
			f.Fatal(err)
		}
		styles = append(styles, st)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		items, err := citeproc.ParseItems(bytes.NewReader(data))
		if err != nil {
			return
		}
		var keys []string
		for it := range items.All() {
			keys = append(keys, it.Key())
			if len(keys) == 30 {
				break
			}
		}
		for _, st := range styles {
			p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
			if err != nil {
				t.Fatal(err)
			}
			var cs []*citeproc.RenderedCitation
			for i, k := range keys {
				c := citeproc.Citation{NoteNumber: i + 1, Items: []citeproc.CitationItem{{Key: k}}}
				if i > 0 {
					c.Items = append(c.Items, citeproc.CitationItem{Key: keys[i-1], Locator: "1"})
				}
				r, err := p.Cite(c)
				if err != nil {
					t.Fatal(err)
				}
				cs = append(cs, r)
			}
			for _, r := range cs {
				_ = r.Format(citeproc.HTML)
			}
			_ = p.Bibliography().Format(citeproc.HTML)
		}
	})
}
