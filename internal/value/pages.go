package value

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Ported from hayagriva src/types/page.rs (0.10.1) and citationberg's
// PageRangeFormat::format (0.7.0, src/lib.rs), which follows Pandoc's
// citeproc.

// PagePartKind says what a PagePart holds.
type PagePartKind int

const (
	// SinglePage is one page, in Start.
	SinglePage PagePartKind = iota
	// PageRange is a range from Start to End.
	PageRange
	// EscapedRange is a range written "1\-4": it is always rendered
	// expanded, whatever the style's page-range-format.
	EscapedRange
	// PageComma is a "," separator.
	PageComma
	// PageAmpersand is a "&" separator.
	PageAmpersand
)

// PagePart is one page, range or separator of PageRanges.
type PagePart struct {
	Kind       PagePartKind
	Start, End Numeric
}

// PageRanges is a parsed page variable, as in "12-15, 18 & 20".
type PageRanges struct {
	Parts []PagePart
}

// Errors returned by ParsePageRanges.
var (
	ErrMalformedPages = errors.New("page range malformed")
	errEmptyPages     = errors.New("page range is empty")
)

// ParsePageRanges parses a page variable. Values that are not numeric, such
// as "11E201" or "1.36", return an error; callers keep them as text.
func ParsePageRanges(s string) (PageRanges, error) {
	var pr PageRanges
	for _, g := range splitPageGroups(s) {
		p, err := parsePagePart(g)
		if err != nil {
			return PageRanges{}, err
		}
		pr.Parts = append(pr.Parts, p)
	}
	if len(pr.Parts) == 0 {
		return PageRanges{}, errEmptyPages
	}
	return pr, nil
}

// splitPageGroups splits s before and after every "," and "&", as
// hayagriva's group_by does.
func splitPageGroups(s string) []string {
	var groups []string
	isSep := func(r rune) bool { return r == ',' || r == '&' }
	start := 0
	prev, _ := utf8.DecodeRuneInString(s)
	for i, r := range s {
		if i == 0 {
			continue
		}
		if isSep(prev) || isSep(r) {
			groups = append(groups, s[start:i])
			start = i
		}
		prev = r
	}
	if start < len(s) {
		groups = append(groups, s[start:])
	}
	return groups
}

func parsePagePart(s string) (PagePart, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return PagePart{}, errEmptyPages
	case s == "&":
		return PagePart{Kind: PageAmpersand}, nil
	case s == ",":
		return PagePart{Kind: PageComma}, nil
	case strings.Contains(s, `\-`):
		halves := strings.Split(s, `\-`)
		if len(halves) != 2 {
			return PagePart{}, ErrMalformedPages
		}
		return pageRange(EscapedRange, halves[0], halves[1])
	}
	halves := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '–' })
	// FieldsFunc drops empty fields; count the dashes to keep "5-" an error.
	dashes := strings.Count(s, "-") + strings.Count(s, "–")
	switch {
	case dashes == 0:
		n, err := ParseNumeric(s)
		if err != nil {
			return PagePart{}, err
		}
		return PagePart{Kind: SinglePage, Start: n}, nil
	case dashes == 1 && len(halves) == 2:
		return pageRange(PageRange, halves[0], halves[1])
	case dashes == 1:
		return PagePart{}, ErrNoNumber
	}
	return PagePart{}, ErrMalformedPages
}

func pageRange(kind PagePartKind, start, end string) (PagePart, error) {
	a, err := ParseNumeric(strings.TrimSpace(start))
	if err != nil {
		return PagePart{}, err
	}
	b, err := ParseNumeric(strings.TrimSpace(end))
	if err != nil {
		return PagePart{}, err
	}
	return PagePart{Kind: kind, Start: a, End: b}, nil
}

// First returns the first page, for the page-first variable.
func (pr PageRanges) First() (Numeric, bool) {
	for _, p := range pr.Parts {
		if p.Kind == SinglePage || p.Kind == PageRange || p.Kind == EscapedRange {
			return p.Start, true
		}
	}
	return Numeric{}, false
}

// IsPlural reports whether a label for pr takes the plural form: any real
// range, or more than one page.
func (pr PageRanges) IsPlural() bool {
	count := 0
	for _, p := range pr.Parts {
		switch p.Kind {
		case SinglePage, EscapedRange:
			// "327\-30" is one page label with a hyphen, not a range,
			// as in citeproc-js.
			count++
		case PageRange:
			if p.Start.String() != p.End.String() {
				return true
			}
			count++
		}
	}
	return count > 1
}

// PageRangeFormat is the style's page-range-format option.
type PageRangeFormat string

// The CSL 1.0.2 page range formats (Appendix V of the specification).
const (
	Chicago15  PageRangeFormat = "chicago"
	Chicago16  PageRangeFormat = "chicago-16"
	Expanded   PageRangeFormat = "expanded"
	Minimal    PageRangeFormat = "minimal"
	MinimalTwo PageRangeFormat = "minimal-two"
)

// FormatRange renders the range start–end in format f, joined by sep
// (usually the locale's page-range-delimiter term, "–" if empty).
func FormatRange(f PageRangeFormat, start, end, sep string) string {
	if sep == "" {
		sep = "–"
	}
	start, end = strings.TrimSpace(start), strings.TrimSpace(end)
	startPre, x := splitDigitSuffix(start)
	endPre, y := splitDigitSuffix(end)
	if startPre != endPre {
		return start + sep + end
	}
	// A shorter y is shorthand ("101-7"): restore x's leading digits.
	if len(y) < len(x) {
		y = x[:len(x)-len(y)] + y
	}
	head := startPre + x + sep
	switch f {
	case Chicago15, Chicago16:
		switch {
		case len(x) < 3 || strings.HasSuffix(x, "00"):
			return head + y
		case x[len(x)-2] == '0':
			return head + minimal(1, x, y)
		case f == Chicago15 && len(x) == 4 && changedDigits(x, y) >= 3:
			return head + y
		}
		return head + minimal(2, x, y)
	case Minimal:
		return head + minimal(1, x, y)
	case MinimalTwo:
		return head + minimal(2, x, y)
	}
	return head + startPre + y // Expanded
}

func splitDigitSuffix(s string) (pre, digits string) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	return s[:i], s[i:]
}

// changedDigits counts the digits that differ between x and y from the
// back, stopping at the first that is equal (as citationberg does).
func changedDigits(x, y string) int {
	if len(x) < len(y) {
		x = strings.Repeat(" ", len(y)-len(x)) + x
	}
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[len(x)-1-i] == y[len(y)-1-i] {
			return i
		}
	}
	return len(x)
}

// minimal returns the digits of y that differ from x, but at least thresh
// digits.
func minimal(thresh int, x, y string) string {
	if len(y) > len(x) {
		return y
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	changed := y[i:]
	if len(changed) < thresh && len(y) >= thresh {
		return y[len(y)-thresh:]
	}
	return changed
}
