package render

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

// nameOpts are cs:name's options with the schema defaults applied.
type nameOpts struct {
	and                   csl.NameAnd
	delimPrecedesEtAl     csl.DelimiterRule
	delimPrecedesLast     csl.DelimiterRule
	etAlMin, etAlUseFirst int
	etAlUseLast           bool
	initialize            bool
	initializeWith        *string
	sortOrder             csl.NameAsSortOrder
	sortSep               string
	form                  csl.NameForm
	delim                 string
}

// nameOptsFor resolves name options for the cite being rendered: a
// subsequent cite uses et-al-subsequent-min and -use-first, and a sort key
// its names-min, names-use-first and names-use-last.
func (c *ctx) nameOptsFor(o csl.NameOptions) nameOpts {
	r := resolveNameOpts(o)
	if !c.bib && c.cite != nil && c.cite.Position != First {
		if o.EtAlSubsequentMin != nil {
			r.etAlMin = *o.EtAlSubsequentMin
		}
		if o.EtAlSubsequentUseFirst != nil {
			r.etAlUseFirst = *o.EtAlSubsequentUseFirst
		}
	}
	if k := c.sortKey; k != nil {
		if k.NamesMin != nil {
			r.etAlMin = *k.NamesMin
		}
		if k.NamesUseFirst != nil {
			r.etAlUseFirst = *k.NamesUseFirst
		}
		if k.NamesUseLast != nil {
			r.etAlUseLast = *k.NamesUseLast
		}
	}
	return r
}

func resolveNameOpts(o csl.NameOptions) nameOpts {
	r := nameOpts{
		and:               o.And,
		delimPrecedesEtAl: o.DelimiterPrecedesEtAl,
		delimPrecedesLast: o.DelimiterPrecedesLast,
		initialize:        true,
		initializeWith:    o.InitializeWith,
		sortOrder:         o.NameAsSortOrder,
		sortSep:           ", ",
		form:              o.Form,
		delim:             ", ",
	}
	if r.delimPrecedesEtAl == "" {
		r.delimPrecedesEtAl = csl.DelimiterContextual
	}
	if r.delimPrecedesLast == "" {
		r.delimPrecedesLast = csl.DelimiterContextual
	}
	if o.EtAlMin != nil {
		r.etAlMin = *o.EtAlMin
	}
	r.etAlUseFirst = -1 // unset: no et-al abbreviation
	if o.EtAlUseFirst != nil {
		r.etAlUseFirst = *o.EtAlUseFirst
	}
	if o.EtAlUseLast != nil {
		r.etAlUseLast = *o.EtAlUseLast
	}
	if o.Initialize != nil {
		r.initialize = *o.Initialize
	}
	if o.SortSeparator != nil {
		r.sortSep = *o.SortSeparator
	}
	if o.Delimiter != nil {
		r.delim = *o.Delimiter
	}
	if r.form == "" {
		r.form = csl.NameLong
	}
	return r
}

// namesEl renders cs:names: each variable's name list with its label,
// joined by the names delimiter, or else the first non-empty cs:substitute
// child.
func (c *ctx) namesEl(n *csl.Names) *Node {
	el := n
	if c.inherit != nil && n.Name == nil && n.EtAl == nil && n.Label == nil {
		// A shorthand cs:names in cs:substitute takes cs:name, cs:et-al
		// and cs:label from the cs:names it substitutes for.
		cp := *n
		cp.Name, cp.EtAl, cp.Label, cp.LabelBeforeName = c.inherit.Name, c.inherit.EtAl, c.inherit.Label, c.inherit.LabelBeforeName
		el = &cp
	}
	opts := c.nameOptsFor(el.NameOptionsIn(c.scope))
	outer := c.namesDepth == 0 && !c.namesSeen
	if outer {
		c.recording = true
	}
	c.namesDepth++
	content := c.nameVars(el, opts)
	if content.empty() && n.Substitute != nil {
		// Names from cs:substitute stand in for the author, so they
		// are recorded too.
		c.tried++
		content = c.substitute(n)
		if !content.empty() {
			c.found++
		}
	} else {
		c.called(!content.empty())
	}
	if outer {
		c.recording = false
	}
	c.namesDepth--
	out := c.wrap(content, n.Formatting, n.Affixes, n.Display, false)
	if outer && out != nil {
		// The first cs:names output is the "author" for collapsing,
		// suppress-author and subsequent-author-substitute.
		c.namesSeen = true
		out = &Node{Children: []*Node{out}}
		c.firstNames = out
		if c.cite != nil && c.cite.SuppressAuthor && !c.sorting {
			return nil
		}
	}
	return out
}

// substitute renders the first child of n's cs:substitute that produces
// output. The variables it renders are suppressed for the rest of the
// entry (see ctx.used).
func (c *ctx) substitute(n *csl.Names) *Node {
	saved := c.inherit
	c.inherit = n
	c.subst++
	defer func() {
		c.inherit = saved
		if c.subst--; c.subst == 0 {
			c.substUsed = nil
		}
	}()
	for _, el := range n.Substitute.Children {
		tried, found := c.tried, c.found
		out := c.element(el)
		c.tried, c.found = tried, found
		if !out.empty() {
			return out
		}
		if t, ok := el.(*csl.Text); ok && t.Source == csl.TextTerm {
			// A term ends the substitution even if it is empty, as in
			// citeproc-js.
			return nil
		}
	}
	return nil
}

// nameVars renders the name variables of n.
func (c *ctx) nameVars(n *csl.Names, opts nameOpts) *Node {
	vars := n.Variables
	// editor and translator with the same names render once, labelled
	// with the editortranslator term.
	var merged map[string]bool
	if contains(vars, "editor") && contains(vars, "translator") {
		ed, tr := c.names("editor"), c.names("translator")
		if len(ed) > 0 && sameNames(ed, tr) && c.term("editortranslator", csl.FormLong, false) != "" {
			merged = map[string]bool{"translator": true}
		}
	}
	if opts.form == csl.NameCount {
		total := 0
		for _, v := range vars {
			if merged[v] {
				continue
			}
			total += c.shownCount(len(c.names(v)), opts)
		}
		if total == 0 {
			return nil
		}
		return leaf(itoa(total))
	}
	var out []*Node
	for _, v := range vars {
		if merged[v] {
			continue
		}
		ns := c.names(v)
		if len(ns) == 0 {
			continue
		}
		list := c.nameList(ns, opts, n)
		if list.empty() {
			continue
		}
		if c.recording && c.firstList == nil {
			list = &Node{Children: []*Node{list}}
			c.firstList = list
		}
		c.used(v)
		if merged != nil && v == "editor" {
			c.used("translator")
		}
		termName := v
		if merged != nil && v == "editor" {
			termName = "editortranslator"
		}
		var lab *Node
		if n.Label != nil && !c.sorting { // labels don't sort
			lab = c.nameLabel(n.Label, termName, len(ns) > 1)
		}
		if n.LabelBeforeName {
			out = append(out, seq(lab, list))
		} else {
			out = append(out, seq(list, lab))
		}
	}
	return join(out, n.DelimiterIn(c.scope))
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func sameNames(a, b []value.Name) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (c *ctx) nameLabel(l *csl.Label, term string, plural bool) *Node {
	switch l.Plural {
	case csl.PluralAlways:
		plural = true
	case csl.PluralNever:
		plural = false
	}
	content := leaf(c.term(term, l.Form, plural))
	if content == nil {
		return nil
	}
	if l.StripPeriods {
		stripPeriods(content)
	}
	applyCase(content, l.TextCase, true, c.special) // labels take title case in every language
	return c.wrap(content, l.Formatting, l.Affixes, "", false)
}

// truncated reports whether et-al abbreviation applies to n names, and how
// many are shown.
func (c *ctx) truncated(n int, opts nameOpts) (bool, int) {
	if opts.etAlMin > 0 && opts.etAlUseFirst >= 0 && n >= opts.etAlMin {
		shown := opts.etAlUseFirst
		if c.recording {
			if c.bib {
				shown = max(shown, c.state().Names)
			} else {
				shown += c.state().AddNames
			}
		}
		if shown < n {
			return true, shown
		}
	}
	return false, n
}

func (c *ctx) shownCount(n int, opts nameOpts) int {
	_, shown := c.truncated(n, opts)
	return shown
}

// nameList renders a list of names with et-al abbreviation and the "and"
// and delimiter rules.
func (c *ctx) nameList(ns []value.Name, opts nameOpts, el *csl.Names) *Node {
	trunc, shown := c.truncated(len(ns), opts)
	if shown == 0 {
		return nil
	}
	var nameEl *csl.Name
	if el != nil {
		nameEl = el.Name
	}
	rendered := make([]*Node, shown)
	inverted := make([]bool, shown)
	record := c.recording && len(c.nameRecs) == 0
	for i := 0; i < shown; i++ {
		inv := opts.sortOrder == csl.SortOrderAll || opts.sortOrder == csl.SortOrderFirst && i == 0
		inverted[i] = inv && !ns[i].IsLiteral()
		level := 0
		if c.recording {
			st := c.state()
			level = max(st.Given[i], st.GivenAll)
		}
		rendered[i] = c.name(ns[i], c.expand(opts, level), nameEl, inv)
		if record && rendered[i] != nil {
			rendered[i] = &Node{Children: []*Node{rendered[i]}}
			c.nameNodes = append(c.nameNodes, rendered[i])
			c.nameRecs = append(c.nameRecs, nameRec{index: i, name: ns[i], node: rendered[i]})
		}
	}
	if c.sorting {
		// A sort key lists the names in sort order, without "and" or
		// et-al; with et-al-use-last, the last name follows.
		keys := append([]*Node(nil), rendered...)
		if trunc && opts.etAlUseLast && len(ns)-shown >= 2 {
			keys = append(keys, c.name(ns[len(ns)-1], opts, nameEl, true))
		}
		return join(keys, " ")
	}
	precedes := func(rule csl.DelimiterRule, prevInverted bool, contextual bool) bool {
		switch rule {
		case csl.DelimiterAlways:
			return true
		case csl.DelimiterNever:
			return false
		case csl.DelimiterAfterInvertedName:
			return prevInverted
		}
		return contextual
	}
	var parts []*Node
	for i, r := range rendered {
		if i > 0 {
			last := i == shown-1 && !trunc
			switch {
			case last && opts.and != "":
				andTerm := "&"
				if opts.and == csl.AndText {
					andTerm = c.term("and", csl.FormLong, false)
				}
				pre := precedes(opts.delimPrecedesLast, inverted[i-1], shown >= 3)
				switch {
				case !startsRomanesque(andTerm):
					// citeproc-js puts no spaces around a term in other
					// scripts ("תפוחו\u2008תפוז"), and a delimiter only
					// when it is always wanted.
					if pre && opts.delimPrecedesLast == csl.DelimiterAlways {
						andTerm = opts.delim + andTerm
					}
					parts = append(parts, leaf(andTerm))
				case pre:
					parts = append(parts, leaf(opts.delim+andTerm+" "))
				default:
					parts = append(parts, leaf(" "+andTerm+" "))
				}
			default:
				parts = append(parts, leaf(opts.delim))
			}
		}
		parts = append(parts, r)
	}
	if trunc {
		if opts.etAlUseLast && len(ns)-shown >= 2 {
			parts = append(parts, leaf(opts.delim+"… "), c.name(ns[len(ns)-1], opts, nameEl, opts.sortOrder == csl.SortOrderAll))
		} else if etAl, text := c.etAl(el); etAl != nil {
			sep := " "
			if precedes(opts.delimPrecedesEtAl, inverted[shown-1], shown >= 2) {
				sep = opts.delim
			}
			if sep == " " && !startsRomanesque(text) {
				sep = "" // "Zither等", as citeproc-js does
			}
			if sep != "" {
				parts = append(parts, leaf(sep))
			}
			parts = append(parts, etAl)
		}
	}
	list := seq(parts...)
	if nameEl != nil {
		return c.wrap(list, nameEl.Formatting, nameEl.Affixes, "", false)
	}
	return list
}

// startsRomanesque reports whether a term starts with a letter of a
// script that separates words with spaces, using citeproc-js's
// STARTSWITH_ROMANESQUE_REGEXP. It leaves out the Hebrew letter vav
// (U+05D5), which is written joined to the next word.
func startsRomanesque(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	switch {
	case r == '&', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		return true
	case r == 0x05D5:
		return false
	}
	for _, rg := range romanesqueRanges {
		if r >= rg[0] && r <= rg[1] {
			return true
		}
	}
	return false
}

var romanesqueRanges = [][2]rune{
	{0x00C0, 0x017F}, {0x0218, 0x021B}, {0x0370, 0x03FF}, {0x0400, 0x052F},
	{0x0590, 0x05FF}, {0x0600, 0x06FF}, {0x0E01, 0x0E5B}, {0x1F00, 0x1FFF},
	{0x200C, 0x200E}, {0x202A, 0x202E},
}

// etAl returns the et-al term node and its text.
func (c *ctx) etAl(el *csl.Names) (*Node, string) {
	term := "et-al"
	var f csl.Formatting
	if el != nil && el.EtAl != nil {
		if el.EtAl.Term != "" {
			term = el.EtAl.Term
		}
		f = el.EtAl.Formatting
	}
	text := c.term(term, csl.FormLong, false)
	return c.wrap(leaf(text), f, csl.Affixes{}, "", false), text
}

// nameRec is a name of an entry's first name list, as rendered.
type nameRec struct {
	index int
	name  value.Name
	node  *Node
}

// expand returns the options for a name with a given-name expansion level
// (ItemState.Given): 1 shows initials (or the full given name if the style
// doesn't initialize), 2 the full given name.
func (c *ctx) expand(opts nameOpts, level int) nameOpts {
	switch level {
	case 1:
		opts.form = csl.NameLong
	case 2:
		opts.form = csl.NameLong
		opts.initializeWith = nil
	}
	return opts
}

// name renders one name.
func (c *ctx) name(n value.Name, opts nameOpts, el *csl.Name, inverted bool) *Node {
	if c.sorting {
		return c.nameSortKey(n, opts)
	}
	var famPart, givPart *csl.NamePart
	if el != nil {
		famPart, givPart = el.Family, el.Given
	}
	if n.IsLiteral() {
		return c.namePart(c.richText(n.Literal), famPart)
	}
	if n.Family == "" && n.Given == "" {
		return nil
	}
	if !romanesque(n.Family + n.Given) {
		// Names in scripts without spaces between words (Chinese,
		// Japanese, Korean) render family name first without a space.
		fam := c.namePart(c.nameText(n.Family), famPart)
		if opts.form == csl.NameShort || n.Given == "" {
			return fam
		}
		return seq(fam, c.namePart(c.nameText(n.Given), givPart))
	}
	n = typographicApostrophes(n)
	given := value.PlainText(n.Given)
	if opts.initializeWith != nil && given != "" && n.Family != "" {
		given = value.Initialize(given, *opts.initializeWith, opts.initialize, c.style.InitializeWithHyphen)
	}
	demote := c.style.DemoteNonDroppingParticle
	if demote == "" {
		demote = csl.DemoteDisplayAndSort
	}
	if opts.form == csl.NameShort || given == "" && n.DroppingParticle == "" {
		fam := c.namePartAffixes(c.particleFamily(n.NonDroppingParticle, n.Family, famPart), famPart)
		if opts.form == csl.NameShort {
			return fam
		}
		if given == "" && !inverted {
			return seq(c.namePart(c.nameText(n.DroppingParticle), givPart), fam, c.suffix(n))
		}
	}
	if !inverted {
		// As in citeproc-js, the family name-part's formatting applies to
		// the non-dropping particle and the family name, each on its own;
		// its affixes also enclose the dropping particle and the suffix.
		fam := c.particleFamily(n.NonDroppingParticle, n.Family, famPart)
		var drop *Node
		if n.DroppingParticle != "" {
			drop = c.nameText(n.DroppingParticle)
			if !endsJoining(n.DroppingParticle) {
				drop = seq(drop, leaf(" "))
			}
		}
		fam = c.namePartAffixes(seq(drop, fam, c.suffix(n)), famPart)
		giv := c.namePart(c.givenText(n.Given, given), givPart)
		var sp *Node
		if !giv.empty() && !fam.empty() {
			sp = leaf(" ")
		}
		return seq(giv, sp, fam)
	}
	var fam, giv *Node
	// Particles keep the formatting of their name-part (dropping: given;
	// non-dropping: family) wherever they are placed, as in citeproc-js.
	if demote == csl.DemoteDisplayAndSort {
		fam = c.namePart(c.nameText(n.Family), famPart)
		giv = c.namePartAffixes(joinNodes(
			c.namePartFormat(c.givenText(n.Given, given), givPart),
			c.namePartFormat(c.nameText(n.DroppingParticle), givPart),
			c.namePartFormat(c.nameText(n.NonDroppingParticle), famPart)), givPart)
	} else {
		fam = c.namePartAffixes(c.particleFamily(n.NonDroppingParticle, n.Family, famPart), famPart)
		giv = c.namePartAffixes(joinNodes(
			c.namePartFormat(c.givenText(n.Given, given), givPart),
			c.namePartFormat(c.nameText(n.DroppingParticle), givPart)), givPart)
	}
	var sep *Node
	if !giv.empty() && !fam.empty() {
		sep = leaf(opts.sortSep)
	}
	var suf *Node
	if n.Suffix != "" {
		suf = leaf(opts.sortSep + n.Suffix)
	}
	return seq(fam, sep, giv, suf)
}

// nameSortKey renders a name for sorting: family name first, then given
// name and particles, as citeproc-js orders them.
func (c *ctx) nameSortKey(n value.Name, opts nameOpts) *Node {
	if n.IsLiteral() {
		return leaf(value.PlainText(n.Literal))
	}
	n = plainName(n)
	given := n.Given
	if opts.initializeWith != nil && given != "" && n.Family != "" {
		given = value.Initialize(given, *opts.initializeWith, opts.initialize, c.style.InitializeWithHyphen)
	}
	demote := c.style.DemoteNonDroppingParticle
	if demote == "" {
		demote = csl.DemoteDisplayAndSort
	}
	var s string
	if demote == csl.DemoteNever {
		s = joinWords(joinParticle(n.NonDroppingParticle, n.Family), given, n.DroppingParticle, n.Suffix)
	} else {
		s = joinWords(n.Family, given, n.DroppingParticle, n.NonDroppingParticle, n.Suffix)
	}
	if opts.form == csl.NameShort {
		s = joinWords(n.Family, n.NonDroppingParticle)
		if demote == csl.DemoteNever {
			s = joinParticle(n.NonDroppingParticle, n.Family)
		}
	}
	return leaf(s)
}

// suffix renders a name suffix in display order.
// plainName strips rich-text markup from a name's parts.
func plainName(n value.Name) value.Name {
	p := value.PlainText
	n.Family, n.Given, n.Suffix = p(n.Family), p(n.Given), p(n.Suffix)
	n.DroppingParticle, n.NonDroppingParticle = p(n.DroppingParticle), p(n.NonDroppingParticle)
	return n
}

// nameText renders a name part, with its rich-text markup if it has any
// ("Center <sup>for</sup> History").
func (c *ctx) nameText(s string) *Node {
	if value.HasRichText(s) {
		return c.richText(s)
	}
	return leaf(s)
}

// givenText renders a given name, initialized from the plain text of raw:
// each word of the result gets the markup of the word of raw it comes
// from ("<b>John</b> Quiggly" as "<b>J.</b> Q."). If the words can't be
// matched up, the markup is dropped.
func (c *ctx) givenText(raw, given string) *Node {
	if !value.HasRichText(raw) {
		return leaf(given)
	}
	if given == value.PlainText(raw) {
		return c.richText(raw)
	}
	isSep := func(r rune) bool { return unicode.IsSpace(r) || r == '-' }
	// The format of each word of raw.
	var formats []value.Format
	inWord := false
	for _, sp := range value.ParseRichText(raw) {
		for _, r := range sp.Text {
			switch {
			case isSep(r):
				inWord = false
			case !inWord:
				formats = append(formats, sp.Format)
				inWord = true
			}
		}
	}
	var out []*Node
	var word, sep strings.Builder
	k := 0
	flushWord := func() bool {
		if word.Len() == 0 {
			return true
		}
		if k >= len(formats) {
			return false
		}
		out = append(out, tagNode(leaf(word.String()), formats[k]))
		k++
		word.Reset()
		return true
	}
	for _, r := range given {
		if isSep(r) {
			if !flushWord() {
				return leaf(given)
			}
			sep.WriteRune(r)
			continue
		}
		if sep.Len() > 0 {
			out = append(out, leaf(sep.String()))
			sep.Reset()
		}
		word.WriteRune(r)
	}
	if !flushWord() || k != len(formats) {
		return leaf(given)
	}
	if sep.Len() > 0 {
		out = append(out, leaf(sep.String()))
	}
	return seq(out...)
}

func (c *ctx) suffix(n value.Name) *Node {
	if n.Suffix == "" {
		return nil
	}
	if n.CommaSuffix {
		return leaf(", " + n.Suffix)
	}
	return leaf(" " + n.Suffix)
}

// joinParticle joins a particle and a name, without a space after a
// particle ending in an apostrophe or hyphen ("d'Alembert").
func joinParticle(particle, name string) string {
	switch {
	case particle == "":
		return name
	case name == "":
		return particle
	}
	if endsJoining(particle) || strings.HasSuffix(particle, " ") {
		return particle + name
	}
	return particle + " " + name
}

// particleFamily renders a non-dropping particle and a family name, each
// with the family name-part's formatting.
func (c *ctx) particleFamily(particle, family string, p *csl.NamePart) *Node {
	fam := c.namePartFormat(c.nameText(family), p)
	if particle == "" {
		return fam
	}
	part := c.namePartFormat(c.nameText(particle), p)
	if family == "" {
		return part
	}
	if endsJoining(particle) || strings.HasSuffix(particle, " ") {
		return seq(part, fam)
	}
	return seq(part, leaf(" "), fam)
}

// joinNodes joins the non-empty nodes with spaces.
func joinNodes(ns ...*Node) *Node {
	var out []*Node
	for _, n := range ns {
		if n.empty() {
			continue
		}
		if len(out) > 0 {
			out = append(out, leaf(" "))
		}
		out = append(out, n)
	}
	return seq(out...)
}

func joinWords(ws ...string) string {
	var kept []string
	for _, w := range ws {
		if w != "" {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " ")
}

// namePart applies a cs:name-part's formatting, text-case and affixes.
func (c *ctx) namePart(content *Node, p *csl.NamePart) *Node {
	return c.namePartAffixes(c.namePartFormat(content, p), p)
}

func (c *ctx) namePartFormat(content *Node, p *csl.NamePart) *Node {
	if content.empty() || p == nil {
		return content
	}
	applyCase(content, p.TextCase, c.english, c.special)
	return c.wrap(content, p.Formatting, csl.Affixes{}, "", false)
}

func (c *ctx) namePartAffixes(content *Node, p *csl.NamePart) *Node {
	if content.empty() || p == nil {
		return content
	}
	return c.wrap(content, csl.Formatting{}, p.Affixes, "", false)
}

// endsJoining reports whether a particle joins the next word without a
// space ("d’", "al-").
func endsJoining(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r == '\'' || r == '’' || r == '-'
}

// typographicApostrophes replaces straight apostrophes in a name with ’,
// as citeproc-js does.
func typographicApostrophes(n value.Name) value.Name {
	r := func(s string) string { return strings.ReplaceAll(s, "'", "’") }
	n.Family, n.Given = r(n.Family), r(n.Given)
	n.DroppingParticle, n.NonDroppingParticle = r(n.DroppingParticle), r(n.NonDroppingParticle)
	n.Suffix = r(n.Suffix)
	return n
}

// romanesque reports whether s is written in a script that separates
// names with spaces (Latin, Greek, Cyrillic, and the like).
func romanesque(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return false
		}
	}
	return true
}
