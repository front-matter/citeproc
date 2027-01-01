package citeproc_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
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
	st, err := citeproc.LoadStyle(citeproc.Styles(), style)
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

// note is a citation in footnote n, for note styles.
func note(n int, items ...citeproc.CitationItem) citeproc.Citation {
	return citeproc.Citation{Items: items, NoteNumber: n}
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
		// A note style: the full form first, then the short form.
		{"chicago-notes-bibliography", []citeproc.Citation{
			note(1, citeproc.CitationItem{Key: "doe2000a", Locator: "33"}),
			note(2, citeproc.CitationItem{Key: "smith2001"}),
			note(3, citeproc.CitationItem{Key: "doe2000a", Locator: "40"}),
			note(3, citeproc.CitationItem{Key: "doe2000b"}),
		}, []string{
			"Jane Doe, First Book (Acme, 2000), 33.",
			"Ann Smith et al., “An Article,” Journal 3 (2001): 1–10.",
			"Doe, First Book, 40.",
			"Jane Doe, Second Book (Acme, 2000).",
		}},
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

func TestProcessorMarkdown(t *testing.T) {
	p := newProcessor(t, "vancouver")
	c, err := p.Cite(cite(citeproc.CitationItem{Key: "smith2001", Prefix: "<i>see</i> "}, citeproc.CitationItem{Key: "doe2000a"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Format(citeproc.Markdown); got != "(*see* 1,2)" {
		t.Errorf("citation = %q", got)
	}
	// Vancouver aligns the numbers: Pandoc's spans for the two parts.
	want := ":::: {.csl-bib-body}\n" +
		"::: {.csl-entry}\n[1. ]{.csl-left-margin}[Smith A, Jones B, Brown C. An article. Journal. 2001;3:1–10.]{.csl-right-inline}\n:::\n\n" +
		"::: {.csl-entry}\n[2. ]{.csl-left-margin}[Doe J. First book. Acme; 2000.]{.csl-right-inline}\n:::\n::::"
	if got := p.Bibliography().Format(citeproc.Markdown); got != want {
		t.Errorf("bibliography\n%s\nwant\n%s", got, want)
	}
	// APA: italics, and an entry that is one part.
	p = newProcessor(t, "apa")
	if _, err := p.Cite(cite(citeproc.CitationItem{Key: "doe2000a"})); err != nil {
		t.Fatal(err)
	}
	if got := p.Bibliography().Entries[0].Format(citeproc.Markdown); got != "Doe, J. (2000). *First book*. Acme." {
		t.Errorf("entry = %q", got)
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
	mixed, err := p.Cite(cite(citeproc.CitationItem{Key: "nope"}, citeproc.CitationItem{Key: "smith2001"}, citeproc.CitationItem{Key: "gone"}))
	if err != nil {
		t.Fatal(err)
	}
	none, err := p.Cite(cite(citeproc.CitationItem{Key: "nope"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(mixed.Missing, " "); got != "nope gone" {
		t.Errorf("Missing = %q", got)
	}
	if got := mixed.Format(citeproc.Text); got != "(Smith et al., 2001)" {
		t.Errorf("mixed = %q", got)
	}
	if got := none.Format(citeproc.HTML); got != "" {
		t.Errorf("all unknown = %q, want empty", got)
	}
	if n := len(p.Bibliography().Entries); n != 1 {
		t.Errorf("%d entries, want 1", n)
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
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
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
		st, err := citeproc.LoadStyle(citeproc.Styles(), name)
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

// benchItems returns n synthetic items of several types. Authors repeat
// every 37 items and years every 11, so some items need disambiguation.
func benchItems(tb testing.TB, n int) *citeproc.Items {
	tb.Helper()
	families := []string{"Smith", "Müller", "García", "Nguyen", "O'Brien", "van der Berg", "Kowalski", "Øster"}
	types := []string{"book", "article-journal", "chapter", "webpage", "report"}
	var b strings.Builder
	b.WriteString("[")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		a := i % 37
		var authors []string
		for j := range 1 + a%4 {
			authors = append(authors, fmt.Sprintf(`{"family": %q, "given": "Alex %c."}`, families[(a+j)%len(families)], 'A'+rune((a+j)%26)))
		}
		fmt.Fprintf(&b, `{"id": "item%d", "type": %q, "title": "Title number %d: a study of things",
		 "author": [%s], "issued": {"date-parts": [[%d, %d]]},
		 "container-title": "Journal of Studies", "volume": "%d", "issue": "%d", "page": "%d-%d",
		 "publisher": "Acme Press", "publisher-place": "Berlin", "DOI": "10.1234/item.%d",
		 "URL": "https://example.org/item/%d", "accessed": {"date-parts": [[2024, 1, 2]]}}`,
			i, types[i%len(types)], i, strings.Join(authors, ","), 1990+i%11, 1+i%12,
			1+i%40, 1+i%4, 10+i, 20+i, i, i)
	}
	b.WriteString("]")
	items, err := citeproc.ParseItems(strings.NewReader(b.String()))
	if err != nil {
		tb.Fatal(err)
	}
	return items
}

// BenchmarkCitation is a document with one citation of one item, rendered
// as HTML: the cost of a page with a single citation.
func BenchmarkCitation(b *testing.B) {
	items := benchItems(b, 200)
	for _, name := range []string{"apa", "vancouver", "modern-language-association"} {
		st, err := citeproc.LoadStyle(citeproc.Styles(), name)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
				if err != nil {
					b.Fatal(err)
				}
				c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: "item7", Locator: "12"}}})
				if err != nil {
					b.Fatal(err)
				}
				_ = c.Format(citeproc.HTML)
			}
		})
	}
}

// BenchmarkBibliography200 is a document citing 200 items once each,
// rendered as HTML: all citations and the bibliography.
func BenchmarkBibliography200(b *testing.B) {
	items := benchItems(b, 200)
	var keys []string
	for it := range items.All() {
		keys = append(keys, it.Key())
	}
	for _, name := range []string{"apa", "vancouver", "modern-language-association"} {
		st, err := citeproc.LoadStyle(citeproc.Styles(), name)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
				if err != nil {
					b.Fatal(err)
				}
				var cs []*citeproc.RenderedCitation
				for _, k := range keys {
					c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: k}}})
					if err != nil {
						b.Fatal(err)
					}
					cs = append(cs, c)
				}
				for _, c := range cs {
					_ = c.Format(citeproc.HTML)
				}
				_ = p.Bibliography().Format(citeproc.HTML)
			}
		})
	}
}

// TestProcessorConcurrent renders the same document in parallel with
// processors that share one Style and one Items, as Hugo renders pages.
// Run with -race.
func TestProcessorConcurrent(t *testing.T) {
	items := benchItems(t, 50)
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	render := func() (string, error) {
		p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for i := range 50 {
			c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: fmt.Sprintf("item%d", i)}}})
			if err != nil {
				return "", err
			}
			defer func() { b.WriteString(c.Format(citeproc.HTML)) }()
		}
		b.WriteString(p.Bibliography().Format(citeproc.HTML))
		return b.String(), nil
	}
	want, err := render()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			got, err := render()
			if err == nil && got != want {
				err = errors.New("output differs between goroutines")
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

func TestProcessorNarrative(t *testing.T) {
	tests := []struct {
		style string
		items []citeproc.CitationItem
		want  string
	}{
		{"apa", []citeproc.CitationItem{{Key: "smith2001", Locator: "5"}}, "Smith et al. (2001, p. 5)"},
		{"apa", []citeproc.CitationItem{{Key: "doe2000a"}}, "Doe (2000a)"},
		// The other items follow in the parentheses, sorted as usual.
		{"apa", []citeproc.CitationItem{{Key: "smith2001"}, {Key: "doe2000b"}}, "Smith et al. (2001; Doe, 2000b)"},
		// A numeric style has no names in its citations: the author falls
		// back to a short form. Smith is cited after the two Doe items.
		{"vancouver", []citeproc.CitationItem{{Key: "smith2001"}}, "Smith et al. (3)"},
		{"modern-language-association", []citeproc.CitationItem{{Key: "smith2001", Locator: "5"}}, "Smith et al. (5)"},
	}
	for _, tt := range tests {
		t.Run(tt.style+"/"+tt.want, func(t *testing.T) {
			p := newProcessor(t, tt.style)
			// A second Doe item, so the APA year-suffixes are assigned.
			if _, err := p.Cite(cite(citeproc.CitationItem{Key: "doe2000a"}, citeproc.CitationItem{Key: "doe2000b"})); err != nil {
				t.Fatal(err)
			}
			c, err := p.Cite(citeproc.Citation{Items: tt.items, Narrative: true})
			if err != nil {
				t.Fatal(err)
			}
			if got := c.Format(citeproc.Text); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestProcessorNarrativeParts(t *testing.T) {
	p := newProcessor(t, "chicago-notes-bibliography")
	first, err := p.Cite(note(1, citeproc.CitationItem{Key: "doe2000a", Locator: "33"}))
	if err != nil {
		t.Fatal(err)
	}
	// A narrative citation in a note style: the author goes in the text,
	// the rest in footnote 2. Doe is cited before, so the short form.
	narrative, err := p.Cite(citeproc.Citation{
		Items: []citeproc.CitationItem{{Key: "doe2000a", Locator: "40"}}, Narrative: true, NoteNumber: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if author, rest := narrative.NarrativeParts(citeproc.Text); author != "Doe" || rest != "First Book, 40." {
		t.Errorf("narrative parts = %q, %q", author, rest)
	}
	if author, rest := narrative.NarrativeParts(citeproc.HTML); author != "Doe" || rest != "<i>First Book</i>, 40." {
		t.Errorf("narrative parts (HTML) = %q, %q", author, rest)
	}
	if got := narrative.Format(citeproc.Text); got != "Doe First Book, 40." {
		t.Errorf("Format = %q", got)
	}
	// Not narrative: the whole citation is the rest.
	if author, rest := first.NarrativeParts(citeproc.Text); author != "" || rest != first.Format(citeproc.Text) {
		t.Errorf("parts = %q, %q", author, rest)
	}
}

func TestProcessorCiteLink(t *testing.T) {
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(processorItems))
	if err != nil {
		t.Fatal(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{CiteLink: func(key string) string {
		if key == "zed1999" {
			return "" // no link
		}
		return "#ref-" + key
	}})
	if err != nil {
		t.Fatal(err)
	}
	multi, err := p.Cite(cite(citeproc.CitationItem{Key: "smith2001", Prefix: "see "}, citeproc.CitationItem{Key: "doe2000a"}, citeproc.CitationItem{Key: "doe2000b"}))
	if err != nil {
		t.Fatal(err)
	}
	narrative, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: "zed1999"}}, Narrative: true})
	if err != nil {
		t.Fatal(err)
	}
	// Collapsed cites by one author link separately; prefixes stay
	// outside the link.
	want := `(<a href="#ref-doe2000a" role="doc-biblioref">Doe, 2000a</a>, <a href="#ref-doe2000b" role="doc-biblioref">2000b</a>; see <a href="#ref-smith2001" role="doc-biblioref">Smith et al., 2001</a>)`
	if got := multi.Format(citeproc.HTML); got != want {
		t.Errorf("HTML:\n%s\nwant:\n%s", got, want)
	}
	if got := multi.Format(citeproc.Text); got != "(Doe, 2000a, 2000b; see Smith et al., 2001)" {
		t.Errorf("Text = %q", got)
	}
	if got := narrative.Format(citeproc.HTML); got != "Zed (1999)" {
		t.Errorf("unlinked = %q", got)
	}
	// A narrative citation links its year part, not the author, as in
	// Pandoc.
	linked, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: "smith2001", Locator: "3"}}, Narrative: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := linked.Format(citeproc.HTML), `Smith et al. (<a href="#ref-smith2001" role="doc-biblioref">2001, p. 3</a>)`; got != want {
		t.Errorf("narrative:\n%s\nwant:\n%s", got, want)
	}
}

// A cite linked to its entry that holds a URL: the URL is text, since a
// link can't hold a link, as in Pandoc.
func TestProcessorCiteLinkNoNestedLinks(t *testing.T) {
	st, err := citeproc.LoadStyle(citeproc.Styles(), "chicago-notes-bibliography")
	if err != nil {
		t.Fatal(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(`[{"id": "a", "type": "article-journal", "title": "T",
		"author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}, "DOI": "10.1234/x"}]`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{
		LinkURLs: true, CiteLink: func(key string) string { return "#ref-" + key },
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Cite(note(1, citeproc.CitationItem{Key: "a"}))
	if err != nil {
		t.Fatal(err)
	}
	want := `<a href="#ref-a" role="doc-biblioref">Jane Doe, <i>T</i>, 2020, https://doi.org/10.1234/x</a>.`
	if got := c.Format(citeproc.HTML); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// The bibliography, without cite links, keeps the URL's link.
	if got := p.Bibliography().Entries[0].Format(citeproc.HTML); !strings.Contains(got, `<a href="https://doi.org/10.1234/x">`) {
		t.Errorf("entry: %s", got)
	}
}

// With MarkMissing, unknown cites render as Pandoc 3.15 writes them: last
// in a sorted style, in place in an unsorted one, with their affixes but
// not their locator.
func TestProcessorMarkMissing(t *testing.T) {
	items, err := citeproc.ParseItems(strings.NewReader(processorItems))
	if err != nil {
		t.Fatal(err)
	}
	unsorted, err := citeproc.ParseStyle([]byte(`<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
  <citation><layout prefix="(" suffix=")" delimiter="; "><names variable="author"><name form="short"/></names></layout></citation>
</style>`))
	if err != nil {
		t.Fatal(err)
	}
	apa, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		style *citeproc.Style
		c     citeproc.Citation
		html  string
		text  string
	}{
		{"sorted", apa, cite(citeproc.CitationItem{Key: "zed1999"}, citeproc.CitationItem{Key: "nope"}, citeproc.CitationItem{Key: "doe2000a"}),
			"(Doe, 2000; Zed, 1999; <b>nope?</b>)", "(Doe, 2000; Zed, 1999; nope?)"},
		{"only unknown", apa, cite(citeproc.CitationItem{Key: "nope"}, citeproc.CitationItem{Key: "zzz"}),
			"(<b>nope?</b>; <b>zzz?</b>)", "(nope?; zzz?)"},
		{"affixes, no locator", apa, cite(citeproc.CitationItem{Key: "nope", Prefix: "see ", Locator: "3", Suffix: ", more"}),
			"(see <b>nope?</b>, more)", "(see nope?, more)"},
		{"narrative", apa, citeproc.Citation{Items: []citeproc.CitationItem{{Key: "nope", Locator: "4"}}, Narrative: true},
			"(<b>nope?</b>)", "(nope?)"},
		{"unsorted", unsorted, cite(citeproc.CitationItem{Key: "zed1999"}, citeproc.CitationItem{Key: "nope"}, citeproc.CitationItem{Key: "doe2000a"}),
			"(Zed; <b>nope?</b>; Doe)", "(Zed; nope?; Doe)"},
		{"unsorted, first", unsorted, cite(citeproc.CitationItem{Key: "nope"}, citeproc.CitationItem{Key: "zed1999"}),
			"(<b>nope?</b>; Zed)", "(nope?; Zed)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := citeproc.NewProcessor(tt.style, items, citeproc.Options{MarkMissing: true})
			if err != nil {
				t.Fatal(err)
			}
			c, err := p.Cite(tt.c)
			if err != nil {
				t.Fatal(err)
			}
			if got := c.Format(citeproc.HTML); got != tt.html {
				t.Errorf("HTML = %q, want %q", got, tt.html)
			}
			if got := c.Format(citeproc.Text); got != tt.text {
				t.Errorf("Text = %q, want %q", got, tt.text)
			}
			if len(c.Missing) == 0 {
				t.Error("Missing is empty")
			}
			if got, want := c.Format(citeproc.Markdown), strings.NewReplacer("<b>", "**", "</b>", "**").Replace(tt.html); got != want {
				t.Errorf("Markdown = %q, want %q", got, want)
			}
		})
	}
}

// PandocHTML writes each format as Pandoc 3.15 does: the expected entry
// is Pandoc's output for the same item and style.
func TestProcessorPandocHTML(t *testing.T) {
	items, err := citeproc.ParseItems(strings.NewReader(`[{"id":"b","type":"book","title":"T <i>It</i> <span class=\"nocase\">nc</span> <span class=\"nodecor\">nd</span> <b>B</b> <sc>sc</sc> x<sup>2</sup> \"q 'in'\" & < >","author":[{"family":"Roe","given":"Rick"}],"issued":{"date-parts":[[1999]]},"publisher":"P"}]`))
	if err != nil {
		t.Fatal(err)
	}
	st, err := citeproc.ParseStyle([]byte(`<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
  <citation><layout><text variable="title"/></layout></citation>
  <bibliography><layout>
    <text variable="title" font-style="italic"/><text value=" | "/>
    <text variable="title" font-weight="bold"/><text value=" | "/>
    <group font-style="italic"><text value="i "/><text value="normal" font-style="normal"/></group><text value=" | "/>
    <text value="sc" font-variant="small-caps"/><text value=" | "/>
    <text value="ul" text-decoration="underline"/><text value=" | "/>
    <text value="ob" font-style="oblique"/><text value=" | "/>
    <text value="lt" font-weight="light"/><text value=" | "/>
    <text value="q" quotes="true"/><text value=" | "/>
    <text value="base" vertical-align="baseline"/><text value=" | "/>
    <group display="block"><text value="blk"/></group><group display="indent"><text value="ind"/></group>
  </layout></bibliography>
</style>`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Nocite("*"); err != nil {
		t.Fatal(err)
	}
	want := `<em>T <em>It</em> <span class="nocase">nc</span> <span class="nodecoration">nd</span> <strong>B</strong> <span class="smallcaps">sc</span> x<sup>2</sup> <span>“q <span>‘in’</span>”</span> &amp; &lt; &gt;</em> | <strong>T <em>It</em> <span class="nocase">nc</span> <span class="nodecoration">nd</span> <strong>B</strong> <span class="smallcaps">sc</span> x<sup>2</sup> <span>“q <span>‘in’</span>”</span> &amp; &lt; &gt;</strong> | <em>i normal</em> | <span class="smallcaps">sc</span> | <u>ul</u> | <em>ob</em> | lt | <span>“q”</span> | base | <div class="csl-block">blk</div><div class="csl-indent">ind</div>`
	if got := p.Bibliography().Entries[0].Format(citeproc.PandocHTML); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// second-field-align: the margin keeps its space, as in Pandoc.
	vancouver, err := citeproc.LoadStyle(citeproc.Styles(), "vancouver")
	if err != nil {
		t.Fatal(err)
	}
	if p, err = citeproc.NewProcessor(vancouver, items, citeproc.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Nocite("*"); err != nil {
		t.Fatal(err)
	}
	if got := p.Bibliography().Entries[0].Format(citeproc.PandocHTML); !strings.HasPrefix(got, `<div class="csl-left-margin">1. </div><div class="csl-right-inline">Roe R. T <em>It</em>`) {
		t.Errorf("second-field-align: %s", got)
	}
}

// With PandocCites and MarkMissing, citations are Pandoc 3.15's: the
// expected text is its output for the same items and styles.
func TestProcessorPandocCites(t *testing.T) {
	items, err := citeproc.ParseItems(strings.NewReader(`[{"id":"a","type":"book","title":"TA","author":[{"family":"Aa","given":"A"}],"issued":{"date-parts":[[2001]]}},
{"id":"b","type":"book","title":"TB","author":[{"family":"Bb","given":"B"}],"issued":{"date-parts":[[2002]]}},
{"id":"c","type":"book","title":"TC","author":[{"family":"Cc","given":"C"}],"issued":{"date-parts":[[2003]]}},
{"id":"d","type":"book","title":"TD","author":[{"family":"Dd","given":"D"}],"issued":{"date-parts":[[2004]]}},
{"id":"n","type":"book","title":"No author","issued":{"date-parts":[[2005]]}}]`))
	if err != nil {
		t.Fatal(err)
	}
	type item = citeproc.CitationItem
	narrative := func(i item) citeproc.Citation {
		return citeproc.Citation{Items: []item{i}, Narrative: true}
	}
	see := func(key string) item { return item{Key: key, Prefix: "see "} }
	tests := []struct {
		style string
		c     citeproc.Citation
		want  string
	}{
		{"apa", cite(see("d"), item{Key: "a"}), "(see Dd, 2004; Aa, 2001)"},
		{"apa", cite(item{Key: "d"}, item{Key: "c"}, see("b"), item{Key: "a"}), "(Cc, 2003; Dd, 2004; see Bb, 2002; Aa, 2001)"},
		{"apa", cite(item{Key: "d"}, see("c"), item{Key: "b"}, item{Key: "a"}), "(Dd, 2004; see Cc, 2003; Aa, 2001; Bb, 2002)"},
		{"apa", cite(item{Key: "d"}, item{Key: "a", Suffix: ", suf"}), "(Dd, 2004; Aa, 2001, suf)"},
		{"apa", cite(item{Key: "d", Locator: "3"}, item{Key: "a"}), "(Aa, 2001; Dd, 2004, p. 3)"},
		{"apa", cite(item{Key: "c"}, item{Key: "nope"}, see("b"), item{Key: "a"}), "(Cc, 2003; nope?; see Bb, 2002; Aa, 2001)"},
		{"apa", cite(see("nope"), item{Key: "a"}), "(see nope?; Aa, 2001)"},
		{"apa", narrative(item{Key: "n"}), "No Author (2005)"},
		{"vancouver", narrative(item{Key: "d"}), "(4)"},
		{"modern-language-association", narrative(item{Key: "d"}), "Dd"},
		{"modern-language-association", narrative(item{Key: "d", Locator: "3"}), "Dd (3)"},
		{"modern-language-association", cite(item{Key: "d", SuppressAuthor: true}), ""},
		{"modern-language-association", cite(item{Key: "d", SuppressAuthor: true}, item{Key: "a"}), "(Aa)"},
		{"modern-language-association", cite(item{Key: "d", SuppressAuthor: true, Prefix: "see ", Suffix: ", more"}), "(see, more)"},
		{"vancouver", cite(item{Key: "a"}, item{Key: "b"}, item{Key: "c"}), "(1–3)"},
		{"vancouver", cite(item{Key: "a"}, see("b"), item{Key: "c"}), "(1,see 2,3)"},
		{"vancouver", cite(item{Key: "a"}, item{Key: "nope"}, item{Key: "b"}, item{Key: "c"}), "(1–3,nope?)"},
	}
	for _, tt := range tests {
		st, err := citeproc.LoadStyle(citeproc.Styles(), tt.style)
		if err != nil {
			t.Fatal(err)
		}
		p, err := citeproc.NewProcessor(st, items, citeproc.Options{MarkMissing: true, PandocCites: true})
		if err != nil {
			t.Fatal(err)
		}
		// Number the items a to d.
		for _, k := range []string{"a", "b", "c", "d"} {
			if _, err := p.Cite(cite(item{Key: k})); err != nil {
				t.Fatal(err)
			}
		}
		c, err := p.Cite(tt.c)
		if err != nil {
			t.Fatal(err)
		}
		// Twice: formatting must not change the inputs.
		_ = c.Format(citeproc.Text)
		if err := p.Nocite("a"); err != nil {
			t.Fatal(err)
		}
		if got := c.Format(citeproc.Text); got != tt.want {
			t.Errorf("%s %v: got %q, want %q", tt.style, tt.c.Items, got, tt.want)
		}
	}
}

// Problems found comparing APA entries with Pandoc's: a title that stands
// in for the author keeps its edition's label, and a literal date is
// written once although APA renders the year and the month and day apart.
func TestProcessorSubstituteAndLiteralDate(t *testing.T) {
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(`[
		{"id": "a", "type": "book", "title": "T", "edition": 2, "issued": {"date-parts": [[2001]]}},
		{"id": "b", "type": "article-newspaper", "title": "U", "issued": {"literal": "in press"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Nocite("*"); err != nil {
		t.Fatal(err)
	}
	if got, want := p.Bibliography().Format(citeproc.Text), "T (2nd ed.). (2001).\nU. (in press)."; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A hyphen in a report number belongs to the number: it is no range, keeps its
// leading zeros and takes no plural label. "3-5" is a range. APA labels only
// numeric report numbers.
func TestProcessorReportNumber(t *testing.T) {
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ number, want string }{
		{"TR-2024-017", "TR-2024-017"},
		{"SP 800-53", "SP 800-53"},
		{`2024\\-017`, "2024-017"},
		{"017", "No. 017"},
		{"3-5", "Nos. 3–5"},
	}
	for _, tt := range tests {
		t.Run(tt.number, func(t *testing.T) {
			items, err := citeproc.ParseItems(strings.NewReader(
				`[{"id": "a", "type": "report", "title": "T", "number": "` + tt.number + `", "issued": {"date-parts": [[2024]]}}]`))
			if err != nil {
				t.Fatal(err)
			}
			p, err := citeproc.NewProcessor(st, items, citeproc.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Nocite("*"); err != nil {
				t.Fatal(err)
			}
			want := "T (" + tt.want + "). (2024)."
			if got := p.Bibliography().Format(citeproc.Text); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// A date range whose ends differ in precision keeps every part of both.
// APA renders the year apart from the month and day; "text" and "day-first"
// render the date in one piece. The expectations are Pandoc's, except for
// the space it drops when only the start has a month or day ("March2017").
func TestProcessorUnevenDateRange(t *testing.T) {
	const style = `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="en-US">
		<citation><layout><text variable="title"/></layout></citation>
		<bibliography><layout>%s</layout></bibliography></style>`
	apa, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	text, err := citeproc.ParseStyle([]byte(fmt.Sprintf(style, `<date variable="issued" form="text"/>`)))
	if err != nil {
		t.Fatal(err)
	}
	dayFirst, err := citeproc.ParseStyle([]byte(fmt.Sprintf(style, `<date variable="issued"><date-part name="day" suffix=" "/>`+
		`<date-part name="month" form="short" suffix=" "/><date-part name="year"/></date>`)))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ dates, apa, text, dayFirst string }{
		{"[2017],[2018,2]", "2017–2018, February", "2017–February 2018", "2017–Feb. 2018"},
		{"[2017],[2018,2,3]", "2017–2018, February 3", "2017–February 3, 2018", "2017–3 Feb. 2018"},
		{"[2017,5],[2018]", "2017–2018, May", "May 2017–2018", "May 2017–2018"},
		{"[2017,5,6],[2018]", "2017–2018, May 6", "May 6, 2017–2018", "6 May 2017–2018"},
		{"[2017,5],[2018,2,3]", "2017–2018, May–February 3", "May 2017–February 3, 2018", "May 2017–3 Feb. 2018"},
		{"[2017,5,6],[2018,2]", "2017–2018, May 6–February", "May 6, 2017–February 2018", "6 May 2017–Feb. 2018"},
		{"[2017],[2017,3]", "2017, March", "March 2017", "Mar. 2017"},
		{"[2017,3],[2017]", "2017, March", "March 2017", "Mar. 2017"},
		{"[2017,3],[2017,3,9]", "2017, March 9", "March 9, 2017", "9 Mar. 2017"},
		{"[2017,3,1],[2017,3]", "2017, March 1", "March 1, 2017", "1 Mar. 2017"},
		{"[2017,3],[2017,5,2]", "2017, March–May 2", "March–May 2, 2017", "Mar.–2 May 2017"},
		{"[2017,3,2],[2018,3,2]", "2017–2018, March 2", "March 2, 2017–March 2, 2018", "2 Mar. 2017–2 Mar. 2018"},
		{"[2017,3,2],[2017,3,2]", "2017, March 2", "March 2, 2017", "2 Mar. 2017"},
	}
	for _, tt := range tests {
		t.Run(tt.dates, func(t *testing.T) {
			items, err := citeproc.ParseItems(strings.NewReader(
				`[{"id": "a", "type": "article-newspaper", "title": "T", "issued": {"date-parts": [` + tt.dates + `]}}]`))
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []struct {
				name  string
				style *citeproc.Style
				want  string
			}{
				{"apa", apa, "T. (" + tt.apa + ")."},
				{"text", text, tt.text},
				{"day-first", dayFirst, tt.dayFirst},
			} {
				p, err := citeproc.NewProcessor(s.style, items, citeproc.Options{})
				if err != nil {
					t.Fatal(err)
				}
				if err := p.Nocite("*"); err != nil {
					t.Fatal(err)
				}
				if got := p.Bibliography().Format(citeproc.Text); got != s.want {
					t.Errorf("%s: got %q, want %q", s.name, got, s.want)
				}
			}
		})
	}
}

// TestProcessorFixes covers entries that citeproc rendered differently from
// citeproc-js and Pandoc, which agree on the wanted text.
func TestProcessorFixes(t *testing.T) {
	const book = `"type": "book", "title": "T", "author": [{"family": "Doe", "given": "J"}], "issued": {"date-parts": [[2020]]}`
	const chapter = `"type": "chapter", "title": "T", "container-title": "Book", "author": [{"family": "Doe", "given": "J"}], "editor": [{"family": "Roe", "given": "A"}], "issued": {"date-parts": [[2020]]}`
	const paper = `"type": "article-journal", "container-title": "J"`
	tests := []struct {
		name, style, locale, items string
		want                       []string
	}{
		{"edition 2nd", "apa", "", `[{"id": "a", ` + book + `, "edition": "2nd"}]`, []string{"Doe, J. (2020). T (2nd ed.)."}},
		{"edition 11th", "apa", "", `[{"id": "a", ` + book + `, "edition": "11th"}]`, []string{"Doe, J. (2020). T (11th ed.)."}},
		{"edition 2", "apa", "", `[{"id": "a", ` + book + `, "edition": "2"}]`, []string{"Doe, J. (2020). T (2nd ed.)."}},
		{"edition 2nd in German", "apa", "de-DE", `[{"id": "a", ` + book + `, "edition": "2nd"}]`, []string{"Doe, J. (2020). T (2. Aufl.)."}},
		{"edition with text", "modern-language-association", "", `[{"id": "a", ` + book + `, "edition": "5th ed."}]`, []string{"Doe, J. T. 5th ed., 2020."}},
		{"editor of a German item", "apa", "", `[{"id": "a", ` + chapter + `, "language": "de"}]`, []string{"Doe, J. (2020). T. In A. Roe (Ed.), Book."}},
		{"no year-suffix for names that initials tell apart", "apa", "", `[
			{"id": "a", ` + paper + `, "title": "A", "author": [{"family": "Fenner", "given": "M H"}], "issued": {"date-parts": [[2002]]}},
			{"id": "b", ` + paper + `, "title": "B", "author": [{"family": "Fenner", "given": "Martin H"}], "issued": {"date-parts": [[2010]]}},
			{"id": "c", ` + paper + `, "title": "C", "author": [{"family": "Fenner", "given": "Martin"}], "issued": {"date-parts": [[2010]]}},
			{"id": "d", ` + paper + `, "title": "D", "author": [{"family": "Fenner", "given": "Martin"}], "issued": {"date-parts": [[2010]]}}]`,
			[]string{"Fenner, M. (2010a). C. J.", "Fenner, M. (2010b). D. J.", "Fenner, M. H. (2002). A. J.", "Fenner, M. H. (2010). B. J."}},
		{"names added to the citation are not added to the entry", "chicago-author-date", "", `[
			{"id": "a", "type": "book", "title": "A", "author": [{"family": "One", "given": "A."}, {"family": "Two", "given": "A."}, {"family": "Yi", "given": "A."}, {"family": "Four", "given": "A."}, {"family": "Five", "given": "A."}, {"family": "Six", "given": "A."}, {"family": "Seven", "given": "A."}], "issued": {"date-parts": [[2020]]}},
			{"id": "b", "type": "book", "title": "B", "author": [{"family": "One", "given": "A."}, {"family": "Two", "given": "A."}, {"family": "Zhu", "given": "A."}, {"family": "Four", "given": "A."}, {"family": "Five", "given": "A."}, {"family": "Six", "given": "A."}, {"family": "Seven", "given": "A."}], "issued": {"date-parts": [[2020]]}}]`,
			[]string{"One, A., A. Two, A. Yi, et al. 2020. A.", "One, A., A. Two, A. Zhu, et al. 2020. B."}},
		{"the entry shows the names added to the citation", "chicago-author-date", "", `[
			{"id": "a", "type": "book", "title": "A", "author": [{"family": "One", "given": "A."}, {"family": "Two", "given": "A."}, {"family": "Three", "given": "A."}, {"family": "Four", "given": "A."}, {"family": "Yi", "given": "A."}, {"family": "Six", "given": "A."}, {"family": "Seven", "given": "A."}], "issued": {"date-parts": [[2020]]}},
			{"id": "b", "type": "book", "title": "B", "author": [{"family": "One", "given": "A."}, {"family": "Two", "given": "A."}, {"family": "Three", "given": "A."}, {"family": "Four", "given": "A."}, {"family": "Zhu", "given": "A."}, {"family": "Six", "given": "A."}, {"family": "Seven", "given": "A."}], "issued": {"date-parts": [[2020]]}}]`,
			[]string{"One, A., A. Two, A. Three, A. Four, A. Yi, et al. 2020. A.", "One, A., A. Two, A. Three, A. Four, A. Zhu, et al. 2020. B."}},
		{"title case after an abbreviation", "chicago-author-date", "",
			`[{"id": "a", "type": "book", "title": "Kretzoiarctos gen. nov., the oldest member. The end", "language": "en", "issued": {"date-parts": [[2012]]}}]`,
			[]string{"Kretzoiarctos Gen. Nov., the Oldest Member. The End. 2012."}},
		{"labels in French", "apa", "fr-FR", `[{"id": "a", "type": "book", "title": "T", "editor": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}}]`,
			[]string{"Doe, J. (Éd.). (2020). T."}},
		{"period after a quoted question", "chicago-author-date", "en-GB", `[{"id": "a", "type": "article-journal", "title": "Why?", "container-title": "Nature", "issued": {"date-parts": [[2020]]}}, {"id": "b", "type": "article-journal", "title": "Because", "container-title": "Nature", "issued": {"date-parts": [[2021]]}}]`,
			[]string{"‘Because’. 2021. Nature.", "‘Why?’ 2020. Nature."}},
		{"quotation marks don't count in sorting", "chicago-author-date", "en-GB", `[{"id": "a", "type": "article-journal", "title": "Overview", "container-title": "Nature", "issued": {"date-parts": [[2020]]}}, {"id": "b", "type": "article-journal", "title": "Overview (Preprint)", "container-title": "Nature", "issued": {"date-parts": [[2020]]}}]`,
			[]string{"‘Overview’. 2020. Nature.", "‘Overview (Preprint)’. 2020. Nature."}},
		{"year-suffixes by person", "chicago-author-date", "", `[
			{"id": "a", "type": "book", "title": "A", "author": [{"family": "Fenner", "given": "Martin"}], "issued": {"date-parts": [[2013]]}},
			{"id": "b", "type": "book", "title": "B", "author": [{"family": "Fenner", "given": "Martin"}], "issued": {"date-parts": [[2013]]}},
			{"id": "c", "type": "book", "title": "C", "author": [{"family": "Fenner", "given": "Martin H"}], "issued": {"date-parts": [[2013]]}},
			{"id": "d", "type": "book", "title": "D", "author": [{"family": "Fenner", "given": "Martin H"}], "issued": {"date-parts": [[2013]]}}]`,
			[]string{"Fenner, Martin. 2013a. A.", "Fenner, Martin. 2013b. B.", "Fenner, Martin H. 2013a. C.", "Fenner, Martin H. 2013b. D."}},
		{"condition on a substituted variable", "vancouver", "", `[{"id": "a", "type": "webpage", "title": "Title", "container-title": "Site", "URL": "https://example.org/", "issued": {"date-parts": [[2015]]}}]`,
			[]string{"1. Site [Internet]. 2015. Title. Available from: https://example.org/"}},
		{"title case keeps underscores", "chicago-notes-bibliography", "", `[{"id": "a", ` + paper + `, "title": "The some_data file", "author": [{"family": "Doe", "given": "J"}], "issued": {"date-parts": [[2020]]}}]`,
			[]string{"Doe, J. “The Some_data File.” J, 2020."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, err := citeproc.LoadStyle(citeproc.Styles(), tt.style)
			if err != nil {
				t.Fatal(err)
			}
			items, err := citeproc.ParseItems(strings.NewReader(tt.items))
			if err != nil {
				t.Fatal(err)
			}
			p, err := citeproc.NewProcessor(st, items, citeproc.Options{Locale: tt.locale})
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Nocite("*"); err != nil {
				t.Fatal(err)
			}
			if got, want := p.Bibliography().Format(citeproc.Text), strings.Join(tt.want, "\n"); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
