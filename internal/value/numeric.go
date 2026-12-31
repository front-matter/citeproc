package value

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ported from hayagriva src/types/numeric.rs (0.10.1).

// Delimiter separates the numbers of a multi-number Numeric.
type Delimiter int

const (
	// NoDelimiter follows the last number.
	NoDelimiter Delimiter = iota
	// Comma is ",", rendered ", ".
	Comma
	// Ampersand is "&", rendered " & ".
	Ampersand
	// Hyphen is "-" or "–" (any run of hyphens), rendered "–".
	Hyphen
)

// String returns the delimiter as it is rendered.
func (d Delimiter) String() string {
	switch d {
	case Comma:
		return ", "
	case Ampersand:
		return " & "
	case Hyphen:
		return "–"
	}
	return ""
}

// NumPart is one number of a Numeric and the delimiter after it.
type NumPart struct {
	N     int
	Delim Delimiter
}

// Numeric is a parsed number variable: an optional prefix, one or more
// numbers joined by delimiters, and an optional suffix, as in "S10", "2nd",
// "34, 37–39" or "第 6 册".
type Numeric struct {
	Parts  []NumPart
	Prefix string
	Suffix string // includes the whitespace between the last number and it

	// zeros holds the leading zeros of each number after the first, whose
	// zeros are in Prefix. It is nil if there are none.
	zeros []string
}

// Errors returned by ParseNumeric.
var (
	ErrNoNumber          = errors.New("no number found")
	ErrTrailingText      = errors.New("unexpected characters after suffix")
	errInvalidDelimiter  = errors.New("not a delimiter")
	errNumberOutOfBounds = errors.New("number out of bounds")
	errIdentifier        = errors.New("hyphen of an identifier, not of a range")
)

// ParseNumeric parses s as a numeric value. Strings that are not numeric
// ("11E201", "1.36", "spring") return an error; callers keep them as text.
//
// As in citeproc-js, identifiers with a hyphen are not numeric either: a
// hyphen after a prefix is no minus sign ("RFC-2119"), and numbers after a
// prefix that isn't a plain word are not a range ("TR-2024-017", "SP 800-53").
func ParseNumeric(s string) (Numeric, error) {
	sc := scanner{s: s}
	sc.eatSpace()

	// Prefix: non-numeric characters, then leading zeros. A lone "0" stays
	// the value.
	start := sc.i
	sc.eatWhile(func(r rune) bool { return !unicode.IsNumber(r) && r != '-' })
	zeroStart := sc.i
	sc.eatWhile(func(r rune) bool { return r == '0' })
	if sc.i > zeroStart {
		if r, ok := sc.peek(); !ok || !unicode.IsNumber(r) {
			sc.i-- // uneat the last zero
		}
	}
	prefix := s[start:sc.i]
	if r, ok := sc.peek(); ok && r == '-' && prefix != "" {
		return Numeric{}, errIdentifier
	}

	first, err := sc.number()
	if err != nil {
		return Numeric{}, err
	}
	spaceAfter := sc.eatSpace()

	var parts []NumPart
	zeros := []string{""}
	if r, ok := sc.peek(); ok && isNumDelimiter(r) {
		sc.next()
		sc.eatWhile(isNumDelimiter)
		parts = append(parts, NumPart{first, delimiterOf(r)})
		for {
			sc.eatSpace()
			zeros = append(zeros, sc.leadingZeros())
			n, err := sc.number()
			if err != nil {
				return Numeric{}, err
			}
			sc.eatSpace()
			d, err := parseDelimiter(sc.eatWhile(isNumDelimiter))
			if err != nil {
				parts = append(parts, NumPart{n, NoDelimiter})
				break
			}
			parts = append(parts, NumPart{n, d})
		}
	} else {
		parts = []NumPart{{first, NoDelimiter}}
	}

	sc.eatSpace()
	post := sc.eatWhile(func(r rune) bool { return !unicode.IsNumber(r) && !unicode.IsSpace(r) })
	if sc.i < len(s) {
		return Numeric{}, ErrTrailingText
	}
	n := Numeric{Parts: parts, Prefix: prefix}
	if strings.Join(zeros, "") != "" {
		n.zeros = zeros
	}
	if n.hasRange() && strings.ContainsFunc(prefix, func(r rune) bool { return r != '0' && !unicode.IsLetter(r) }) {
		return Numeric{}, errIdentifier
	}
	if post != "" {
		n.Suffix = spaceAfter + post
	}
	return n, nil
}

func isNumDelimiter(r rune) bool { return r == ',' || r == '&' || r == '-' || r == '–' }

func delimiterOf(r rune) Delimiter {
	switch r {
	case ',':
		return Comma
	case '&':
		return Ampersand
	}
	return Hyphen
}

// parseDelimiter accepts one delimiter character, or any run that starts
// with a hyphen ("--").
func parseDelimiter(s string) (Delimiter, error) {
	r, size := utf8.DecodeRuneInString(s)
	if s == "" || (r != '-' && len(s) > size) {
		return NoDelimiter, errInvalidDelimiter
	}
	return delimiterOf(r), nil
}

// IsSingle reports whether n is one plain number with no prefix or suffix,
// and returns it.
func (n Numeric) IsSingle() (int, bool) {
	if n.Prefix != "" || n.Suffix != "" || len(n.Parts) != 1 {
		return 0, false
	}
	return n.Parts[0].N, true
}

// IsPlural reports whether a label for n takes the plural form. For
// "number-of-*" variables a single number other than 1 is plural.
func (n Numeric) IsPlural(numberOf bool) bool {
	if len(n.Parts) == 1 {
		return numberOf && n.Parts[0].N != 1
	}
	return true
}

// hasRange reports whether a hyphen joins two of the numbers.
func (n Numeric) hasRange() bool {
	for _, p := range n.Parts {
		if p.Delim == Hyphen {
			return true
		}
	}
	return false
}

// Zeros returns the leading zeros of the number at index i. Those of the
// first number are part of Prefix.
func (n Numeric) Zeros(i int) string {
	if n.zeros == nil {
		return ""
	}
	return n.zeros[i]
}

// RangeDelimiter returns what joins the numbers of a range: an en dash, or a
// hyphen if they have a prefix ("D23-1045"), as in citeproc-js.
func (n Numeric) RangeDelimiter() string {
	if strings.Trim(n.Prefix, "0") != "" {
		return "-"
	}
	return Hyphen.String()
}

// String renders n with its delimiters' display forms.
func (n Numeric) String() string {
	var b strings.Builder
	b.WriteString(n.Prefix)
	for i, p := range n.Parts {
		b.WriteString(n.Zeros(i))
		b.WriteString(strconv.Itoa(p.N))
		if p.Delim == Hyphen {
			b.WriteString(n.RangeDelimiter())
		} else {
			b.WriteString(p.Delim.String())
		}
	}
	b.WriteString(n.Suffix)
	return b.String()
}

// Compare orders numerics by their numbers, element by element, as CSL
// sorting does. It returns -1, 0 or +1.
func (n Numeric) Compare(o Numeric) int {
	for i := 0; i < len(n.Parts) && i < len(o.Parts); i++ {
		switch a, b := n.Parts[i].N, o.Parts[i].N; {
		case a < b:
			return -1
		case a > b:
			return 1
		}
	}
	switch {
	case len(n.Parts) < len(o.Parts):
		return -1
	case len(n.Parts) > len(o.Parts):
		return 1
	}
	return 0
}

// scanner is a small rune cursor shared by the parsers in this package.
type scanner struct {
	s string
	i int
}

func (sc *scanner) peek() (rune, bool) {
	if sc.i >= len(sc.s) {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(sc.s[sc.i:])
	return r, true
}

func (sc *scanner) next() rune {
	r, size := utf8.DecodeRuneInString(sc.s[sc.i:])
	sc.i += size
	return r
}

func (sc *scanner) eatIf(r rune) bool {
	if p, ok := sc.peek(); ok && p == r {
		sc.next()
		return true
	}
	return false
}

func (sc *scanner) eatWhile(pred func(rune) bool) string {
	start := sc.i
	for {
		r, ok := sc.peek()
		if !ok || !pred(r) {
			break
		}
		sc.next()
	}
	return sc.s[start:sc.i]
}

func (sc *scanner) eatSpace() string { return sc.eatWhile(unicode.IsSpace) }

// leadingZeros reads the zeros before a number, but not a zero that is the
// number itself.
func (sc *scanner) leadingZeros() string {
	zeros := sc.eatWhile(func(r rune) bool { return r == '0' })
	if zeros == "" {
		return ""
	}
	if r, ok := sc.peek(); !ok || !unicode.IsNumber(r) {
		sc.i--
		return zeros[1:]
	}
	return zeros
}

// number reads an optionally negative run of digits. Like hayagriva, it
// consumes any Unicode number characters but only converts ASCII digits, so
// "١٢" is not a number.
func (sc *scanner) number() (int, error) {
	start := sc.i
	neg := sc.eatIf('-')
	digits := sc.eatWhile(unicode.IsNumber)
	n, err := strconv.ParseInt(digits, 10, 32)
	if err != nil {
		sc.i = start
		if digits != "" && isASCIIDigits(digits) {
			return 0, errNumberOutOfBounds
		}
		return 0, ErrNoNumber
	}
	if neg {
		n = -n
	}
	return int(n), nil
}

func isASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
