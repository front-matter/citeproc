package render

import (
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/locale"
	"github.com/front-matter/citeproc/internal/value"
)

// Item is the data the renderer reads from a CSL-JSON item. *citeproc.Item
// implements it.
type Item interface {
	ID() string
	Type() string
	// Var returns a standard or number variable, "" if unset.
	Var(name string) string
	Names(name string) []value.Name
	Date(name string) (value.Date, bool)
}

// Position is a cite's position condition (CSL "position").
type Position int

// The positions, in increasing specificity. Day 5 computes them; until
// then every cite is First.
const (
	First Position = iota
	Subsequent
	IbidWithLocator
	Ibid
)

// Cite is one item cited in a citation.
type Cite struct {
	Item     Item
	Locator  string
	Label    string // locator label; "page" if Locator is set and Label is empty
	Position Position
	NearNote bool
	// CitationNumber is the item's number in the bibliography (1-based), 0
	// if unknown.
	CitationNumber int
}

// Engine renders citations and bibliography entries for one style and
// locale. It is immutable and safe for concurrent use.
type Engine struct {
	Style  *csl.Style
	Locale *locale.Chain
}

// Citation renders a citation: each cite through the citation layout,
// joined by the layout delimiter, inside the layout's affixes and
// formatting.
func (e *Engine) Citation(cites []Cite) *Node {
	lay := e.Style.Citation.Layout
	var parts []*Node
	for i := range cites {
		c := e.newCtx(cites[i].Item, &cites[i], false)
		out := c.elements(lay.Children, "")
		if out.empty() {
			// citeproc-js's placeholder for a cite that renders nothing.
			out = leaf("[CSL STYLE ERROR: reference with no printed form.]")
		}
		parts = append(parts, out)
	}
	out := c0(e).wrap(join(parts, lay.Delimiter), lay.Formatting, lay.Affixes, "", false)
	tidy(out, e.Locale.PunctuationInQuote())
	return out
}

// Entry is a rendered bibliography entry. With second-field-align, First
// is the first child of the layout (often the citation number) and Rest
// the remainder; otherwise First is nil.
type Entry struct {
	First, Rest *Node
}

// BibEntry renders it through the bibliography layout.
func (e *Engine) BibEntry(it Item, num int) Entry {
	lay := e.Style.Bibliography.Layout
	c := e.newCtx(it, &Cite{Item: it, CitationNumber: num}, true)
	var ent Entry
	if e.Style.Bibliography.SecondFieldAlign != "" && len(lay.Children) > 1 {
		ent.First = c.elements(lay.Children[:1], "")
		rest := c.elements(lay.Children[1:], "")
		if ent.First.empty() {
			ent.First = nil
			ent.Rest = c.wrap(rest, lay.Formatting, lay.Affixes, "", false)
		} else {
			ent.First = c.wrap(ent.First, lay.Formatting, csl.Affixes{Prefix: lay.Prefix}, "", false)
			ent.Rest = c.wrap(rest, lay.Formatting, csl.Affixes{Suffix: lay.Suffix}, "", false)
		}
	} else {
		ent.Rest = c.wrap(c.elements(lay.Children, ""), lay.Formatting, lay.Affixes, "", false)
	}
	pq := e.Locale.PunctuationInQuote()
	tidy(ent.First, pq)
	tidy(ent.Rest, pq)
	return ent
}

// ctx is the state for rendering one cite or bibliography entry.
type ctx struct {
	e     *Engine
	style *csl.Style
	loc   *locale.Chain
	item  Item
	cite  *Cite
	bib   bool
	scope csl.InheritableNameOptions

	english bool
	// suppressed holds the variables a cs:substitute has rendered; they
	// render empty for the rest of the entry.
	suppressed map[string]bool
	// tried and found count the variables rendering elements called and
	// found non-empty, for group suppression.
	tried, found int
	macroDepth   int
	// subst is non-zero while a cs:substitute renders: every variable
	// rendered then is suppressed for the rest of the entry.
	subst int
	// inherit is the cs:names whose cs:name, cs:et-al and cs:label a
	// shorthand cs:names in cs:substitute inherits.
	inherit *csl.Names
}

func c0(e *Engine) *ctx { return &ctx{e: e, style: e.Style, loc: e.Locale} }

func (e *Engine) newCtx(it Item, cite *Cite, bib bool) *ctx {
	c := c0(e)
	c.item, c.cite, c.bib = it, cite, bib
	if bib {
		c.scope = e.Style.BibliographyNameOptions()
	} else {
		c.scope = e.Style.CitationNameOptions()
	}
	lang := it.Var("language")
	c.english = lang == "" || locale.IsEnglish(lang)
	if lang == "" && !locale.IsEnglish(e.Locale.Lang()) {
		c.english = false
	}
	return c
}

// term returns a locale term, "" if it is not defined.
func (c *ctx) term(name string, form csl.TermForm, plural bool) string {
	if form == "" {
		form = csl.FormLong
	}
	s, _ := c.loc.Term(name, form, plural)
	return s
}

// variable returns a standard or number variable of the cite, honouring
// the substitute suppression list and the cite's locator.
func (c *ctx) variable(name string) string {
	if c.suppressed[name] {
		return ""
	}
	switch name {
	case "locator":
		if c.cite != nil {
			return c.cite.Locator
		}
		return ""
	case "citation-number":
		if c.cite != nil && c.cite.CitationNumber > 0 {
			return itoa(c.cite.CitationNumber)
		}
		return ""
	}
	return c.item.Var(name)
}

// shortVariable returns the short form of a variable, falling back to the
// long form.
func (c *ctx) shortVariable(name string) string {
	if strings.HasSuffix(name, "-short") {
		return c.variable(name)
	}
	if s := c.variable(name + "-short"); s != "" {
		return s
	}
	return c.variable(name)
}

func (c *ctx) names(name string) []value.Name {
	if c.suppressed[name] {
		return nil
	}
	return c.item.Names(name)
}

func (c *ctx) date(name string) (value.Date, bool) {
	if c.suppressed[name] {
		return value.Date{}, false
	}
	d, ok := c.item.Date(name)
	if !ok || d.IsZero() {
		return value.Date{}, false
	}
	return d, true
}

// has reports whether a variable of any kind is set.
func (c *ctx) has(name string) bool {
	switch csl.VariableKindOf(name) {
	case csl.NameVariable:
		return len(c.names(name)) > 0
	case csl.DateVariable:
		_, ok := c.date(name)
		return ok
	}
	return c.variable(name) != ""
}

// used records that a variable rendered; inside cs:substitute it is then
// suppressed.
func (c *ctx) used(name string) {
	if c.subst > 0 {
		c.suppress(name)
	}
}

func (c *ctx) suppress(name string) {
	if c.suppressed == nil {
		c.suppressed = map[string]bool{}
	}
	c.suppressed[name] = true
}

// wrap applies, from the inside out, quotes, formatting, affixes and
// display to content; it returns nil for empty content.
func (c *ctx) wrap(content *Node, f csl.Formatting, a csl.Affixes, d csl.Display, quotes bool) *Node {
	if content.empty() {
		return nil
	}
	n := content
	if quotes {
		n = c.quote(n)
	}
	if !f.IsZero() {
		n = &Node{Children: []*Node{n}, Fmt: f}
	}
	if a.Prefix != "" || a.Suffix != "" {
		n = seq(leaf(a.Prefix), n, leaf(a.Suffix))
		if a.Prefix != "" && a.Suffix == "" || a.Prefix == "" && a.Suffix != "" {
			// seq may return the only child; keep a container so display
			// wraps the affixes too.
			n = &Node{Children: []*Node{n}}
		}
	}
	if d != "" {
		n = &Node{Children: []*Node{n}, Display: d}
	}
	return n
}

// quote surrounds n with the locale's quotation marks. Quotation marks
// already inside n switch between the outer and inner forms.
func (c *ctx) quote(n *Node) *Node {
	outer := [2]string{c.quoteMark("open-quote", "“"), c.quoteMark("close-quote", "”")}
	inner := [2]string{c.quoteMark("open-inner-quote", "‘"), c.quoteMark("close-inner-quote", "’")}
	n.leaves(func(l *Node) {
		if l.Quote == 0 {
			return
		}
		k := l.Quote - 1
		if l.Text == outer[k] {
			l.Text = inner[k]
		} else {
			l.Text = outer[k]
		}
	})
	return &Node{Children: []*Node{{Text: outer[0], Quote: 1}, n, {Text: outer[1], Quote: 2}}}
}

func (c *ctx) quoteMark(term, def string) string {
	if s := c.term(term, csl.FormLong, false); s != "" {
		return s
	}
	return def
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
