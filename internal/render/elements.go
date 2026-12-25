package render

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

// maxMacroDepth stops runaway macro recursion. The parser rejects cyclic
// macros; this is a second line of defence.
const maxMacroDepth = 50

// elements renders a sequence of rendering elements joined by delim.
func (c *ctx) elements(els []csl.Element, delim string) *Node {
	var out []*Node
	for _, el := range els {
		out = append(out, c.elementIn(el, delim))
	}
	return join(out, delim)
}

func (c *ctx) element(el csl.Element) *Node { return c.elementIn(el, "") }

// elementIn renders el inside a sequence delimited by delim: a cs:choose
// delimits its branch's children with the enclosing delimiter.
func (c *ctx) elementIn(el csl.Element, delim string) *Node {
	switch el := el.(type) {
	case *csl.Text:
		return c.text(el)
	case *csl.Number:
		return c.number(el)
	case *csl.Label:
		return c.label(el)
	case *csl.Date:
		return c.dateEl(el)
	case *csl.Names:
		return c.namesEl(el)
	case *csl.Group:
		return c.group(el)
	case *csl.Choose:
		return c.choose(el, delim)
	}
	return nil
}

// called records a variable call for group suppression.
func (c *ctx) called(found bool) {
	c.tried++
	if found {
		c.found++
	}
}

func (c *ctx) text(t *csl.Text) *Node {
	var content *Node
	switch t.Source {
	case csl.TextVariable:
		content = c.textVariable(t)
		if t.Name != "year-suffix" || content != nil {
			c.called(content != nil)
		}
		if content != nil {
			c.used(t.Name)
		}
	case csl.TextMacro:
		m := c.style.Macros[t.Name]
		if m == nil || c.macroDepth >= maxMacroDepth {
			return nil
		}
		c.macroDepth++
		content = c.suppressible(func() *Node { return c.elements(m.Children, "") })
		c.macroDepth--
	case csl.TextTerm:
		content = leaf(c.term(t.Name, t.Form, t.Plural))
		if content != nil {
			content.term = true
		}
	case csl.TextValue:
		content = c.richText(t.Value)
	}
	if content.empty() {
		return nil
	}
	if t.StripPeriods {
		stripPeriods(content)
	}
	applyCase(content, t.TextCase, c.english)
	return c.wrap(content, t.Formatting, t.Affixes, t.Display, t.Quotes)
}

// textVariable renders a variable through cs:text.
func (c *ctx) textVariable(t *csl.Text) *Node {
	name := t.Name
	var s string
	if t.Form == csl.FormShort {
		s = c.shortVariable(name)
	} else {
		s = c.variable(name)
	}
	if s == "" {
		return nil
	}
	switch name {
	case "page":
		return leaf(c.pages(s))
	case "locator":
		if c.cite.Label == "" || c.cite.Label == "page" {
			return leaf(c.pages(s))
		}
		if _, err := value.ParseNumeric(s); err == nil && strings.ContainsAny(s, "-–") {
			return c.formatNumber(name, s, csl.NumberNumeric)
		}
		return c.richText(s)
	case "URL", "DOI", "PMID", "PMCID":
		return &Node{Text: s, Verbatim: true}
	}
	if csl.VariableKindOf(name) == csl.NumberVariable && strings.ContainsAny(s, "-–") {
		// Numeric ranges get an en dash, as citeproc-js renders them.
		if _, err := value.ParseNumeric(s); err == nil {
			return c.formatNumber(name, s, csl.NumberNumeric)
		}
	}
	return c.richText(s)
}

// richText parses CSL-JSON rich-text markup and straight quotation marks
// into nodes (see quoted).
func (c *ctx) richText(s string) *Node {
	if !value.HasRichText(s) {
		return c.quoted(s)
	}
	var out []*Node
	for _, sp := range value.ParseRichText(s) {
		out = append(out, c.spanNode(sp))
	}
	return seq(out...)
}

func (c *ctx) spanNode(sp value.Span) *Node {
	var n *Node
	if sp.Format&value.NoCase != 0 {
		n = &Node{Text: apostrophes(sp.Text), NoCase: true}
	} else {
		n = c.quoted(sp.Text)
		if n == nil {
			return nil
		}
	}
	var f csl.Formatting
	if sp.Format&value.Italic != 0 {
		f.FontStyle = csl.StyleItalic
	}
	if sp.Format&value.Bold != 0 {
		f.FontWeight = csl.WeightBold
	}
	if sp.Format&value.SmallCaps != 0 {
		f.FontVariant = csl.VariantSmallCaps
	}
	switch {
	case sp.Format&value.Superscript != 0:
		f.VerticalAlign = csl.AlignSup
	case sp.Format&value.Subscript != 0:
		f.VerticalAlign = csl.AlignSub
	}
	if !f.IsZero() || sp.Format&value.NoDecor != 0 {
		return &Node{Children: []*Node{n}, Fmt: f, Flip: true, NoDecor: sp.Format&value.NoDecor != 0}
	}
	return n
}

// quoted turns straight quotation marks in field text into the locale's
// marks, as citeproc-js does: a matched pair of "…" or '…' becomes a quoted
// node (outer marks, switched to inner marks inside other quotes); an
// unmatched or in-word ' becomes ’; an unmatched " is kept.
func (c *ctx) quoted(s string) *Node {
	if !strings.ContainsAny(s, `"'“‘`) {
		return leaf(s)
	}
	rs := []rune(s)
	type mark struct {
		pos int
		r   rune
	}
	// closing maps an opening mark to its closing mark. Straight marks
	// close themselves.
	closing := map[rune]rune{'"': '"', '\'': '\'', '“': '”', '‘': '’'}
	isSpace := func(i int) bool { return i < 0 || i >= len(rs) || unicode.IsSpace(rs[i]) }
	isWord := func(i int) bool {
		return i >= 0 && i < len(rs) && (unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i]))
	}
	opener := func(i int) bool {
		return (i == 0 || isSpace(i-1) || strings.ContainsRune("([{—–-/", rs[i-1])) && !isSpace(i+1)
	}
	closer := func(i int) bool {
		return i > 0 && !isSpace(i-1) && (isSpace(i+1) || !isWord(i+1))
	}
	// pair[i] is the index of the matching mark, -1 for none.
	pair := make([]int, len(rs))
	for i := range pair {
		pair[i] = -1
	}
	var stack []mark
	for i, r := range rs {
		if r != '"' && r != '\'' && r != '“' && r != '”' && r != '‘' && r != '’' {
			continue
		}
		if (r == '\'' || r == '’') && isWord(i-1) && isWord(i+1) {
			continue // an apostrophe inside a word
		}
		if k := len(stack) - 1; k >= 0 && closing[stack[k].r] == r && closer(i) {
			pair[stack[k].pos], pair[i] = i, stack[k].pos
			stack = stack[:k]
			continue
		}
		if _, ok := closing[r]; ok && opener(i) {
			stack = append(stack, mark{pos: i, r: r})
		}
	}
	var build func(from, to int) *Node
	build = func(from, to int) *Node {
		var out []*Node
		var b strings.Builder
		flush := func() {
			if b.Len() > 0 {
				out = append(out, leaf(b.String()))
				b.Reset()
			}
		}
		for i := from; i < to; i++ {
			r := rs[i]
			switch {
			case pair[i] > i:
				flush()
				if inner := build(i+1, pair[i]); inner != nil {
					out = append(out, c.quote(inner))
				} else {
					out = append(out, c.quote(leaf("")))
				}
				i = pair[i]
			case r == '\'':
				b.WriteRune('’')
			default:
				b.WriteRune(r)
			}
		}
		flush()
		return seq(out...)
	}
	return build(0, len(rs))
}

// apostrophes replaces straight apostrophes with ’.
func apostrophes(s string) string { return strings.ReplaceAll(s, "'", "’") }

// pages formats a page range with the style's page-range-format and the
// page-range-delimiter term. Unparseable input is returned as is.
func (c *ctx) pages(s string) string {
	delim := "–"
	if d, ok := c.loc.Term("page-range-delimiter", csl.FormLong, false); ok {
		delim = d
	}
	pr, err := value.ParsePageRanges(s)
	if err != nil {
		if strings.Contains(s, `\-`) {
			return strings.ReplaceAll(s, `\-`, "-")
		}
		return wordRange.ReplaceAllString(s, "${1}"+delim+"${2}")
	}
	var b strings.Builder
	for _, p := range pr.Parts {
		switch p.Kind {
		case value.SinglePage:
			b.WriteString(p.Start.String())
		case value.PageRange:
			switch {
			case p.Start.Prefix != p.End.Prefix:
				// citeproc-js leaves ranges whose numbers have different
				// prefixes ("N110-5", "110-N6") as written.
				b.WriteString(p.Start.String() + "-" + p.End.String())
			case c.style.PageRangeFormat != "":
				b.WriteString(value.FormatRange(value.PageRangeFormat(c.style.PageRangeFormat), p.Start.String(), p.End.String(), delim))
			default:
				b.WriteString(p.Start.String() + delim + p.End.String())
			}
		case value.EscapedRange:
			b.WriteString(p.Start.String() + "-" + p.End.String())
		case value.PageComma:
			b.WriteString(", ")
		case value.PageAmpersand:
			b.WriteString(" & ")
		}
	}
	return b.String()
}

// wordRange matches a range of non-numeric pages, as in "xxv-xxviii".
var wordRange = regexp.MustCompile(`(\w)\s*-\s*(\w)`)

// stripPeriods removes periods from n's leaves.
func stripPeriods(n *Node) {
	n.leaves(func(l *Node) {
		if !l.Verbatim {
			l.Text = strings.ReplaceAll(l.Text, ".", "")
		}
	})
}

func (c *ctx) number(nu *csl.Number) *Node {
	s := c.variable(nu.Variable)
	c.called(s != "")
	if s == "" {
		return nil
	}
	c.used(nu.Variable)
	if c.sorting {
		if num, err := value.ParseNumeric(s); err == nil && len(num.Parts) > 0 {
			return leaf(numberKey(num.Parts[0].N))
		}
	}
	content := c.formatNumber(nu.Variable, s, nu.Form)
	applyCase(content, nu.TextCase, c.english)
	return c.wrap(content, nu.Formatting, nu.Affixes, nu.Display, false)
}

// formatNumber renders a number variable in a form; text that is not
// numeric is rendered as is.
func (c *ctx) formatNumber(variable, s string, form csl.NumberForm) *Node {
	num, err := value.ParseNumeric(s)
	if err != nil {
		return c.richText(s)
	}
	gender := c.loc.Gender(variable)
	var b strings.Builder
	b.WriteString(num.Prefix)
	for _, p := range num.Parts {
		switch form {
		case csl.NumberOrdinal:
			b.WriteString(itoa(p.N) + c.loc.Ordinal(p.N, gender))
		case csl.NumberLongOrdinal:
			b.WriteString(c.loc.LongOrdinal(p.N, gender))
		case csl.NumberRoman:
			b.WriteString(roman(p.N))
		default:
			b.WriteString(itoa(p.N))
		}
		switch p.Delim {
		case value.Comma:
			b.WriteString(", ")
		case value.Ampersand:
			b.WriteString(" & ")
		case value.Hyphen:
			b.WriteString("–")
		}
	}
	b.WriteString(num.Suffix)
	return leaf(b.String())
}

// roman returns n in lower-case Roman numerals; numbers outside 1–3999
// are written in digits.
func roman(n int) string {
	if n <= 0 || n >= 4000 {
		return itoa(n)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

// labelTerm returns the term name for a variable's label.
func (c *ctx) labelTerm(variable string) string {
	switch variable {
	case "locator":
		switch c.cite.Label {
		case "":
			return "page"
		case "sub-verbo":
			return "sub verbo" // the locale term's name
		}
		return c.cite.Label
	case "number-of-pages":
		return "page"
	case "number-of-volumes":
		return "volume"
	}
	return variable
}

func (c *ctx) label(l *csl.Label) *Node {
	s := c.variable(l.Variable)
	if s == "" {
		return nil
	}
	var plural bool
	switch l.Plural {
	case csl.PluralAlways:
		plural = true
	case csl.PluralNever:
	default:
		plural = c.isPlural(l.Variable, s)
	}
	t := c.term(c.labelTerm(l.Variable), l.Form, plural)
	content := leaf(t)
	if content == nil {
		return nil
	}
	if l.StripPeriods {
		stripPeriods(content)
	}
	applyCase(content, l.TextCase, c.english)
	return c.wrap(content, l.Formatting, l.Affixes, "", false)
}

// isPlural decides a contextual label's number from the variable's value.
// As in citeproc-js, "and", "&" and the locale's "and" term separate
// numbers like a comma ("213 and 235" takes "pages").
func (c *ctx) isPlural(variable, s string) bool {
	seps := []string{" and ", " & "}
	if and := c.term("and", csl.FormLong, false); and != "" && and != "and" {
		seps = append(seps, " "+and+" ")
	}
	for _, sep := range seps {
		s = strings.ReplaceAll(s, sep, ", ")
	}
	if variable == "page" || variable == "locator" && (c.cite.Label == "" || c.cite.Label == "page") {
		if pr, err := value.ParsePageRanges(s); err == nil {
			return pr.IsPlural()
		}
		return looksPlural(s)
	}
	num, err := value.ParseNumeric(s)
	if err != nil {
		return looksPlural(s)
	}
	return num.IsPlural(strings.HasPrefix(variable, "number-of-"))
}

// looksPlural reports whether a value that is not numeric reads as a
// range or list ("i–ix"): it has an unescaped hyphen, an en dash, a comma
// or an ampersand.
func looksPlural(s string) bool {
	s = strings.ReplaceAll(s, `\-`, "")
	return strings.ContainsAny(s, "-–,&")
}

func (c *ctx) group(g *csl.Group) *Node {
	content := c.suppressible(func() *Node { return c.elements(g.Children, g.Delimiter) })
	return c.wrap(content, g.Formatting, g.Affixes, g.Display, false)
}

// suppressible renders a group or macro with implicit suppression: the
// output is dropped if it called variables and all of them were empty.
// For the enclosing group, a non-empty result counts as a non-empty
// variable, and a suppressed one as an empty variable.
func (c *ctx) suppressible(render func() *Node) *Node {
	tried, found := c.tried, c.found
	c.tried, c.found = 0, 0
	content := render()
	innerTried, innerFound := c.tried, c.found
	c.tried, c.found = tried, found
	switch {
	case innerTried > 0 && innerFound == 0, content.empty():
		if innerTried > 0 {
			c.called(false)
		}
		return nil
	}
	c.called(true)
	return content
}

func (c *ctx) choose(ch *csl.Choose, delim string) *Node {
	for _, b := range ch.Branches {
		if c.matches(b) {
			return c.elements(b.Children, delim)
		}
	}
	return c.elements(ch.Else, delim)
}

// matches evaluates a cs:if or cs:else-if: each value of each condition is
// one test, combined with the branch's match.
func (c *ctx) matches(b *csl.Branch) bool {
	var tests []bool
	cond := b.Conditions
	if cond.Disambiguate != nil {
		tests = append(tests, *cond.Disambiguate == c.state().Disambiguate)
	}
	for _, v := range cond.IsNumeric {
		tests = append(tests, c.isNumeric(v))
	}
	for _, v := range cond.IsUncertainDate {
		d, ok := c.date(v)
		tests = append(tests, ok && d.Circa)
	}
	for _, v := range cond.Locator {
		label := c.cite.Label
		if label == "" {
			label = "page"
		}
		tests = append(tests, c.cite.Locator != "" && label == v)
	}
	for _, v := range cond.Positions {
		tests = append(tests, c.position(v))
	}
	for _, v := range cond.Type {
		tests = append(tests, c.item.Type() == v)
	}
	for _, v := range cond.Variable {
		tests = append(tests, c.has(v))
	}
	switch b.Match {
	case csl.MatchAny:
		for _, t := range tests {
			if t {
				return true
			}
		}
		return false
	case csl.MatchNone:
		for _, t := range tests {
			if t {
				return false
			}
		}
		return true
	}
	for _, t := range tests {
		if !t {
			return false
		}
	}
	return true
}

func (c *ctx) isNumeric(variable string) bool {
	s := c.variable(variable)
	if s == "" {
		return false
	}
	_, err := value.ParseNumeric(s)
	return err == nil
}

// position evaluates a position condition. Bibliography entries have no
// position: every test fails.
func (c *ctx) position(v string) bool {
	if c.bib {
		return false
	}
	p := c.cite.Position
	switch v {
	case "first":
		return p == First
	case "subsequent":
		return p != First
	case "ibid":
		return p == Ibid || p == IbidWithLocator
	case "ibid-with-locator":
		return p == IbidWithLocator
	case "near-note":
		return p != First && c.cite.NearNote
	}
	return false
}
