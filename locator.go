package citeproc

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/front-matter/citeproc/internal/csl"
)

// ParseLocator splits the text after a cite's key, as in Pandoc's
// "[@doe2020, pp. 33-35 and passim]", into a locator label (a CSL locator
// term such as "page" or "chapter"), the locator ("33-35") and a suffix
// (" and passim"). The label may be any form of a locator term in the
// processor's locale ("p.", "pp.", "page", "chap.", "§"); a locator
// without a label is a page. The locator is a run of words that contain
// a digit, or are roman numerals after a label ("chap. iv"), joined by
// "-", "–", ",", "&" or "and".
// Braces force a locator: "{ii, A, D-Z}", "p. {x}" or "{p. x}". Text that has no locator is
// returned as the suffix, with empty label and locator.
func (p *Processor) ParseLocator(s string) (label, locator, suffix string) {
	rest := strings.TrimLeftFunc(s, unicode.IsSpace)
	label, rest = p.matchLabel(rest)
	if strings.HasPrefix(rest, "{") {
		if end := strings.IndexByte(rest, '}'); end > 0 {
			inner := rest[1:end]
			if label == "" {
				if label, inner = p.matchLabel(inner); label == "" {
					label = "page"
				}
			}
			return label, inner, rest[end+1:]
		}
	}
	locator, after := scanLocator(rest, label != "")
	if locator == "" {
		return "", "", s
	}
	if label == "" {
		label = "page"
	}
	return label, locator, after
}

// matchLabel removes a leading locator term from s, the longest match
// first, and returns its name.
func (p *Processor) matchLabel(s string) (string, string) {
	p.labelsOnce.Do(p.buildLabels)
	lower := strings.ToLower(s)
	for _, l := range p.labels {
		if !strings.HasPrefix(lower, l.text) {
			continue
		}
		rest := s[len(l.text):]
		// The term must end there: "p. 3", "p.3", "page 3", "§3", not
		// "pages" matched as "page".
		if r := firstRune(rest); rest != "" && unicode.IsLetter(r) && !strings.HasSuffix(l.text, ".") {
			continue
		}
		return l.name, strings.TrimLeftFunc(rest, unicode.IsSpace)
	}
	return "", s
}

type labelForm struct{ text, name string }

// buildLabels collects every form of every locator term in the locale,
// longest first.
func (p *Processor) buildLabels() {
	seen := map[string]bool{}
	for _, name := range csl.LocatorNames() {
		for _, form := range []csl.TermForm{csl.FormLong, csl.FormShort, csl.FormSymbol} {
			for _, plural := range []bool{false, true} {
				t, ok := p.eng.Locale.Term(name, form, plural)
				t = strings.ToLower(strings.TrimSpace(t))
				if !ok || t == "" || seen[t] {
					continue
				}
				seen[t] = true
				p.labels = append(p.labels, labelForm{t, name})
			}
		}
	}
	slices.SortStableFunc(p.labels, func(a, b labelForm) int { return len(b.text) - len(a.text) })
}

var (
	// numberWord is a word with a digit; romanWord a roman numeral.
	numberWord = regexp.MustCompile(`^[\p{L}\p{N}.:/]*\p{N}[\p{L}\p{N}.:/]*`)
	romanWord  = regexp.MustCompile(`^(?i:[ivxlcdm]+)\b`)
	// locatorSep joins locator words.
	locatorSep = regexp.MustCompile(`^\s*(?:-|–|,|&|\band\b)\s*`)
)

// scanLocator returns the locator at the start of s and the rest. Roman
// numerals count only with roman, so that "did it" is not a locator.
func scanLocator(s string, roman bool) (string, string) {
	word := func(s string) string {
		if w := numberWord.FindString(s); w != "" || !roman {
			return w
		}
		return romanWord.FindString(s)
	}
	w := word(s)
	if w == "" {
		return "", s
	}
	end := len(w)
	for {
		sep := locatorSep.FindString(s[end:])
		if sep == "" {
			break
		}
		next := word(s[end+len(sep):])
		if next == "" {
			break
		}
		end += len(sep) + len(next)
	}
	return s[:end], s[end:]
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// legalTypes keep their locators as given.
var legalTypes = map[string]bool{"bill": true, "gazette": true, "legislation": true, "regulation": true, "treaty": true}

// labelInLocator moves a leading locator abbreviation into the label, as
// citeproc-js does: locator "vol. 1, fol. 186" with no label (or "page")
// becomes label "volume", locator "1, fol. 186".
func labelInLocator(itemType, label, locator string) (string, string) {
	if label == "sub verbo" {
		// citeproc-js accepts the term name with a space.
		label = "sub-verbo"
	}
	if locator == "" || (label != "" && label != "page") || legalTypes[itemType] {
		return label, locator
	}
	abbr, rest, ok := strings.Cut(locator, ". ")
	if !ok {
		return label, locator
	}
	term, known := csl.LocatorAbbrevs[abbr]
	if !known || !csl.IsLocator(term) {
		return label, locator
	}
	if rest = strings.TrimLeftFunc(rest, unicode.IsSpace); rest == "" {
		return label, locator
	}
	return term, rest
}
