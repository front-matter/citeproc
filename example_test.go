package citeproc_test

import (
	"fmt"
	"strings"

	"github.com/front-matter/citeproc"
)

// exampleItems are synthetic CSL-JSON items shared by the examples.
const exampleItems = `[
  {"id": "doe2020", "type": "book", "title": "A book", "publisher": "Acme",
   "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}},
  {"id": "roe1999", "type": "article-journal", "title": "An article",
   "container-title": "Journal", "volume": "4", "page": "1-9",
   "author": [{"family": "Roe", "given": "Rick"}], "issued": {"date-parts": [[1999]]}}
]`

// newExampleProcessor returns an APA processor for exampleItems.
func newExampleProcessor(opts citeproc.Options) *citeproc.Processor {
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		panic(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(exampleItems))
	if err != nil {
		panic(err)
	}
	p, err := citeproc.NewProcessor(st, items, opts)
	if err != nil {
		panic(err)
	}
	return p
}

// A citation with several cites; APA sorts them.
func ExampleProcessor_Cite() {
	p := newExampleProcessor(citeproc.Options{})
	c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{
		{Key: "roe1999", Prefix: "see "},
		{Key: "doe2020", Locator: "12"},
	}})
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Format(citeproc.Text))
	// Output:
	// (Doe, 2020, p. 12; see Roe, 1999)
}

// Unknown keys don't fail a citation: they are left out and reported.
func ExampleRenderedCitation_Missing() {
	p := newExampleProcessor(citeproc.Options{})
	c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: "doe2020"}, {Key: "nope"}}})
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Format(citeproc.Text), c.Missing)
	// Output:
	// (Doe, 2020) [nope]
}

// A narrative (in-text) citation puts the author outside the parentheses.
func ExampleCitation_narrative() {
	p := newExampleProcessor(citeproc.Options{})
	c, err := p.Cite(citeproc.Citation{
		Narrative: true,
		Items:     []citeproc.CitationItem{{Key: "doe2020", Locator: "12"}},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Format(citeproc.Text))
	// Output:
	// Doe (2020, p. 12)
}

// ParseLocator reads the label with the output locale's terms.
func ExampleProcessor_ParseLocator() {
	p := newExampleProcessor(citeproc.Options{Locale: "de-DE"})
	label, locator, suffix := p.ParseLocator("Kap. 3, Hervorhebung hinzugefügt")
	fmt.Printf("%q %q %q\n", label, locator, suffix)
	// Output:
	// "chapter" "3" ", Hervorhebung hinzugefügt"
}

// CiteLink links each cite to its bibliography entry in HTML output.
func ExampleOptions_citeLink() {
	p := newExampleProcessor(citeproc.Options{
		CiteLink: func(key string) string { return "#ref-" + key },
	})
	c, err := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{{Key: "doe2020"}, {Key: "roe1999"}}})
	if err != nil {
		panic(err)
	}
	fmt.Println(c.Format(citeproc.HTML))
	// Output:
	// (<a href="#ref-doe2020" role="doc-biblioref">Doe, 2020</a>; <a href="#ref-roe1999" role="doc-biblioref">Roe, 1999</a>)
}

// Only cited items appear in the bibliography; Nocite adds others.
func ExampleProcessor_Nocite() {
	p := newExampleProcessor(citeproc.Options{})
	if err := p.Nocite("*"); err != nil {
		panic(err)
	}
	for _, e := range p.Bibliography().Entries {
		fmt.Println(e.Format(citeproc.Text))
	}
	// Output:
	// Doe, J. (2020). A book. Acme.
	// Roe, R. (1999). An article. Journal, 4, 1–9.
}
