package render

import (
	"fmt"
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

// CitationInput is one citation to process: its cites (Item, Locator,
// Label, Prefix, Suffix, SuppressAuthor and AuthorOnly are read; the
// rest is computed) and its note number (0 for in-text citations).
type CitationInput struct {
	Cites      []Cite
	NoteNumber int
	// Narrative renders the first cite's author in running text, then the
	// rest of the citation without it: "Doe (2020, p. 33)".
	Narrative bool
	// Missing holds cites whose items are unknown, rendered in bold
	// with a question mark in the citation's place, as Pandoc does.
	Missing []MissingCite
}

// MissingCite is a cite whose item is unknown. It renders as its key in
// bold with a question mark ("(see <b>doe?</b>, more)") between its
// prefix and suffix; a locator is dropped, as in Pandoc.
type MissingCite struct {
	Key, Prefix, Suffix string
	// Index is the number of known cites before it in the citation. A
	// style that sorts its citations sorts unknown cites last.
	Index int

	run int // as Cite.run
}

// BibItem is a rendered bibliography entry.
type BibItem struct {
	Item Item
	Entry
}

// Result holds the output of Process.
type Result struct {
	Citations []*Node
	// Narratives holds, for each narrative citation, its author and the
	// rest of it, which Citations joins with a space; nil for others.
	Narratives   []*Narrative
	Bibliography []BibItem
	// Trace is set when Engine.Trace is.
	Trace *Trace
}

// Narrative is a narrative citation in two parts: the first cite's author
// (nil if left out, see Engine.PandocCites), and the citation without it
// (nil if empty).
type Narrative struct {
	Author, Rest *Node
}

// Trace records how a document was processed, for the test-suite runner,
// which reproduces citeproc-js's report of the citations a new citation
// changes (processCitationCluster).
type Trace struct {
	// Cites holds each citation's cites after processing: sorted, with
	// positions, citation numbers and disambiguation states.
	Cites [][]*Cite
	// CountTaints reports whether the style is a note style with a
	// disambiguate condition: citeproc-js then re-renders an item's
	// citations when it is cited a second time.
	CountTaints bool
	// Numeric reports whether the style renders citation-number: only
	// then does renumbering re-render an item's citations.
	Numeric bool
}

// Process renders a document's citations and its bibliography, in the
// order of hayagriva's BibliographyDriver::finish (docs/port-map.md §4.1):
// register items in first-mention order, sort the bibliography and number
// the entries, sort each citation's cites, compute positions,
// disambiguate, then render with cite collapsing and
// subsequent-author-substitute. The bibliography lists the cited items and
// then nocite, each once.
func (e *Engine) Process(citations []CitationInput, nocite []Item) *Result {
	// Sort each citation first (with first-mention numbers), so items
	// register in the order they are shown.
	tentative := map[string]int{}
	for _, ci := range citations {
		for _, c := range ci.Cites {
			if tentative[c.Item.ID()] == 0 {
				tentative[c.Item.ID()] = len(tentative) + 1
			}
		}
	}
	cs := e.newSorter(e.Style.Citation.Sort, false)
	sorted := make([][]*Cite, len(citations))
	missing := make([][]MissingCite, len(citations))
	narrative := make([]*Cite, len(citations))
	for i, ci := range citations {
		for _, in := range ci.Cites {
			c := in
			c.CitationNumber = tentative[c.Item.ID()]
			sorted[i] = append(sorted[i], &c)
		}
		if ci.Narrative && len(sorted[i]) > 0 {
			narrative[i] = sorted[i][0] // stays first, whatever the sort
		}
		missing[i] = e.assignRuns(sorted[i], ci.Missing)
		cs.sortCites(sorted[i])
	}
	var order []Item
	seen := map[string]bool{}
	add := func(it Item) {
		if !seen[it.ID()] {
			seen[it.ID()] = true
			order = append(order, it)
		}
	}
	for _, cites := range sorted {
		for _, c := range cites {
			add(c.Item)
		}
	}
	for _, it := range nocite {
		add(it)
	}

	states := make(map[string]*ItemState, len(order))
	bibCites := make([]*Cite, len(order))
	for i, it := range order {
		states[it.ID()] = &ItemState{}
		bibCites[i] = &Cite{Item: it, State: states[it.ID()]}
	}
	if b := e.Style.Bibliography; b != nil {
		e.newSorter(b.Sort, true).sortCites(bibCites)
	}
	number := map[string]int{}
	for i, c := range bibCites {
		c.CitationNumber = i + 1
		number[c.Item.ID()] = i + 1
	}

	cits := sorted
	for _, cites := range cits {
		for _, c := range cites {
			c.State = states[c.Item.ID()]
			c.CitationNumber = number[c.Item.ID()]
		}
		cs.sortCites(cites) // again, in case keys use citation-number
	}
	e.positions(cits, citations)
	var trace *Trace
	if e.Trace {
		trace = &Trace{Cites: cits, Numeric: e.numericStyle()}
		if e.Style.Class == csl.ClassNote {
			visit := func(el csl.Element) bool {
				if ch, ok := el.(*csl.Choose); ok {
					for _, b := range ch.Branches {
						if b.Disambiguate != nil {
							trace.CountTaints = true
						}
					}
				}
				return !trace.CountTaints
			}
			csl.Walk(e.Style.Citation.Layout.Children, visit)
			for _, m := range e.Style.Macros {
				csl.Walk(m.Children, visit)
			}
		}
	}
	e.disambiguate(bibCites)
	for _, cites := range cits {
		cs.sortCites(cites) // and again, for year-suffix keys
	}

	res := &Result{Trace: trace}
	for _, cites := range cits {
		if n := narrative[len(res.Citations)]; n != nil {
			out, parts := e.renderNarrative(n, cites, missing[len(res.Citations)])
			res.Citations = append(res.Citations, out)
			res.Narratives = append(res.Narratives, parts)
			continue
		}
		res.Citations = append(res.Citations, e.renderCitation(cites, missing[len(res.Citations)]))
		res.Narratives = append(res.Narratives, nil)
	}
	if e.Style.Bibliography != nil {
		res.Bibliography = e.renderBibliography(bibCites)
	}
	return res
}

// positions sets each cite's position (first, subsequent, ibid,
// ibid-with-locator), near-note and first-reference-note-number.
func (e *Engine) positions(cits [][]*Cite, citations []CitationInput) {
	firstNote := map[string]int{}
	lastNote := map[string]int{}
	dist := e.Style.Citation.NearNoteDistance
	// In a note style, citations in the text (note 0) and in notes are
	// separate sequences for ibid, as in citeproc-js. prevLen is the
	// number of cites in the previous citation, or in the previous note
	// for citations in notes.
	type stream struct {
		prev    *Cite
		prevLen int
		note    int // the note of the previous citation
		noteLen int // cites so far in that note
	}
	var inText, inNotes stream
	note := e.Style.Class == csl.ClassNote
	for i, cites := range cits {
		st := &inText
		n := citations[i].NoteNumber
		if note && n > 0 {
			st = &inNotes
		}
		prev, prevLen := st.prev, st.prevLen
		if st == &inNotes {
			if n == st.note {
				// Another citation in the same note: the cites before it
				// in the note count.
				prevLen = st.noteLen
			} else {
				prevLen = st.noteLen
				st.noteLen = 0
			}
		}
		for j, c := range cites {
			id := c.Item.ID()
			if _, ok := firstNote[id]; !ok {
				c.Position = First
				firstNote[id] = n
			} else {
				c.Position = Subsequent
				c.FirstNote = firstNote[id]
				if prev != nil && prev.Item.ID() == id && (j > 0 || prevLen == 1) {
					switch {
					case c.Locator == prev.Locator && c.Label == prev.Label:
						c.Position = Ibid
					case c.Locator != "":
						c.Position = IbidWithLocator
					}
				}
				if last := lastNote[id]; n > 0 && last > 0 && n-last <= dist {
					c.NearNote = true
				}
			}
			if c.FixPosition != nil {
				c.Position = *c.FixPosition
			}
			if c.FixNearNote != nil {
				c.NearNote = *c.FixNearNote
			}
			lastNote[id] = n
			prev = c
		}
		st.prev = prev
		st.prevLen = len(cites)
		if st == &inNotes {
			st.note = n
			st.noteLen += len(cites)
		}
	}
}

// citeText renders an item as a lone first cite, in plain text, for
// ambiguity checks. Locators are left out (hayagriva keeps them unset
// during disambiguation, csl/mod.rs:2565).
func (e *Engine) citeText(c *Cite) (string, *ctx) {
	return e.citeTextAt(c, Subsequent)
}

// citeTextAt is citeText for a cite in a given position.
func (e *Engine) citeTextAt(c *Cite, pos Position) (string, *ctx) {
	cc := &Cite{Item: c.Item, State: c.State, CitationNumber: c.CitationNumber, Position: pos}
	x := e.newCtx(c.Item, cc, false)
	x.ambiguity = true
	out := x.elements(e.Style.Citation.Layout.Children, "")
	tidy(out, e.Locale.PunctuationInQuote())
	return Plain(out), x
}

// ambiguous groups cites whose items render the same.
func (e *Engine) ambiguous(cites []*Cite) [][]*Cite {
	return e.ambiguousAt(cites, Subsequent)
}

// ambiguousAt is ambiguous for cites in a given position.
func (e *Engine) ambiguousAt(cites []*Cite, pos Position) [][]*Cite {
	byText := map[string][]*Cite{}
	var keys []string
	for _, c := range cites {
		t, _ := e.citeTextAt(c, pos)
		if _, ok := byText[t]; !ok {
			keys = append(keys, t)
		}
		byText[t] = append(byText[t], c)
	}
	var out [][]*Cite
	for _, k := range keys {
		if len(byText[k]) > 1 {
			out = append(out, byText[k])
		}
	}
	return out
}

// disambiguate applies the citation's disambiguation methods in order:
// add names, add given names, the disambiguate condition, year-suffix.
// cites holds one cite per registered item, in bibliography order.
func (e *Engine) disambiguate(cites []*Cite) {
	cit := e.Style.Citation
	conditions := 0 // disambiguate conditions in the style
	check := func(el csl.Element) bool {
		if ch, ok := el.(*csl.Choose); ok {
			for _, b := range ch.Branches {
				if b.Disambiguate != nil {
					conditions++
				}
			}
		}
		return true
	}
	csl.Walk(cit.Layout.Children, check)
	for _, m := range e.Style.Macros {
		csl.Walk(m.Children, check)
	}
	usesCondition := conditions > 0
	if cit.DisambiguateAddNames || cit.DisambiguateAddGivenname {
		// citeproc-js turns on more than one condition only when names
		// can't be added: otherwise each further level goes back to
		// adding names, and the level stays at 1 (bugreports_EnvAndUrb).
		conditions = min(conditions, 1)
	}
	if !cit.DisambiguateAddNames && !cit.DisambiguateAddGivenname && !cit.DisambiguateAddYearSuffix && !usesCondition {
		return
	}
	rule := cit.GivennameDisambiguationRule
	if rule == "" {
		rule = csl.RuleByCite
	}
	if cit.DisambiguateAddGivenname && rule != csl.RuleByCite {
		e.globalGivenNames(cites, rule)
	}
	if cit.DisambiguateAddNames || cit.DisambiguateAddGivenname {
		for _, g := range e.ambiguous(cites) {
			e.addNamesAndGiven(g, rule)
		}
	}
	if usesCondition {
		for _, g := range e.ambiguous(cites) {
			// Turn the conditions on one at a time; a cite that differs
			// from the rest of its group keeps the level that did it.
			pending := g
			for level := 1; level <= conditions && len(pending) > 1; level++ {
				for _, c := range pending {
					c.State.Disambiguate = level
				}
				res := e.resolved(pending)
				var next []*Cite
				for _, c := range pending {
					if !res[c] {
						next = append(next, c)
					}
				}
				pending = next
			}
		}
	}
	if cit.DisambiguateAddYearSuffix {
		// Letters follow bibliography order (docs/port-map.md §9, row 2).
		for _, g := range e.ambiguous(cites) {
			for i, c := range g {
				c.State.YearSuffix = i + 1
			}
		}
	}
}

// resolved returns the cites of g whose text differs from all others in g.
func (e *Engine) resolved(g []*Cite) map[*Cite]bool {
	texts := make(map[*Cite]string, len(g))
	count := map[string]int{}
	for _, c := range g {
		t, _ := e.citeText(c)
		texts[c] = t
		count[t]++
	}
	out := map[*Cite]bool{}
	for _, c := range g {
		if count[texts[c]] == 1 {
			out[c] = true
		}
	}
	return out
}

// addNamesAndGiven separates the cites of an ambiguous group by showing
// more names (disambiguate-add-names) and expanding given names
// (disambiguate-add-givenname), one step at a time, as citeproc-js does.
// Each cite keeps the smallest change that separates it from the most
// other cites; a change that separates it from none is undone.
func (e *Engine) addNamesAndGiven(g []*Cite, rule csl.GivennameRule) {
	cit := e.Style.Citation
	clashes := func() map[*Cite]int {
		texts := map[*Cite]string{}
		count := map[string]int{}
		for _, c := range g {
			t, _ := e.citeText(c)
			texts[c] = t
			count[t]++
		}
		out := map[*Cite]int{}
		for _, c := range g {
			out[c] = count[texts[c]] - 1
		}
		return out
	}
	type snapshot struct {
		clash    int
		addNames int
		given    map[int]int
	}
	snap := func(c *Cite, n int) snapshot {
		cp := map[int]int{}
		for k, v := range c.State.Given {
			cp[k] = v
		}
		return snapshot{clash: n, addNames: c.State.AddNames, given: cp}
	}
	base := clashes()
	best := map[*Cite]snapshot{}
	start := map[*Cite]snapshot{}
	for _, c := range g {
		best[c] = snap(c, base[c])
		start[c] = snap(c, base[c])
	}
	// improve records cites whose clashes went down; it reports whether
	// any did.
	improve := func() bool {
		cl := clashes()
		better := false
		for _, c := range g {
			if cl[c] < best[c].clash {
				best[c] = snap(c, cl[c])
				better = true
			}
		}
		return better
	}
	open := func() []*Cite {
		var out []*Cite
		for _, c := range g {
			if best[c].clash > 0 {
				out = append(out, c)
			}
		}
		return out
	}
	maxLevel := 2
	if rule == csl.RuleAllNamesWithInitials || rule == csl.RulePrimaryNameWithInitials {
		maxLevel = 1
	}
	primary := rule == csl.RulePrimaryName || rule == csl.RulePrimaryNameWithInitials
	tryGiven := func(cs []*Cite) {
		if !cit.DisambiguateAddGivenname {
			return
		}
		names := 0
		for _, c := range cs {
			if _, x := e.citeText(c); len(x.nameRecs) > names {
				names = len(x.nameRecs)
			}
		}
		if primary && names > 1 {
			names = 1
		}
		for idx := 0; idx < names; idx++ {
			for level := 1; level <= maxLevel; level++ {
				cs = open()
				if len(cs) < 2 {
					return
				}
				saved := map[*Cite]int{}
				for _, c := range cs {
					saved[c] = c.State.Given[idx]
					if c.State.Given[idx] < level {
						setGiven(c.State, idx, level)
					}
				}
				if !improve() {
					// Expanding this name doesn't help: undo it.
					for _, c := range cs {
						if saved[c] == 0 {
							delete(c.State.Given, idx)
						} else {
							c.State.Given[idx] = saved[c]
						}
					}
				}
			}
		}
	}
	tryGiven(g)
	if cit.DisambiguateAddNames {
		prev := map[*Cite]string{}
		for n := 1; n <= 50; n++ {
			cs := open()
			if len(cs) < 2 {
				break
			}
			changed := false
			for _, c := range cs {
				c.State.AddNames = n
				t, _ := e.citeText(c)
				if t != prev[c] {
					changed = true
				}
				prev[c] = t
			}
			if !changed {
				break
			}
			improve()
			tryGiven(cs)
		}
	}
	for _, c := range g {
		if b := best[c]; b.clash < base[c] {
			c.State.AddNames, c.State.Given = b.addNames, b.given
			if b.addNames > 0 {
				_, x := e.citeText(c)
				c.State.Names = len(x.nameRecs)
			}
		} else {
			// Nothing separated the cite from any other: go back to the
			// form it had, with the given names that globalGivenNames
			// expanded (a year-suffix may still disambiguate it).
			c.State.AddNames, c.State.Given = start[c].addNames, start[c].given
		}
	}
}

func setGiven(st *ItemState, idx, level int) {
	if st.Given == nil {
		st.Given = map[int]int{}
	}
	st.Given[idx] = level
}

// globalGivenNames applies the all-names, all-names-with-initials,
// primary-name and primary-name-with-initials rules: names of different
// people that render the same anywhere in the citations get their given
// names expanded, whether or not the cites are ambiguous. The primary
// rules look at the first name of each cite only; the -with-initials
// rules stop at initials.
func (e *Engine) globalGivenNames(cites []*Cite, rule csl.GivennameRule) {
	maxLevel := 2
	if rule == csl.RuleAllNamesWithInitials || rule == csl.RulePrimaryNameWithInitials {
		maxLevel = 1
	}
	primary := rule == csl.RulePrimaryName || rule == csl.RulePrimaryNameWithInitials
	type occ struct {
		cite  *Cite
		idx   int
		key   string
		texts [3]string
	}
	// render records the names of c with all given names at level.
	render := func(c *Cite, level int, mine []*occ) []*occ {
		saved := c.State.Given
		c.State.Given, c.State.GivenAll = nil, level
		_, x := e.citeText(c)
		c.State.Given, c.State.GivenAll = saved, 0
		k := 0
		for _, r := range x.nameRecs {
			if primary && r.index > 0 {
				continue
			}
			if level == 0 {
				mine = append(mine, &occ{cite: c, idx: r.index, key: personKey(r.name)})
			}
			if k < len(mine) {
				mine[k].texts[level] = Plain(r.node)
			}
			k++
		}
		return mine
	}
	var occs []*occ
	byCite := map[*Cite][]*occ{}
	for _, c := range cites {
		mine := render(c, 0, nil)
		byCite[c] = mine
		occs = append(occs, mine...)
	}
	byText := map[string][]*occ{}
	for _, o := range occs {
		byText[o.texts[0]] = append(byText[o.texts[0]], o)
	}
	// Only cites with a name that clashes with another person's need the
	// expanded renderings.
	contested := map[*Cite]bool{}
	for _, group := range byText {
		for _, o := range group[1:] {
			if o.key != group[0].key {
				for _, p := range group {
					contested[p.cite] = true
				}
				break
			}
		}
	}
	for _, c := range cites {
		if contested[c] {
			render(c, 1, byCite[c])
			render(c, 2, byCite[c])
		}
	}
	for _, group := range byText {
		for _, o := range group {
			level := 0
			for _, p := range group {
				if p.key == o.key {
					continue
				}
				need := 1
				if p.texts[1] == o.texts[1] {
					need = 2
				}
				if need > maxLevel {
					// The allowed expansion doesn't separate these two
					// names; it may still separate o from others.
					continue
				}
				if need > level {
					level = need
				}
			}
			if level > 0 {
				setGiven(o.cite.State, o.idx, level)
			}
		}
	}
}

// personKey identifies a person: "J. J. Doe" and "J.J. Doe" are the same
// person.
func personKey(n value.Name) string {
	given := initialsFolder.Replace(n.Given)
	return strings.Join([]string{n.Family, given, n.NonDroppingParticle, n.DroppingParticle, n.Suffix, n.Literal}, "\x00")
}

// initialsFolder removes spaces and periods, so "J. J." and "J.J." are one
// person.
var initialsFolder = strings.NewReplacer(" ", "", ".", "")

// fallbackAuthor renders the author of an author-only cite when the
// style's citation layout has no names: short form, "and", et al. after
// one name from three, with editor and translator as substitutes.
var fallbackAuthor = func() *csl.Names {
	three, one := 3, 1
	name := &csl.Name{Options: csl.NameOptions{Form: csl.NameShort, And: csl.AndText, EtAlMin: &three, EtAlUseFirst: &one}}
	return &csl.Names{
		Variables:  []string{"author"},
		Name:       name,
		Substitute: &csl.Substitute{Children: []csl.Element{&csl.Names{Variables: []string{"editor"}}, &csl.Names{Variables: []string{"translator"}}}},
	}
}()

// renderedCite is one cite of a citation, rendered.
type renderedCite struct {
	cite  *Cite
	node  *Node
	names string // the first cs:names output, for grouping
}

func (e *Engine) renderCite(c *Cite) renderedCite {
	x := e.newCtx(c.Item, c, false)
	out := x.elements(e.Style.Citation.Layout.Children, "")
	if c.AuthorOnly {
		out = x.firstNames
		if out.empty() {
			// The citation layout has no names (numeric styles):
			// render the author in a default short form, as hayagriva's
			// author fallback and Pandoc do ("Smith et al. (1)").
			y := e.newCtx(c.Item, c, false)
			out = y.elements([]csl.Element{fallbackAuthor}, "")
		}
	}
	switch {
	case !out.empty():
	case e.PandocCites:
		// Only its affixes, as in Pandoc: "see, more".
		bare := *c
		bare.Prefix = strings.TrimRight(c.Prefix, " ")
		c = &bare
	default:
		// citeproc-js's placeholder for a cite that renders nothing.
		out = leaf("[CSL STYLE ERROR: reference with no printed form.]")
	}
	if !c.AuthorOnly {
		// As in Pandoc, the author of a narrative citation is not
		// linked: "Doe (<a>2000</a>)".
		out = e.linked(c, out)
	}
	out = x.citeAffixes(c, out)
	return renderedCite{cite: c, node: out, names: Plain(x.firstNames)}
}

// citeAffixes adds a cite's prefix and suffix around out. Quotation marks
// in them become the locale's, as in field values. After a prefix of more
// than one word that ends a sentence ("See also."), a leading term is
// capitalized ("Ibid."), as citeproc-js's checkIgnorePredecessor does.
func (x *ctx) citeAffixes(c *Cite, out *Node) *Node {
	if c.Prefix == "" && c.Suffix == "" {
		return out
	}
	if sentencePrefix(c.Prefix) {
		first := true
		out.leaves(func(l *Node) {
			if !first || l.Text == "" {
				return
			}
			first = false
			if l.term {
				applyCase(l, csl.CaseCapitalizeFirst, x.english, x.special)
			}
		})
	}
	affix := func(s string) *Node {
		// Cite affixes carry rich text, like item fields.
		x.straightQuotes = true
		n := x.richText(s)
		x.straightQuotes = false
		n.leaves(func(l *Node) {
			if l.Quote == 2 {
				l.stay = true
			}
		})
		return n
	}
	return seq(affix(c.Prefix), out, affix(c.Suffix))
}

// capitalizeLeadingTerm capitalizes the first leaf of n if it is a term.
func capitalizeLeadingTerm(n *Node, english bool) {
	first := true
	n.leaves(func(l *Node) {
		if !first || l.Text == "" {
			return
		}
		first = false
		if l.term {
			applyCase(l, csl.CaseCapitalizeFirst, english, nil)
		}
	})
}

// sentencePrefix reports whether a cite prefix of more than one word ends
// in terminal punctuation, ignoring closing quotation marks and spaces.
func sentencePrefix(p string) bool {
	if !strings.Contains(strings.TrimSpace(p), " ") {
		return false
	}
	t := strings.TrimRight(p, "\"'\u201d\u2019\u00bb\u202f\u00a0 ")
	return t != "" && strings.ContainsAny(t[len(t)-1:], ":.;!?")
}

// renderCitation renders a citation's cites, grouping and collapsing them
// as the style asks, inside the layout's affixes and formatting.
func (e *Engine) renderCitation(cites []*Cite, missing []MissingCite) *Node {
	if len(cites) == 0 && len(missing) == 0 {
		return nil // every key was unknown
	}
	lay := e.Style.Citation.Layout
	if e.PandocCites {
		cites = e.printed(cites)
	}
	// Unknown cites follow the known ones of their run.
	var parts []*Node
	add := func(n *Node) {
		if len(parts) > 0 {
			parts = append(parts, leaf(lay.Delimiter))
		}
		parts = append(parts, n)
	}
	known := cites
	for _, m := range missing {
		n := 0
		for n < len(known) && known[n].run <= m.run {
			n++
		}
		if n > 0 {
			add(e.renderCites(known[:n]))
			known = known[n:]
		}
		add(e.renderMissing(m))
	}
	if len(known) > 0 {
		add(e.renderCites(known))
	}
	body := seq(parts...)
	affixes := lay.Affixes
	if authorOnly(cites) && len(missing) == 0 {
		// An author-only citation is the author in running text ("Doe
		// (2000)"), so without the layout's parentheses, as in Pandoc.
		affixes = csl.Affixes{}
	}
	if e.Style.Class == csl.ClassNote && len(cites) > 0 && cites[0].Prefix == "" {
		// A note starts a sentence: citeproc-js capitalizes a term
		// that opens the citation ("Ibid.").
		capitalizeLeadingTerm(body, c0(e).english)
	}
	// citeproc-js formats the citation layout's affixes with its content:
	// <b>([1]–[3])</b>, not (<b>[1]–[3]</b>).
	out := c0(e).wrap(body, csl.Formatting{}, affixes, "", false)
	if f := lay.Formatting; !f.IsZero() && out != nil {
		out = &Node{Children: []*Node{out}, Fmt: f}
	}
	tidy(out, e.Locale.PunctuationInQuote())
	return out
}

// renderCites renders neighbouring cites with the delimiters between them,
// collapsed as the style asks.
func (e *Engine) renderCites(cites []*Cite) *Node {
	cit := e.Style.Citation
	switch {
	case cit.Collapse == csl.CollapseCitationNumber:
		return e.collapseNumbers(cites)
	case cit.Collapse != "" || cit.CiteGroupDelimiter != nil:
		return e.collapseNames(cites)
	}
	var parts []*Node
	for i, c := range cites {
		if i > 0 {
			parts = append(parts, leaf(spliceDelimiter(cites[i-1], c, cit.Layout.Delimiter)))
		}
		parts = append(parts, e.renderCite(c).node)
	}
	return seq(parts...)
}

// assignRuns numbers the runs of a citation that are sorted on their own,
// and returns its unknown cites with theirs. A citation is one run, so
// that unknown cites come last, unless the style doesn't sort (each cite
// keeps its place) or the engine has PandocCites: then a cite with a
// prefix or suffix keeps its place, and the cites between are sorted.
func (e *Engine) assignRuns(cites []*Cite, missing []MissingCite) []MissingCite {
	sort := e.Style.Citation.Sort
	sorted := sort != nil && len(sort.Keys) > 0
	run := 0
	next := func(affixed bool) int {
		if sorted && (!e.PandocCites || !affixed) {
			return run
		}
		run += 2 // the run after this cite's is another one
		return run - 1
	}
	out := append([]MissingCite(nil), missing...)
	m := 0
	for i := 0; i <= len(cites); i++ {
		for ; m < len(out) && (out[m].Index <= i || i == len(cites)); m++ {
			out[m].run = next(out[m].Prefix != "" || out[m].Suffix != "")
		}
		if i < len(cites) {
			cites[i].run = next(cites[i].affixed())
		}
	}
	return out
}

// renderMissing renders an unknown cite: its key in bold with a question
// mark, between its prefix and suffix.
func (e *Engine) renderMissing(m MissingCite) *Node {
	key := &Node{Children: []*Node{leaf(m.Key + "?")}, Fmt: csl.Formatting{FontWeight: csl.WeightBold}}
	return c0(e).citeAffixes(&Cite{Prefix: m.Prefix, Suffix: m.Suffix}, key)
}

// collapseNames groups cites with the same author (keeping the order of
// first appearance) and collapses each group: later cites drop the author
// ("Doe 2000, 2001"), and with collapse="year-suffix" also the year
// ("Doe 2000a, b"; "-ranged": "Doe 2000a–c").
func (e *Engine) collapseNames(cites []*Cite) *Node {
	cit := e.Style.Citation
	var groups [][]renderedCite
	index := map[string]int{}
	suffixes := cit.Collapse == csl.CollapseYearSuffix || cit.Collapse == csl.CollapseYearSuffixRanged
	// As in citeproc-js, cites with the same names are moved together
	// only in a sorted citation; otherwise only neighbours group.
	anywhere := cit.Sort != nil && len(cit.Sort.Keys) > 0
	for _, c := range cites {
		r := e.renderCite(c)
		// Cites without names group only to collapse year-suffixes
		// ("(1965a,b)").
		if i, ok := index[r.names]; ok && (r.names != "" || suffixes) && (anywhere || i == len(groups)-1) {
			groups[i] = append(groups[i], r)
			continue
		}
		index[r.names] = len(groups)
		groups = append(groups, []renderedCite{r})
	}
	collapse := cit.Collapse != ""
	var out []*Node
	for gi, g := range groups {
		if gi > 0 {
			delim := cit.Layout.Delimiter
			if collapse && (len(groups[gi-1]) > 1 || cit.Collapse != csl.CollapseYearSuffix) {
				// As citeproc-js's getSpliceDelimiter: with
				// collapse="year-suffix", only a group that collapsed
				// is followed by the after-collapse delimiter.
				delim = cit.AfterCollapseDelimiterOrDefault()
			}
			out = append(out, leaf(spliceDelimiter(groups[gi-1][len(groups[gi-1])-1].cite, g[0].cite, delim)))
		}
		out = append(out, g[0].node)
		for k := 1; k < len(g); k++ {
			c := g[k].cite
			p := g[k-1].cite
			if suffixes && c.State.YearSuffix > 0 && p.State.YearSuffix > 0 && sameYear(c.Item, p.Item) && c.Locator == "" && p.Locator == "" {
				// Collapse a run of year-suffixes of the same year.
				run := []*Cite{p, c}
				for k+1 < len(g) && g[k+1].cite.State.YearSuffix > 0 && sameYear(g[k+1].cite.Item, p.Item) && g[k+1].cite.Locator == "" {
					k++
					run = append(run, g[k].cite)
				}
				out = append(out, e.suffixRun(run)...)
				if k+1 < len(g) {
					// After a collapsed run comes the after-collapse
					// delimiter.
					k++
					out = append(out, leaf(cit.AfterCollapseDelimiterOrDefault()), e.suppressedAuthor(g[k].cite))
				}
				continue
			}
			delim := e.groupDelimiter(p)
			var n *Node
			if collapse {
				n = e.suppressedAuthor(c)
			} else {
				n = g[k].node
			}
			if n.empty() {
				continue
			}
			out = append(out, leaf(delim), n)
		}
	}
	return seq(out...)
}

// renderNarrative renders a narrative citation: the author of first, a
// space, and the citation of cites with first's author suppressed. It
// also returns the two parts.
func (e *Engine) renderNarrative(first *Cite, cites []*Cite, missing []MissingCite) (*Node, *Narrative) {
	author := *first
	author.AuthorOnly, author.SuppressAuthor = true, false
	author.Locator, author.Label, author.Prefix, author.Suffix = "", "", "", ""
	rest := *first
	rest.SuppressAuthor, rest.AuthorOnly = true, false
	others := []*Cite{&rest}
	for _, c := range cites {
		if c != first {
			others = append(others, c)
		}
	}
	r := e.renderCitation(others, missing)
	if e.PandocCites && !e.hasNames(&author) {
		return r, &Narrative{Rest: r} // a numeric style: "(1)"
	}
	a := e.renderCitation([]*Cite{&author}, nil)
	if r.empty() || Plain(r) == "" {
		return a, &Narrative{Author: a}
	}
	out := seq(a, leaf(" "), r)
	tidy(out, e.Locale.PunctuationInQuote())
	return out, &Narrative{Author: a, Rest: r}
}

// printed returns the cites that render something or have an affix. The
// rest of a narrative citation may not, as in MLA: "Doe".
func (e *Engine) printed(cites []*Cite) []*Cite {
	var out []*Cite
	for _, c := range cites {
		if c.affixed() || !e.renderCite(c).node.empty() {
			out = append(out, c)
		}
	}
	return out
}

// hasNames reports whether the citation layout renders names for c.
func (e *Engine) hasNames(c *Cite) bool {
	x := e.newCtx(c.Item, c, false)
	x.elements(e.Style.Citation.Layout.Children, "")
	return !x.firstNames.empty()
}

// authorOnly reports whether every cite is author-only.
func authorOnly(cites []*Cite) bool {
	for _, c := range cites {
		if !c.AuthorOnly {
			return false
		}
	}
	return len(cites) > 0
}

// spliceDelimiter adjusts the delimiter between cites prev and cur to
// their affixes, as citeproc-js does: after a suffix ending in ";", "."
// or "," only the delimiter's space is kept, and before a prefix starting
// with one of them (and no suffix before it) the delimiter is dropped.
func spliceDelimiter(prev, cur *Cite, delim string) string {
	punct := func(s string) bool { return s != "" && strings.ContainsAny(s, ";.,") }
	switch {
	case prev.Suffix == "" && cur.Prefix != "" && punct(cur.Prefix[:1]):
		return ""
	case prev.Suffix != "" && punct(prev.Suffix[len(prev.Suffix)-1:]):
		if i := strings.IndexByte(delim, ' '); i >= 0 {
			return delim[i:]
		}
		return ""
	}
	return delim
}

// groupDelimiter is the delimiter after cite p within a group of cites
// with the same author. As citeproc-js: after a locator it is the
// after-collapse delimiter; without a cite-group-delimiter, an in-text
// style uses ", " and other styles the layout delimiter.
func (e *Engine) groupDelimiter(p *Cite) string {
	cit := e.Style.Citation
	switch {
	case p.Locator != "" && cit.Collapse != "" && cit.AfterCollapseDelimiter != nil:
		return *cit.AfterCollapseDelimiter
	case cit.CiteGroupDelimiter != nil:
		return *cit.CiteGroupDelimiter
	case e.Style.Class == csl.ClassInText && !e.numericStyle():
		return csl.DefaultCiteGroupDelimiter
	default:
		return cit.Layout.Delimiter
	}
}

// suppressedAuthor renders a cite without its author, for a collapsed
// group; nil if nothing else is left.
func (e *Engine) suppressedAuthor(c *Cite) *Node {
	sc := *c
	sc.SuppressAuthor = true
	x := e.newCtx(sc.Item, &sc, false)
	out := x.elements(e.Style.Citation.Layout.Children, "")
	if out.empty() {
		return nil
	}
	return x.citeAffixes(c, e.linked(c, out))
}

// linked wraps a cite's output in its link, if the engine has CiteLink.
func (e *Engine) linked(c *Cite, out *Node) *Node {
	if e.CiteLink == nil || out.empty() {
		return out
	}
	href := e.CiteLink(c.Item)
	if href == "" {
		return out
	}
	return &Node{Children: []*Node{out}, Link: href, LinkRole: "doc-biblioref"}
}

// suffixRun renders the year-suffixes after the first of run (whose cite
// is already written, "2000a"): ", b", or with year-suffix-ranged and
// three or more consecutive letters, ranges ("–e", ", c–e").
func (e *Engine) suffixRun(run []*Cite) []*Node {
	cit := e.Style.Citation
	// As citeproc-js: cite-group-delimiter, then year-suffix-delimiter,
	// then the layout delimiter.
	delim := cit.YearSuffixDelimiterOrDefault()
	if cit.CiteGroupDelimiter != nil {
		delim = *cit.CiteGroupDelimiter
	}
	ranged := cit.Collapse == csl.CollapseYearSuffixRanged
	var out []*Node
	for i := 0; i < len(run); {
		j := i
		for ranged && j+1 < len(run) && run[j+1].State.YearSuffix == run[j].State.YearSuffix+1 {
			j++
		}
		switch {
		case j-i >= 2:
			if i > 0 {
				out = append(out, leaf(delim), leaf(yearSuffix(run[i].State.YearSuffix)))
			}
			out = append(out, leaf("–"+yearSuffix(run[j].State.YearSuffix)))
			i = j + 1
		default:
			if i > 0 {
				out = append(out, leaf(delim), leaf(yearSuffix(run[i].State.YearSuffix)))
			}
			i++
		}
	}
	return out
}

func sameYear(a, b Item) bool {
	da, _ := a.Date("issued")
	db, _ := b.Date("issued")
	return da.Start.Year == db.Start.Year
}

// collapseNumbers collapses runs of three or more consecutive citation
// numbers into a range ("1–3").
func (e *Engine) collapseNumbers(cites []*Cite) *Node {
	cit := e.Style.Citation
	var out []*Node
	prevRange := false
	for i := 0; i < len(cites); {
		j := i
		for j+1 < len(cites) && cites[j+1].CitationNumber == cites[j].CitationNumber+1 &&
			cites[j].Locator == "" && cites[j+1].Locator == "" && cites[j].CitationNumber > 0 &&
			!cites[j].affixed() && !cites[j+1].affixed() { // a range would drop them
			j++
		}
		if i > 0 {
			delim := cit.Layout.Delimiter
			if prevRange {
				delim = cit.AfterCollapseDelimiterOrDefault()
			}
			out = append(out, leaf(delim))
		}
		if j-i >= 2 {
			out = append(out, e.renderCite(cites[i]).node, leaf("–"), e.renderCite(cites[j]).node)
			prevRange = true
			i = j + 1
			continue
		}
		out = append(out, e.renderCite(cites[i]).node)
		prevRange = false
		i++
	}
	return seq(out...)
}

// renderBibliography renders the entries in order and applies
// subsequent-author-substitute.
func (e *Engine) renderBibliography(cites []*Cite) []BibItem {
	bib := e.Style.Bibliography
	var out []BibItem
	var prevNames string
	var prevEach []string
	for _, c := range cites {
		x := e.newCtx(c.Item, c, true)
		ent := e.bibEntry(x)
		if ent.First.empty() && ent.Rest.empty() {
			if !e.numericStyle() {
				continue // citeproc-js leaves the entry out
			}
			// A numeric style keeps the number, with citeproc-js's
			// placeholder.
			ent.Rest = leaf(fmt.Sprintf("%d. [CSL STYLE ERROR: reference with no printed form.]", len(out)+1))
		}
		names := Plain(x.firstNames)
		if x.firstList != nil {
			names = Plain(x.firstList) // labels don't count
		}
		var each []string
		for _, n := range x.nameNodes {
			each = append(each, Plain(n))
		}
		if sub := bib.SubsequentAuthorSubstitute; sub != nil && names != "" {
			switch rule := bib.SubsequentAuthorSubstituteRule; rule {
			case csl.SubstitutePartialEach, csl.SubstitutePartialFirst:
				if len(each) > 0 || names == prevNames {
					// Without names (a substituted title), the whole
					// output must match.
					substitute(x, *sub, rule, each, prevEach)
				}
			default:
				if names == prevNames {
					substitute(x, *sub, rule, each, prevEach)
				}
			}
		}
		prevNames, prevEach = names, each
		pq := e.Locale.PunctuationInQuote()
		tidyEntry(ent, pq)
		out = append(out, BibItem{Item: c.Item, Entry: ent})
	}
	return out
}

// substitute replaces an entry's first names output with sub, following
// subsequent-author-substitute-rule.
func substitute(x *ctx, sub string, rule csl.SubstituteRule, each, prev []string) {
	switch rule {
	case csl.SubstituteCompleteEach:
		if len(x.nameNodes) == 0 {
			x.firstNames.Children = []*Node{leaf(sub)}
			return
		}
		for _, n := range x.nameNodes {
			n.Children = []*Node{leaf(sub)}
		}
	case csl.SubstitutePartialEach, csl.SubstitutePartialFirst:
		if len(x.nameNodes) == 0 {
			x.firstNames.Children = []*Node{leaf(sub)}
			return
		}
		for i, n := range x.nameNodes {
			if i >= len(prev) || each[i] != prev[i] || rule == csl.SubstitutePartialFirst && i > 0 {
				break
			}
			n.Children = []*Node{leaf(sub)}
		}
	default: // complete-all
		target := x.firstNames
		if x.firstList != nil {
			target = x.firstList // keep the label ("--- ed.")
		}
		target.Children = []*Node{leaf(sub)}
		if sub == "" {
			target.Children = nil
			target.Text = ""
		}
	}
}
