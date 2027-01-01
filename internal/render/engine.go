package render

import (
	"slices"
	"strings"
	"sync"
	"unicode"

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
	Prefix   string
	Suffix   string
	Position Position
	NearNote bool
	// FixPosition and FixNearNote, if set, override the computed position
	// and near-note, as citeproc-js's citationItems "position" and
	// "near-note" do.
	FixPosition *Position
	FixNearNote *bool
	// FirstNote is the note number of the item's first citation, 0 if
	// unknown.
	FirstNote int
	// CitationNumber is the item's number in the bibliography (1-based), 0
	// if unknown.
	CitationNumber int
	// SuppressAuthor drops the first cs:names output (narrative "2000");
	// AuthorOnly keeps only it ("Doe").
	SuppressAuthor, AuthorOnly bool
	// State is the item's disambiguation state, shared by all its cites;
	// nil for none.
	State *ItemState
	// run orders the cite's part of the citation: cites are sorted within
	// a run only (see assignRuns).
	run int
}

// affixed reports whether the cite has a prefix or suffix.
func (c *Cite) affixed() bool { return c.Prefix != "" || c.Suffix != "" }

// ItemState is an item's disambiguation state.
type ItemState struct {
	// AddNames is the number of names a citation shows beyond
	// et-al-use-first.
	AddNames int
	// Names is the number of names a citation shows with AddNames. The
	// bibliography entry, which may show more anyway, shows at least these.
	Names int
	// Given maps a name's position in the first name list to its given
	// name expansion: 1 for initials, 2 for the full given name.
	Given map[int]int
	// GivenAll, if above 0, expands every name to at least that level
	// (used to try out expansions without building a map).
	GivenAll int
	// Disambiguate is how many disambiguate="true" conditions are true,
	// counted in the order a render meets them, as in citeproc-js: they
	// are turned on one at a time until the cites differ.
	Disambiguate int
	// YearSuffix is the item's year-suffix, 1 for "a"; 0 for none.
	YearSuffix int
}

// yearSuffix returns the letters for a year-suffix number: 1 → "a",
// 26 → "z", 27 → "aa".
func yearSuffix(n int) string {
	var b []byte
	for n > 0 {
		n--
		b = append([]byte{byte('a' + n%26)}, b...)
		n /= 26
	}
	return string(b)
}

// Engine renders citations and bibliography entries for one style and
// locale. It is immutable and safe for concurrent use.
type Engine struct {
	Style  *csl.Style
	Locale *locale.Chain
	// CiteLink, if set, returns the href each cite links to in HTML
	// ("" for no link).
	CiteLink func(Item) string
	// PandocCites follows Pandoc's citeproc where it differs from
	// citeproc-js in sorting cites and in narrative citations (see
	// citeproc.Options).
	PandocCites bool
	// LinkURLs makes URL, DOI, PMID and PMCID values links in HTML output.
	LinkURLs bool
	// Trace makes Process fill in Result.Trace (test-suite runner only).
	Trace bool

	once     sync.Once
	implicit bool // the style never renders year-suffix itself
	numeric  bool // the style renders citation-number

	dateMacros map[string]bool // memo of rendersDate
}

// implicitYearSuffix reports whether year-suffixes are appended to the
// first rendered year, because the style has no cs:text
// variable="year-suffix".
func (e *Engine) implicitYearSuffix() bool {
	e.scan()
	return e.implicit
}

// numericStyle reports whether the style renders citation-number, which
// citeproc-js calls a numeric style.
func (e *Engine) numericStyle() bool {
	e.scan()
	return e.numeric
}

// scan records which special variables the style renders.
func (e *Engine) scan() {
	e.once.Do(func() {
		uses := false
		check := func(el csl.Element) bool {
			if t, ok := el.(*csl.Text); ok && t.Source == csl.TextVariable {
				switch t.Name {
				case "year-suffix", "citation-label":
					uses = true
				case "citation-number":
					e.numeric = true
				}
			}
			return true
		}
		for _, m := range e.Style.Macros {
			csl.Walk(m.Children, check)
		}
		if e.Style.Citation != nil {
			csl.Walk(e.Style.Citation.Layout.Children, check)
		}
		if e.Style.Bibliography != nil {
			csl.Walk(e.Style.Bibliography.Layout.Children, check)
		}
		e.implicit = !uses
	})
}

// Citation renders a single citation on its own: no positions,
// disambiguation or bibliography numbering beyond what cites carry. Use
// Process for a document.
func (e *Engine) Citation(cites []Cite) *Node {
	ptrs := make([]*Cite, len(cites))
	for i := range cites {
		ptrs[i] = &cites[i]
	}
	return e.renderCitation(ptrs, nil)
}

// Entry is a rendered bibliography entry. With second-field-align, First
// is the first child of the layout (often the citation number) and Rest
// the remainder; otherwise First is nil.
type Entry struct {
	First, Rest *Node
}

// BibEntry renders it on its own through the bibliography layout.
func (e *Engine) BibEntry(it Item, num int) Entry {
	ent := e.bibEntry(e.newCtx(it, &Cite{Item: it, CitationNumber: num}, true))
	pq := e.Locale.PunctuationInQuote()
	tidyEntry(ent, pq)
	return ent
}

// tidyEntry fixes an entry's punctuation. With second-field-align, as in
// citeproc-js, the right-inline part loses its trailing white space (a
// last ". " suffix); an entry that isn't split keeps it.
func tidyEntry(ent Entry, pq bool) {
	tidy(ent.First, pq)
	tidy(ent.Rest, pq)
	if ent.First != nil && ent.Rest != nil {
		trimTrailingSpace(ent.Rest)
	}
	if ent.First == nil {
		hoistLeadingSpace(ent.Rest)
	}
}

// trimTrailingSpace trims trailing spaces from n's last non-empty leaf.
func trimTrailingSpace(n *Node) {
	var last *Node
	n.leaves(func(l *Node) {
		if l.Text != "" {
			last = l
		}
	})
	if last != nil && !last.Verbatim {
		last.Text = strings.TrimRight(last.Text, " ")
	}
}

// hoistLeadingSpace moves a space that starts an entry's first display
// block out of the block, as citeproc-js does when the block is first in
// the entry: "<div class="csl-entry"> <div class="csl-left-margin">N.d."
// (bugreports_NoCaseEscape).
func hoistLeadingSpace(n *Node) {
	for n != nil && n.Display == "" {
		var next *Node
		for i, c := range n.Children {
			if c.empty() {
				continue
			}
			if c.Display != "" {
				if l := firstLeaf(c); l != nil && !l.Verbatim && strings.HasPrefix(l.Text, " ") {
					l.Text = strings.TrimLeft(l.Text, " ")
					n.Children = append(n.Children[:i:i], append([]*Node{leaf(" ")}, n.Children[i:]...)...)
				}
				return
			}
			next = c
			break
		}
		if next == nil || next.Children == nil {
			return
		}
		n = next
	}
}

// firstLeaf returns n's first non-empty leaf.
func firstLeaf(n *Node) *Node {
	var first *Node
	n.leaves(func(l *Node) {
		if first == nil && l.Text != "" {
			first = l
		}
	})
	return first
}

// bibEntry renders c's item through the bibliography layout, without
// tidying punctuation (subsequent-author-substitute changes the tree
// first).
func (e *Engine) bibEntry(c *ctx) Entry {
	lay := e.Style.Bibliography.Layout
	var ent Entry
	if e.Style.Bibliography.SecondFieldAlign != "" && len(lay.Children) > 1 {
		ent.First = c.elements(lay.Children[:1], "")
		rest := c.elements(lay.Children[1:], "")
		if ent.First.empty() {
			ent.First = nil
			ent.Rest = c.wrap(rest, lay.Formatting, lay.Affixes, "", false)
		} else {
			ent.First = c.wrap(ent.First, lay.Formatting, csl.Affixes{Prefix: lay.Prefix}, "", false)
			ent.Rest = c.layoutSuffix(rest, lay.Formatting, csl.Affixes{Suffix: lay.Suffix})
		}
	} else {
		ent.Rest = c.layoutSuffix(c.elements(lay.Children, ""), lay.Formatting, lay.Affixes)
	}
	return ent
}

// layoutSuffix wraps a bibliography entry in the layout's formatting and
// affixes. As citeproc-js does, a suffix goes inside the entry's last
// display element, if the entry ends with one.
func (c *ctx) layoutSuffix(n *Node, f csl.Formatting, a csl.Affixes) *Node {
	if a.Suffix == "" || n.empty() {
		return c.wrap(n, f, a, "", false)
	}
	last := n
	for last.Display == "" {
		var next *Node
		for i := len(last.Children) - 1; i >= 0; i-- {
			if !last.Children[i].empty() {
				next = last.Children[i]
				break
			}
		}
		if next == nil {
			return c.wrap(n, f, a, "", false)
		}
		last = next
	}
	last.Children = append(last.Children, leaf(a.Suffix))
	return c.wrap(n, f, csl.Affixes{Prefix: a.Prefix}, "", false)
}

// ctx is the state for rendering one cite or bibliography entry.
type ctx struct {
	// disambiguated counts the disambiguate="true" conditions made
	// true so far in this render (ItemState.Disambiguate).
	disambiguated int
	e             *Engine
	style         *csl.Style
	loc           *locale.Chain
	item          Item
	cite          *Cite
	bib           bool
	scope         csl.InheritableNameOptions

	english bool
	// special holds the item language's case mappings, nil for the
	// default ones.
	special unicode.SpecialCase
	// straightQuotes makes quoted pair only straight quotation marks, as
	// citeproc-js does in cite affixes; curly marks stay as typed.
	straightQuotes bool
	// suppressed holds the variables a cs:substitute has rendered; they
	// render empty for the rest of the entry.
	suppressed map[string]bool
	// tried and found count the variables rendering elements called and
	// found non-empty, for group suppression.
	tried, found int
	macroDepth   int
	// subst is non-zero while a cs:substitute renders: every variable
	// rendered then is suppressed for the rest of the entry.
	subst     int
	substUsed []string // the variables rendered in it so far

	// sorting renders a sort key: names family first, dates and numbers
	// as fixed-width keys. sortKey holds the key's names overrides.
	sorting bool
	// ambiguity renders a cite for ambiguity checks: as in citeproc-js,
	// the accessed date doesn't tell items apart.
	ambiguity bool
	sortKey   *csl.SortKey
	// suffixDone records that the implicit year-suffix was written.
	suffixDone bool
	// namesDepth tracks nested cs:names (through cs:substitute); the
	// outermost one's output is captured in firstNames.
	namesDepth int
	namesSeen  bool
	firstNames *Node
	// nameNodes are the nodes of the names of the first name list, and
	// nameRecs the names they render (for disambiguation).
	nameNodes []*Node
	nameRecs  []nameRec
	recording bool
	// firstList is the first name list without its label, for
	// subsequent-author-substitute.
	firstList *Node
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
	if p, _, _ := strings.Cut(strings.ToLower(lang), "-"); p == "tr" || p == "az" {
		c.special = unicode.TurkishCase
	}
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
	case "year-suffix":
		if st := c.state(); st.YearSuffix > 0 {
			return yearSuffix(st.YearSuffix)
		}
		return ""
	case "citation-label":
		// As citeproc-js, a missing label is generated, and the
		// year-suffix goes on the label rather than on the date.
		label := c.item.Var(name)
		if label == "" {
			label = c.citationLabel()
		}
		if st := c.state(); st.YearSuffix > 0 {
			label += yearSuffix(st.YearSuffix)
			c.suffixDone = true
		}
		return label
	case "first-reference-note-number":
		if c.cite != nil && c.cite.FirstNote > 0 && !c.bib {
			return itoa(c.cite.FirstNote)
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

// noState is the state of cites without one. It is shared between
// goroutines, so it must never be written: only the disambiguation pass
// writes state, and it writes Cite.State directly.
var noState ItemState

// state returns the cite's disambiguation state (never nil) for reading.
func (c *ctx) state() *ItemState {
	if c.cite == nil || c.cite.State == nil {
		return &noState
	}
	return c.cite.State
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
	if c.ambiguity && name == "accessed" {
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

// set is has without regard to the variables that are suppressed.
func (c *ctx) set(name string) bool {
	saved := c.suppressed
	c.suppressed = nil
	defer func() { c.suppressed = saved }()
	return c.has(name)
}

// used records that a variable rendered; inside cs:substitute it is then
// suppressed, but for its label (see labelled).
func (c *ctx) used(name string) {
	if c.subst > 0 {
		c.suppress(name)
		c.substUsed = append(c.substUsed, name)
	}
}

// labelled returns the value of the variable that a cs:label is for. In
// the cs:substitute that rendered the variable it still has one, so that
// the label follows its number: "2nd ed.".
func (c *ctx) labelled(name string) string {
	if c.suppressed[name] && slices.Contains(c.substUsed, name) {
		return c.item.Var(name)
	}
	return c.variable(name)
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
	if c.sorting {
		return `"` // sortText drops it, but would keep ’ as an apostrophe
	}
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
