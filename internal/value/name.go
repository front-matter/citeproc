package value

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Name is a CSL-JSON name. A name is either personal (Family and Given,
// with optional particles and suffix) or literal (Literal, for institutions
// and other names that are rendered as is).
type Name struct {
	Family              string `json:"family,omitempty"`
	Given               string `json:"given,omitempty"`
	DroppingParticle    string `json:"dropping-particle,omitempty"`
	NonDroppingParticle string `json:"non-dropping-particle,omitempty"`
	Suffix              string `json:"suffix,omitempty"`
	CommaSuffix         bool   `json:"comma-suffix,omitempty"`
	StaticOrdering      bool   `json:"static-ordering,omitempty"`
	Literal             string `json:"literal,omitempty"`
	// ParseNames is false when the input sets "parse-names": false, which
	// turns off particle and suffix parsing for this name.
	ParseNames bool `json:"-"`
}

// IsLiteral reports whether n is rendered as a single literal string.
func (n Name) IsLiteral() bool { return n.Literal != "" }

// Normalize returns n with particles and the suffix split out of Family and
// Given, following the behaviour of citeproc-js when "parse-names" is not
// false (CSL.NameOutput._parseName and CSL.parseParticles; reimplemented,
// not translated, since citeproc-js is CPAL/AGPL licensed):
//
//   - A family name in double quotes is used as is, without the quotes.
//   - A family name with no given name and nothing else becomes a literal.
//     (citeproc-js does this only for names it has marked as institutions;
//     CSL-JSON has no such flag, so we keep the family name instead.)
//   - Otherwise, if there is no non-dropping particle, leading words of
//     Family that start in lower case become the non-dropping particle
//     ("van der Berg" → "van der" + "Berg"); a part of Given after a comma
//     becomes the suffix ("John, Jr." → "John" + "Jr.", and ",!" sets
//     comma-suffix); and trailing lower-case words of Given become the
//     dropping particle ("Ludwig van" → "Ludwig" + "van").
//
// Names that already carry particle fields, as Zotero and Better BibTeX
// export them, are kept (port-map §9, #15).
func (n Name) Normalize() Name {
	if n.Literal != "" {
		return n
	}
	if len(n.Family) >= 2 && strings.HasPrefix(n.Family, `"`) && strings.HasSuffix(n.Family, `"`) {
		n.Family = n.Family[1 : len(n.Family)-1]
		return n
	}
	if !n.ParseNames || n.NonDroppingParticle != "" || n.Family == "" || n.Given == "" {
		return n
	}
	family, particles := splitLeadingParticles(n.Family)
	n.Family = family
	if p := trimParticle(particles); p != "" {
		n.NonDroppingParticle = p
	}
	n.parseSuffix()
	given, particles := splitTrailingParticles(n.Given)
	n.Given = given
	if p := strings.TrimSpace(particles); p != "" {
		n.DroppingParticle = p
	}
	return n
}

// A particle in a family name ends in a space, a hyphen or an apostrophe:
// "van ", "al-", "d'".
var familyParticle = regexp.MustCompile(`^([^ ]+(?:-|\x{02bb}|\x{2019}| |') *)(.+)$`)

// splitLeadingParticles removes leading lower-case words from a family
// name. It returns the remaining name and the particles as written,
// including their trailing separators.
func splitLeadingParticles(s string) (rest, particles string) {
	rest = s
	for {
		m := familyParticle.FindStringSubmatch(rest)
		if m == nil || !startsLower(m[1]) {
			return rest, particles
		}
		particles += m[1]
		rest = m[2]
	}
}

// splitTrailingParticles removes trailing lower-case words from a given
// name: "Ludwig van" → "Ludwig", "van".
func splitTrailingParticles(s string) (rest, particles string) {
	rest = s
	var found []string
	for {
		i := strings.LastIndexAny(strings.TrimRight(rest, " "), " ")
		if i < 0 {
			break
		}
		word := strings.TrimRight(rest[i+1:], " ")
		head := rest[:i]
		// citeproc-js also splits after "ʻ " and "’ ", which this covers:
		// the apostrophe stays at the end of the preceding word.
		if word == "" || !startsLower(word) || strings.TrimSpace(head) == "" {
			break
		}
		found = append([]string{word}, found...)
		rest = head
	}
	return strings.TrimRight(rest, " "), strings.Join(found, " ")
}

// startsLower reports whether the first letter of s, after leading
// hyphens, apostrophes and spaces, is not upper case. Characters with no
// case, such as CJK, do not count as lower case.
func startsLower(s string) bool {
	s = strings.TrimLeft(s, "-'\u02bb\u2019 \t")
	r, _ := utf8.DecodeRuneInString(s)
	return r != utf8.RuneError && unicode.ToUpper(r) != r
}

// trimParticle trims a joined particle list, keeping a trailing space after
// a final apostrophe ("d' " stays "d' ") as citeproc-js's trimLast does.
func trimParticle(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasSuffix(s, " ") && (strings.HasSuffix(t, "'") || strings.HasSuffix(t, "\u2019")) {
		return t + " "
	}
	return t
}

var suffixComma = regexp.MustCompile(`\s*,!*\s*`)

// parseSuffix moves the part of Given after a comma into Suffix, unless a
// suffix is already set. A literal "et al." becomes the dropping particle,
// as in citeproc-js.
func (n *Name) parseSuffix() {
	if n.Suffix != "" || n.Given == "" {
		return
	}
	loc := suffixComma.FindStringIndex(n.Given)
	if loc == nil {
		return
	}
	suffix := n.Given[loc[1]:]
	comma := strings.Join(strings.Fields(n.Given[loc[0]:loc[1]]), "")
	if strings.ReplaceAll(suffix, ".", "") == "et al" && n.DroppingParticle == "" {
		n.DroppingParticle = suffix
	} else {
		n.CommaSuffix = n.CommaSuffix || len(comma) == 2
		n.Suffix = suffix
	}
	n.Given = n.Given[:loc[0]]
}

// Initialize renders a given name for a style's initialize-with option,
// following citeproc-js. The name is split at spaces, periods and hyphens:
//
//   - a part followed by a period is an abbreviation and is kept as
//     written ("Ph." stays "Ph", "Me." stays "Me");
//   - with initialize, other parts starting with a capital become their
//     first letter ("John" → "J", "ME" → "M");
//   - without it (initialize="false"), only single letters count as
//     initials ("M E" → "M.E." with "."), and words are kept;
//   - lower-case parts (particles) are kept whole.
//
// Initials are followed by with, whose trailing spaces are dropped at the
// end and before a word. With hyphen (initialize-with-hyphen, the
// default), hyphenated initials keep the hyphen ("Hans-Joseph" → "H.-J.").
func Initialize(given, with string, initialize, hyphen bool) string {
	var b strings.Builder
	sepTrim := strings.TrimRight(with, " \t")
	parts := splitGiven(given)
	initial := make([]bool, len(parts))
	for i, p := range parts {
		switch {
		case p.lower && p.afterHyphen && initialize:
			// citeproc-js drops a lower-case part of a hyphenated name
			// ("Guo-ping" → "G").
			parts[i].text = ""
			continue
		case p.lower:
		case p.period:
			initial[i] = true
		case initialize:
			initial[i] = true
			parts[i].text = initialOf(p.text)
		default:
			initial[i] = firstGrapheme(p.text) == p.text
		}
	}
	kept := parts[:0]
	keptInitial := initial[:0]
	for i, p := range parts {
		if p.text != "" {
			kept = append(kept, p)
			keptInitial = append(keptInitial, initial[i])
		}
	}
	parts, initial = kept, keptInitial
	for i, p := range parts {
		if i > 0 {
			switch {
			case p.afterHyphen && hyphen && initial[i-1] && initial[i]:
				b.WriteString(sepTrim + "-")
			case p.afterHyphen && !initial[i-1] && !initial[i]:
				b.WriteByte('-')
			case initial[i-1] && initial[i]:
				b.WriteString(with)
			case initial[i-1]:
				b.WriteString(sepTrim + " ")
			default:
				b.WriteByte(' ')
			}
		}
		b.WriteString(p.text)
	}
	if n := len(parts); n > 0 && initial[n-1] {
		b.WriteString(sepTrim)
	}
	return strings.TrimRight(b.String(), " \t")
}

type givenPart struct {
	text        string
	lower       bool
	period      bool // followed by a period
	afterHyphen bool
}

// splitGiven splits a given name at spaces, hyphens and periods.
func splitGiven(s string) []givenPart {
	var parts []givenPart
	afterHyphen := false
	start := -1
	flush := func(end int) {
		if start >= 0 {
			t := s[start:end]
			parts = append(parts, givenPart{text: t, lower: startsLower(t), afterHyphen: afterHyphen})
			afterHyphen = false
			start = -1
		}
	}
	for i, r := range s {
		switch {
		case r == '-':
			flush(i)
			afterHyphen = len(parts) > 0
		case r == '.':
			flush(i)
			if n := len(parts); n > 0 {
				parts[n-1].period = true
			}
		case unicode.IsSpace(r):
			flush(i)
		case start < 0:
			start = i
		}
	}
	flush(len(s))
	return parts
}

// initialOf returns the initial of a name part: its first letter, or for
// a part starting with two capitals and then a lower-case letter
// (Mongolian "TSerendorjiin") the first two letters, the second
// lower-cased ("Ts").
func initialOf(s string) string {
	rs := []rune(s)
	if len(rs) >= 3 && unicode.IsUpper(rs[0]) && unicode.IsUpper(rs[1]) && unicode.IsLower(rs[2]) {
		return string(rs[0]) + string(unicode.ToLower(rs[1]))
	}
	return firstGrapheme(s)
}

// firstGrapheme returns the first letter of s with any combining marks that
// follow it.
func firstGrapheme(s string) string {
	_, size := utf8.DecodeRuneInString(s)
	for size < len(s) {
		r, n := utf8.DecodeRuneInString(s[size:])
		if !unicode.Is(unicode.Mn, r) {
			break
		}
		size += n
	}
	return s[:size]
}
