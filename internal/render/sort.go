package render

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

// sortValue is one key of an item's sort keys. Empty values sort last in
// both directions (CSL 1.0.2, "Sorting").
type sortValue struct {
	empty bool
	// raw values (dates, numbers) compare bytewise; others are collated.
	raw bool
	s   string
}

// numberKey is a fixed-width sort key for an integer.
func numberKey(n int) string {
	// "0" sorts before "1": negative numbers (years BC) come first.
	if n < 0 {
		return fmt.Sprintf("0%012d", 999999999999+int64(n))
	}
	return fmt.Sprintf("1%012d", n)
}

// dateKey is a fixed-width sort key for a date, keeping the parts parts
// selects (all if parts is nil). A range sorts by its start, then its end.
func dateKey(d value.Date, parts []*csl.DatePart) string {
	keep := map[csl.DatePartName]bool{csl.PartYear: true, csl.PartMonth: true, csl.PartDay: true}
	if parts != nil {
		keep = map[csl.DatePartName]bool{}
		for _, p := range parts {
			keep[p.Name] = true
		}
	}
	part := func(p value.DatePart, season int) string {
		y, m, day := p.Year, p.Month, p.Day
		if m == 0 && season > 0 {
			m = 12 + season // seasons sort after the months, as citeproc-js does
		}
		if !keep[csl.PartYear] {
			y = 0
		}
		if !keep[csl.PartMonth] {
			m = 0
		}
		if !keep[csl.PartDay] {
			day = 0
		}
		return fmt.Sprintf("%s%02d%02d", numberKey(y), m, day)
	}
	k := part(d.Start, d.Season)
	if d.Range && !d.End.IsZero() {
		k += part(d.End, 0)
	}
	return k
}

// sorter compares items by a style's sort keys.
type sorter struct {
	e    *Engine
	keys []*csl.SortKey
	bib  bool
	col  *collate.Collator
	// dated marks the keys that render a date. In a citation, each is
	// followed by an ascending key on the year-suffix, as in
	// citeproc-js, so that "2000a" sorts before "2000b".
	dated []bool
}

func (e *Engine) newSorter(s *csl.Sort, bib bool) *sorter {
	if s == nil || len(s.Keys) == 0 {
		return nil
	}
	tag, err := language.Parse(e.Locale.Lang())
	if err != nil {
		tag = language.AmericanEnglish
	}
	so := &sorter{e: e, keys: s.Keys, bib: bib, col: collate.New(tag)}
	if !bib {
		so.dated = make([]bool, len(s.Keys))
		for i, k := range s.Keys {
			if k.Macro != "" {
				so.dated[i] = e.rendersDate(k.Macro, 0)
			} else {
				so.dated[i] = csl.VariableKindOf(k.Variable) == csl.DateVariable
			}
		}
	}
	return so
}

// rendersDate reports whether the named macro contains a cs:date,
// following the macros it calls. Results are memoized: APA's sort macros
// call the same macros many times over.
func (e *Engine) rendersDate(name string, depth int) bool {
	if v, ok := e.dateMacros[name]; ok {
		return v
	}
	m := e.Style.Macros[name]
	if m == nil || depth > maxMacroDepth {
		return false
	}
	found := false
	csl.Walk(m.Children, func(el csl.Element) bool {
		switch el := el.(type) {
		case *csl.Date:
			found = true
		case *csl.Text:
			if el.Source == csl.TextMacro && e.rendersDate(el.Name, depth+1) {
				found = true
			}
		}
		return !found
	})
	if e.dateMacros == nil {
		e.dateMacros = map[string]bool{}
	}
	e.dateMacros[name] = found
	return found
}

// values computes the sort keys of a cite.
func (s *sorter) values(cite *Cite) []sortValue {
	out := make([]sortValue, len(s.keys), len(s.keys)+1)
	for i, k := range s.keys {
		c := s.e.newCtx(cite.Item, cite, s.bib)
		c.sorting = true
		c.sortKey = k
		out[i] = c.sortValue(k)
	}
	// The year-suffix, for the dated keys.
	suffix := 0
	if cite.State != nil {
		suffix = cite.State.YearSuffix
	}
	// A cite without one sorts after those with one, as in citeproc-js
	// ("Day 2005a, 2005b; Mian 2005" by date).
	return append(out, sortValue{raw: true, empty: suffix == 0, s: numberKey(suffix)})
}

func (c *ctx) sortValue(k *csl.SortKey) sortValue {
	if k.Macro != "" {
		m := c.style.Macros[k.Macro]
		if m == nil {
			return sortValue{empty: true}
		}
		s := sortText(Plain(c.elements(m.Children, "")))
		return sortValue{empty: s == "", s: s}
	}
	v := k.Variable
	switch csl.VariableKindOf(v) {
	case csl.NameVariable:
		ns := c.names(v)
		if len(ns) == 0 {
			return sortValue{empty: true}
		}
		opts := c.nameOptsFor(csl.NameOptions{})
		if _, shown := c.truncated(len(ns), opts); shown < len(ns) {
			ns = ns[:shown]
		}
		var parts []string
		for _, n := range ns {
			parts = append(parts, Plain(c.nameSortKey(n, opts)))
		}
		return sortValue{s: sortText(strings.Join(parts, " "))}
	case csl.DateVariable:
		d, ok := c.date(v)
		if !ok || d.Start.IsZero() {
			return sortValue{empty: true}
		}
		return sortValue{raw: true, s: dateKey(d, nil)}
	}
	s := c.variable(v)
	if s == "" {
		return sortValue{empty: true}
	}
	if csl.VariableKindOf(v) == csl.NumberVariable || v == "citation-number" {
		if num, err := value.ParseNumeric(s); err == nil && len(num.Parts) > 0 {
			return sortValue{raw: true, s: numberKey(num.Parts[0].N)}
		}
	}
	return sortValue{s: sortText(value.PlainText(s))}
}

// sortText prepares text for collation as citeproc-js does: punctuation
// and quotation marks are dropped ("“Title”", "[F]linders"), and runs of
// spaces collapse. An apostrophe after a letter is kept ("d’Wander" sorts
// before "de’ Frinkle"); one starting a word is not ("’t Horvath" sorts
// under T). Sort keys of dates and numbers ("+000000002000") keep their
// sign.
func sortText(s string) string {
	var b strings.Builder
	space := false
	letter := false // the last rune written is a letter
	for _, r := range s {
		switch {
		case (r == '\'' || r == '’') && letter && !space:
			b.WriteRune('’')
			letter = false
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '-':
			letter = unicode.IsLetter(r)
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		case unicode.IsSpace(r) || r == ',' || r == '.' || r == ';' || r == ':':
			space = true
		default:
			letter = false
		}
	}
	return b.String()
}

// compare compares two items' sort keys.
func (s *sorter) compare(a, b []sortValue) int {
	for i, k := range s.keys {
		x, y := a[i], b[i]
		switch {
		case x.empty && y.empty:
			continue
		case x.empty:
			return 1
		case y.empty:
			return -1
		}
		var c int
		if x.raw && y.raw {
			c = strings.Compare(x.s, y.s)
		} else {
			c = s.col.CompareString(x.s, y.s)
		}
		if k.Descending {
			c = -c
		}
		if c != 0 {
			return c
		}
		if s.dated != nil && s.dated[i] {
			x, y := a[len(s.keys)], b[len(s.keys)]
			switch {
			case x.empty && !y.empty:
				return 1
			case y.empty && !x.empty:
				return -1
			}
			if c := strings.Compare(x.s, y.s); c != 0 {
				return c
			}
		}
	}
	return 0
}

// sortCites sorts cites stably by the sorter's keys.
func (s *sorter) sortCites(cites []*Cite) {
	if s == nil || len(cites) < 2 {
		return
	}
	vals := make(map[*Cite][]sortValue, len(cites))
	for _, c := range cites {
		vals[c] = s.values(c)
	}
	sort.SliceStable(cites, func(i, j int) bool {
		if cites[i].run != cites[j].run {
			return cites[i].run < cites[j].run
		}
		return s.compare(vals[cites[i]], vals[cites[j]]) < 0
	})
}
