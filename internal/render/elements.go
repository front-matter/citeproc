package render

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/locale"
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
	applyCase(content, t.TextCase, c.english || (t.Source == csl.TextTerm && c.englishTerms()), c.special)
	affixes := t.Affixes
	if t.Source == csl.TextVariable && content.Link != "" && t.Name == "DOI" && doiResolver(affixes.Prefix) {
		// "https://doi.org/" before a DOI is part of its link.
		content.Text = affixes.Prefix + content.Text
		affixes.Prefix = ""
	}
	return c.wrap(content, t.Formatting, affixes, t.Display, t.Quotes)
}

// doiResolver reports whether a prefix is a DOI resolver URL.
func doiResolver(p string) bool {
	for _, r := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "http://dx.doi.org/"} {
		if p == r {
			return true
		}
	}
	return false
}

// identifierLink returns the href of a URL, DOI, PMID or PMCID value, for
// Engine.LinkURLs.
func identifierLink(name, s string) string {
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	switch name {
	case "DOI":
		return "https://doi.org/" + s
	case "PMID":
		return "https://www.ncbi.nlm.nih.gov/pubmed/" + s
	case "PMCID":
		return "https://www.ncbi.nlm.nih.gov/pmc/articles/" + s
	}
	return ""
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
		return c.numberText(s)
	case "URL", "DOI", "PMID", "PMCID":
		n := &Node{Text: s, Verbatim: true}
		if c.e != nil && c.e.LinkURLs {
			n.Link = identifierLink(name, s)
		}
		return n
	}
	if csl.VariableKindOf(name) == csl.NumberVariable && strings.ContainsAny(s, "-–") {
		// Numeric ranges get an en dash, as citeproc-js renders them.
		if _, err := value.ParseNumeric(s); err == nil {
			return c.formatNumber(name, s, csl.NumberNumeric)
		}
		return c.numberText(s)
	}
	return c.richText(s)
}

// numberText renders the text of a number variable that is not numeric. An
// escaped hyphen ("\-"), which is never that of a range, is a hyphen.
func (c *ctx) numberText(s string) *Node {
	return c.richText(strings.ReplaceAll(s, `\-`, "-"))
}

// richText parses CSL-JSON rich-text markup and straight quotation marks
// into nodes (see quoted). Quotation marks pair across tags ("'<i>T</i>'"),
// but a pair that would cross a tag's boundary stays text.
func (c *ctx) richText(s string) *Node {
	s = narrowSpaces(s)
	if !value.HasRichText(s) {
		return c.quoted(s)
	}
	var rs []rune
	var nocase []bool
	var marks []richMark
	var walk func(ns []value.RichNode, nc bool)
	walk = func(ns []value.RichNode, nc bool) {
		for _, n := range ns {
			if n.Format == 0 {
				for _, r := range n.Text {
					rs = append(rs, r)
					nocase = append(nocase, nc)
				}
				continue
			}
			marks = append(marks, richMark{pos: len(rs), open: true, format: n.Format})
			walk(n.Children, nc || n.Format&value.NoCase != 0)
			marks = append(marks, richMark{pos: len(rs), format: n.Format})
		}
	}
	walk(value.ParseRichTree(s), false)
	return c.markup(rs, nocase, marks)
}

// narrowSpacer puts a narrow no-break space before ":;?!»" and after
// "«" where text has a plain space, as citeproc-js does for all text
// (French typography: "« Titre »").
var narrowSpacer = strings.NewReplacer(" :", "\u202f:", " ;", "\u202f;", " ?", "\u202f?", " !", "\u202f!", " »", "\u202f»", "« ", "«\u202f")

func narrowSpaces(s string) string {
	if !strings.ContainsAny(s, ":;?!»«") {
		return s
	}
	return narrowSpacer.Replace(s)
}

// richMark is a rich-text tag opening or closing before rune pos.
type richMark struct {
	pos    int
	open   bool
	format value.Format
}

// tagNode wraps n in the formatting of a rich-text tag.
func tagNode(n *Node, format value.Format) *Node {
	var f csl.Formatting
	if format&value.Italic != 0 {
		f.FontStyle = csl.StyleItalic
	}
	if format&value.Bold != 0 {
		f.FontWeight = csl.WeightBold
	}
	if format&value.SmallCaps != 0 {
		f.FontVariant = csl.VariantSmallCaps
	}
	switch {
	case format&value.Superscript != 0:
		f.VerticalAlign = csl.AlignSup
	case format&value.Subscript != 0:
		f.VerticalAlign = csl.AlignSub
	}
	if !f.IsZero() || format&value.NoDecor != 0 {
		n = &Node{Children: []*Node{n}, Fmt: f, Flip: true, NoDecor: format&value.NoDecor != 0}
	}
	if format&value.NoCase != 0 {
		n = &Node{Children: []*Node{n}, NoCaseSpan: true}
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
	return c.markup([]rune(s), nil, nil)
}

// markup builds nodes from text with rich-text tags (marks, before rune
// positions) and pairs its quotation marks, also inside nocase spans, as
// citeproc-js does. Runes marked nocase keep their case.
func (c *ctx) markup(rs []rune, nocase []bool, marks []richMark) *Node {
	type mark struct {
		pos int
		r   rune
	}
	// closing maps an opening mark to its closing mark. Straight marks
	// close themselves.
	closing := map[rune]rune{'"': '"', '\'': '\'', '“': '”', '‘': '’'}
	if c.straightQuotes {
		closing = map[rune]rune{'"': '"', '\'': '\''}
	}
	isSpace := func(i int) bool { return i < 0 || i >= len(rs) || unicode.IsSpace(rs[i]) }
	isWord := func(i int) bool {
		return i >= 0 && i < len(rs) && (unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i]))
	}
	opener := func(i int) bool {
		// An opening mark may follow another ("“‘Amazing’…").
		return (i == 0 || isSpace(i-1) || strings.ContainsRune("([{—–-/\"'“‘", rs[i-1])) && !isSpace(i+1)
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
		// An empty pair, as in "l'''", is not a quotation.
		if k := len(stack) - 1; k >= 0 && closing[stack[k].r] == r && closer(i) && i > stack[k].pos+1 {
			pair[stack[k].pos], pair[i] = i, stack[k].pos
			stack = stack[:k]
			continue
		}
		if _, ok := closing[r]; ok && opener(i) {
			stack = append(stack, mark{pos: i, r: r})
		}
	}
	if len(marks) > 0 {
		// A pair must open and close inside the same tag.
		encl := make([]int, len(rs))
		var stack []int
		m := 0
		for i := range rs {
			for ; m < len(marks) && marks[m].pos <= i; m++ {
				if marks[m].open {
					stack = append(stack, m)
				} else {
					stack = stack[:len(stack)-1]
				}
			}
			encl[i] = -1
			if len(stack) > 0 {
				encl[i] = stack[len(stack)-1]
			}
		}
		for i, j := range pair {
			if j > i && encl[i] != encl[j] {
				pair[i], pair[j] = -1, -1
			}
		}
	}

	type frame struct {
		format value.Format
		quote  bool
		nocase bool
		kids   []*Node
		buf    strings.Builder
	}
	frames := []*frame{{}}
	top := func() *frame { return frames[len(frames)-1] }
	flush := func() {
		f := top()
		if f.buf.Len() > 0 {
			f.kids = append(f.kids, &Node{Text: f.buf.String(), NoCase: f.nocase})
			f.buf.Reset()
		}
	}
	pop := func() *frame {
		flush()
		f := top()
		frames = frames[:len(frames)-1]
		return f
	}
	// citeproc-js's text-case transforms skip these tags.
	const protected = value.NoCase | value.SmallCaps | value.Superscript | value.Subscript | value.NoDecor
	m := 0
	doMarks := func(pos int) {
		for ; m < len(marks) && marks[m].pos <= pos; m++ {
			if marks[m].open {
				flush()
				parent := top()
				frames = append(frames, &frame{format: marks[m].format, nocase: parent.nocase || marks[m].format&protected != 0})
				continue
			}
			f := pop()
			if n := seq(f.kids...); n != nil {
				top().kids = append(top().kids, tagNode(n, f.format))
			}
		}
	}
	for i, r := range rs {
		doMarks(i)
		switch {
		case pair[i] > i:
			flush()
			frames = append(frames, &frame{quote: true, nocase: top().nocase})
		case pair[i] >= 0:
			f := pop()
			inner := seq(f.kids...)
			if inner == nil {
				inner = leaf("")
			}
			top().kids = append(top().kids, c.quote(inner))
		case r == '\'':
			top().buf.WriteRune('’')
		default:
			top().buf.WriteRune(r)
		}
	}
	doMarks(len(rs))
	return seq(pop().kids...)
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
		var b strings.Builder
		last := 0
		for _, m := range prefixedRange.FindAllStringSubmatchIndex(s, -1) {
			b.WriteString(wordRanges(s[last:m[0]], delim))
			part := func(k int) string {
				if m[k] < 0 {
					return ""
				}
				return s[m[k]:m[k+1]]
			}
			pa, na, pb, nb := part(2), part(4), part(6), part(8)
			switch {
			case pa != pb:
				// Different prefixes ("123N110 - N5", "456K200 - 99"):
				// left as written, as citeproc-js does.
				b.WriteString(pa + na + "-" + pb + nb)
			case pa != "" && c.style.PageRangeFormat != "":
				// One prefix on both ("8n11564-8n1568"): a range of the
				// numbers after it.
				b.WriteString(pa + value.FormatRange(value.PageRangeFormat(c.style.PageRangeFormat), na, nb, delim))
			default:
				b.WriteString(pa + na + delim + pb + nb)
			}
			last = m[1]
		}
		b.WriteString(wordRanges(s[last:], delim))
		return b.String()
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
			b.WriteString(" " + c.ampersand() + " ")
		}
	}
	return b.String()
}

// labelledNumber renders a number variable whose later parts start with
// a label, as citeproc-js does: "7, p. 3-8" as an ordinal is "7th,
// pp. 3–8". The label becomes the locale's short term, plural for a range
// or list; the numbers after it stay cardinal. It returns nil unless
// every part is a number or a known label and a number.
func (c *ctx) labelledNumber(variable, s string, form csl.NumberForm) *Node {
	parts := strings.Split(s, ", ")
	if len(parts) < 2 {
		return nil
	}
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString(", ")
		}
		abbr, rest, ok := strings.Cut(p, ". ")
		term := csl.LocatorAbbrevs[abbr]
		if !ok || i == 0 || term == "" {
			if _, err := value.ParseNumeric(p); err != nil {
				return nil
			}
			b.WriteString(Plain(c.formatNumber(variable, p, form)))
			continue
		}
		num, err := value.ParseNumeric(rest)
		if err != nil {
			return nil
		}
		plural := len(num.Parts) > 1
		label := c.term(term, csl.FormShort, plural)
		if label == "" {
			return nil
		}
		b.WriteString(label + " " + Plain(c.formatNumber(variable, rest, csl.NumberNumeric)))
	}
	return leaf(b.String())
}

// ampersand returns the locale's symbol "and" term, which replaces "&"
// between numbers. As in citeproc-js, a symbol term equal to the long
// form counts as undefined (locale fallback fills in every form).
func (c *ctx) ampersand() string {
	sym := c.term("and", csl.FormSymbol, false)
	if sym == "" || sym == c.term("and", csl.FormLong, false) {
		return "&"
	}
	return sym
}

// wordRange matches a range of non-numeric pages, as in "xxv-xxviii".
// prefixedRange matches a range of numbers with prefixes ending in a
// letter ("123N110 - N5", "8n11564-8n1568").
var prefixedRange = regexp.MustCompile(`(\S*?[A-Za-z])?(\d+)\s*[-–]\s*(\S*?[A-Za-z])?(\d+)\b`)

var wordRange = regexp.MustCompile(`(\w+)\s*-\s*(\w+)`)

// wordRanges puts delim between numbers or roman numerals joined by a
// hyphen ("i-ix"), but not between words ("Michaelson-Morely"), as
// citeproc-js does.
func wordRanges(s, delim string) string {
	numberish := func(w string) bool {
		return strings.ContainsAny(w, "0123456789") || romanNumeral(w)
	}
	return wordRange.ReplaceAllStringFunc(s, func(m string) string {
		r := wordRange.FindStringSubmatch(m)
		if !numberish(r[1]) || !numberish(r[2]) {
			return m
		}
		return r[1] + delim + r[2]
	})
}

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
	applyCase(content, nu.TextCase, c.english, c.special)
	return c.wrap(content, nu.Formatting, nu.Affixes, nu.Display, false)
}

// formatNumber renders a number variable in a form; text that is not
// numeric is rendered as is.
func (c *ctx) formatNumber(variable, s string, form csl.NumberForm) *Node {
	num, err := value.ParseNumeric(s)
	if err != nil {
		if n := c.labelledNumber(variable, s, form); n != nil {
			return n
		}
		return c.numberText(s)
	}
	gender := c.loc.Gender(variable)
	var b strings.Builder
	b.WriteString(num.Prefix)
	for i, p := range num.Parts {
		switch form {
		case csl.NumberOrdinal:
			b.WriteString(itoa(p.N) + c.loc.Ordinal(p.N, gender))
		case csl.NumberLongOrdinal:
			b.WriteString(c.loc.LongOrdinal(p.N, gender))
		case csl.NumberRoman:
			b.WriteString(roman(p.N))
		default:
			b.WriteString(num.Zeros(i) + itoa(p.N))
		}
		switch p.Delim {
		case value.Comma:
			b.WriteString(", ")
		case value.Ampersand:
			b.WriteString(" " + c.ampersand() + " ")
		case value.Hyphen:
			b.WriteString(num.RangeDelimiter())
		}
	}
	if form != csl.NumberOrdinal && form != csl.NumberLongOrdinal || !c.ordinalEnding(num, gender) {
		b.WriteString(num.Suffix)
	}
	return leaf(b.String())
}

// ordinalEnding reports whether the suffix of num is the ending of an
// ordinal, in English or the output locale: "2nd" as an ordinal is "2nd",
// not "2ndnd".
func (c *ctx) ordinalEnding(num value.Numeric, gender csl.Gender) bool {
	n := num.Parts[len(num.Parts)-1].N
	return num.Suffix != "" &&
		(strings.EqualFold(num.Suffix, englishOrdinal(n)) || num.Suffix == c.loc.Ordinal(n, gender))
}

// englishOrdinal returns the ending of n as an English ordinal.
func englishOrdinal(n int) string {
	if n%100 >= 11 && n%100 <= 13 {
		return "th"
	}
	switch n % 10 {
	case 1:
		return "st"
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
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
		if c.cite.Label == "" {
			return "page"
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
	s := c.labelled(l.Variable)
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
	applyCase(content, l.TextCase, true, c.special) // labels take title case in every language
	return c.wrap(content, l.Formatting, l.Affixes, "", false)
}

// englishTerms reports whether the terms of the locale are English. They
// take title case even if the item is in another language.
func (c *ctx) englishTerms() bool { return locale.IsEnglish(c.loc.Lang()) }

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
// or an ampersand. Text with words in it ("1, fol. 186, 8 April 1544") is
// not a list of numbers and reads as singular, as in citeproc-js.
func looksPlural(s string) bool {
	s = strings.ReplaceAll(s, `\-`, "")
	if m := identifierPrefix.FindStringSubmatch(s); m != nil && !romanLower(m[1]) {
		return false
	}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) > 1 && !romanNumeral(w) {
			return false
		}
	}
	return strings.ContainsAny(s, "-–,&")
}

// identifierPrefix matches the start of an identifier such as "A-1" or
// "MD-2024-1", which is not a range unless it starts with a page in roman
// numerals ("iv-6").
var identifierPrefix = regexp.MustCompile(`^\s*(\pL+)[-–]\d`)

// romanLower reports whether w is written in lower-case roman numeral letters.
func romanLower(w string) bool { return strings.Trim(w, "ivxlcdm") == "" }

// romanNumeral reports whether w is written in roman numeral letters.
func romanNumeral(w string) bool {
	return strings.Trim(strings.ToLower(w), "ivxlcdm") == ""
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
		on := false
		if c.disambiguated < c.state().Disambiguate {
			c.disambiguated++
			on = true
		}
		if !*cond.Disambiguate {
			on = c.state().Disambiguate > 0
		}
		tests = append(tests, *cond.Disambiguate == on)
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
		// As in citeproc-js, a condition sees the variables that
		// cs:substitute has rendered; only their output is suppressed.
		tests = append(tests, c.set(v))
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
