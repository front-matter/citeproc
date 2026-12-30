package render

import (
	"fmt"
	"slices"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

func (c *ctx) dateEl(d *csl.Date) *Node {
	date, ok := c.date(d.Variable)
	if !ok {
		c.called(false)
		return nil
	}
	parts, delim := c.dateParts(d)
	if c.sorting {
		c.called(true)
		return leaf(dateKey(date, parts))
	}
	var content *Node
	switch {
	case date.Literal != "" && date.Start.IsZero():
		// In place of the year, as in citeproc-js: a style that renders
		// the month and day on their own must not repeat it.
		if slices.ContainsFunc(parts, func(p *csl.DatePart) bool { return p.Name == csl.PartYear }) {
			content = c.richText(date.Literal)
		}
	default:
		content = c.renderDate(date, parts, delim)
	}
	// A date whose selected parts are all missing counts as empty.
	c.called(!content.empty())
	if content.empty() {
		return nil
	}
	c.used(d.Variable)
	applyCase(content, d.TextCase, c.english, c.special)
	if d.IsLocalized() {
		// A localized date's own formatting and affixes come from the
		// locale; the style's cs:date adds its own around them.
		if lf := c.loc.DateFormat(d.Form); lf != nil {
			content = c.wrap(content, lf.Formatting, lf.Affixes, "", false)
		}
	}
	return c.wrap(content, d.Formatting, d.Affixes, d.Display, false)
}

// dateParts returns the date parts to render, in order, and the delimiter
// between them. A localized date takes its parts from the locale, with the
// style's cs:date-part attributes (except name and order) overriding them,
// and keeps only the parts date-parts selects.
func (c *ctx) dateParts(d *csl.Date) ([]*csl.DatePart, string) {
	if !d.IsLocalized() {
		return d.Parts, d.Delimiter
	}
	lf := c.loc.DateFormat(d.Form)
	if lf == nil {
		return nil, ""
	}
	sel := d.DateParts
	if sel == "" {
		sel = csl.PartsYearMonthDay
	}
	var out []*csl.DatePart
	for _, lp := range lf.Parts {
		switch {
		case lp.Name == csl.PartDay && sel != csl.PartsYearMonthDay,
			lp.Name == csl.PartMonth && sel == csl.PartsYear:
			continue
		}
		p := *lp
		for _, sp := range d.Parts {
			if sp.Name != lp.Name {
				continue
			}
			if sp.Form != "" {
				p.Form = sp.Form
			}
			if sp.RangeDelimiter != nil {
				p.RangeDelimiter = sp.RangeDelimiter
			}
			if sp.Prefix != "" || sp.Suffix != "" {
				p.Affixes = sp.Affixes
			}
			if sp.Formatting != (csl.Formatting{}) {
				p.Formatting = sp.Formatting
			}
			if sp.StripPeriods {
				p.StripPeriods = true
			}
			if sp.TextCase != "" {
				p.TextCase = sp.TextCase
			}
		}
		out = append(out, &p)
	}
	return out, lf.Delimiter
}

// renderDate renders a date or date range with the given parts. A range
// collapses the parts the two dates share: "May 3–5, 2020", "May 3–June
// 5, 2020", "May 3, 2020–June 5, 2021". The dates may differ in
// precision: "2017–February 2018".
func (c *ctx) renderDate(d value.Date, parts []*csl.DatePart, delim string) *Node {
	start := c.datePartsFor(d.Start, d.Season, parts)
	if !d.Range {
		return join(start, delim)
	}
	if d.End.IsZero() {
		return seq(join(start, delim), leaf(rangeDelim(parts, csl.PartYear)))
	}
	end := c.datePartsFor(d.End, d.EndSeason, parts)
	diff := csl.PartDay
	switch {
	case d.Start.Year != d.End.Year:
		diff = csl.PartYear
	case d.Start.Month != d.End.Month, d.Season != d.EndSeason:
		diff = csl.PartMonth
	}
	inRange := func(p *csl.DatePart) bool {
		switch diff {
		case csl.PartYear:
			return true
		case csl.PartMonth:
			return p.Name != csl.PartYear
		}
		return p.Name == csl.PartDay
	}
	first, last := -1, -1
	for i, p := range parts {
		if inRange(p) && (start[i] != nil || end[i] != nil) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return join(start, delim)
	}
	var out []*Node
	out = append(out, start[:first]...)
	from := join(start[first:last+1], delim)
	to := join(end[first:last+1], delim)
	switch {
	case from.empty():
		out = append(out, to)
	case to.empty(), Plain(from) == Plain(to) && !hasYear(parts[first:last+1]):
		// The dates may still differ in a year rendered elsewhere:
		// "2017–2018, March 2".
		out = append(out, from)
	default:
		stripOuterAffixes(from, to)
		out = append(out, seq(from, leaf(rangeDelim(parts, diff)), to))
	}
	out = append(out, start[last+1:]...)
	return join(out, delim)
}

// hasYear reports whether parts include the year.
func hasYear(parts []*csl.DatePart) bool {
	return slices.ContainsFunc(parts, func(p *csl.DatePart) bool { return p.Name == csl.PartYear })
}

// stripOuterAffixes drops the suffix of the range start and the prefix of
// the range end, so the range delimiter joins the dates directly.
func stripOuterAffixes(from, to *Node) {
	var last, first *Node
	from.leaves(func(l *Node) { last = l })
	to.leaves(func(l *Node) {
		if first == nil {
			first = l
		}
	})
	if last != nil && last.affix {
		last.Text = ""
	}
	if first != nil && first.affix {
		first.Text = ""
	}
}

// rangeDelim returns the range-delimiter of the date part named diff,
// "–" by default.
func rangeDelim(parts []*csl.DatePart, diff csl.DatePartName) string {
	for _, p := range parts {
		if p.Name == diff && p.RangeDelimiter != nil {
			return *p.RangeDelimiter
		}
	}
	return "–"
}

// datePartsFor renders each part of dp; a part the date lacks is nil.
func (c *ctx) datePartsFor(dp value.DatePart, season int, parts []*csl.DatePart) []*Node {
	out := make([]*Node, len(parts))
	for i, p := range parts {
		out[i] = c.datePart(dp, season, p)
	}
	return out
}

func (c *ctx) datePart(dp value.DatePart, season int, p *csl.DatePart) *Node {
	var s string
	switch p.Name {
	case csl.PartYear:
		if dp.Year == 0 {
			return nil
		}
		s = c.year(dp.Year, p.Form)
		if st := c.state(); st.YearSuffix > 0 && !c.suffixDone && c.e != nil && c.e.implicitYearSuffix() {
			s += yearSuffix(st.YearSuffix)
			c.suffixDone = true
		}
	case csl.PartMonth:
		switch {
		case dp.Month > 0:
			s = c.month(dp.Month, p.Form)
		case season > 0:
			s = c.term(fmt.Sprintf("season-%02d", season), csl.FormLong, false)
		}
	case csl.PartDay:
		if dp.Day == 0 {
			return nil
		}
		s = c.day(dp.Day, dp.Month, p.Form)
	}
	content := leaf(s)
	if content == nil {
		return nil
	}
	if p.StripPeriods {
		stripPeriods(content)
	}
	applyCase(content, p.TextCase, c.english, c.special)
	return c.wrapAffix(content, p.Formatting, p.Affixes)
}

// wrapAffix is wrap for date parts: the affix leaves are marked so range
// rendering can trim them.
func (c *ctx) wrapAffix(content *Node, f csl.Formatting, a csl.Affixes) *Node {
	n := content
	if !f.IsZero() {
		n = &Node{Children: []*Node{n}, Fmt: f}
	}
	var kids []*Node
	if a.Prefix != "" {
		kids = append(kids, &Node{Text: a.Prefix, affix: true})
	}
	kids = append(kids, n)
	if a.Suffix != "" {
		kids = append(kids, &Node{Text: a.Suffix, affix: true})
	}
	return &Node{Children: kids}
}

func (c *ctx) year(y int, form string) string {
	switch {
	case y < 0:
		return itoa(-y) + c.term("bc", csl.FormLong, false)
	case y < 1000:
		return itoa(y) + c.term("ad", csl.FormLong, false)
	case form == "short":
		return fmt.Sprintf("%02d", y%100)
	}
	return itoa(y)
}

func (c *ctx) month(m int, form string) string {
	switch form {
	case "numeric":
		return itoa(m)
	case "numeric-leading-zeros":
		return fmt.Sprintf("%02d", m)
	case "short":
		return c.term(fmt.Sprintf("month-%02d", m), csl.FormShort, false)
	}
	return c.term(fmt.Sprintf("month-%02d", m), csl.FormLong, false)
}

func (c *ctx) day(d, month int, form string) string {
	switch form {
	case "numeric-leading-zeros":
		return fmt.Sprintf("%02d", d)
	case "ordinal":
		if d != 1 && c.loc.LimitDayOrdinalsToDay1() {
			return itoa(d)
		}
		return itoa(d) + c.loc.Ordinal(d, c.loc.Gender(fmt.Sprintf("month-%02d", month)))
	}
	return itoa(d)
}
