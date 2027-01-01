package render

import (
	"strings"
	"unicode"

	"github.com/front-matter/citeproc/internal/csl"
)

// stopWords are the words title case leaves lower-case unless they start
// or end the title or follow a colon. CSL 1.0.2 lists 26; citeproc-js,
// whose output the CSL test suite records, uses a longer list of English
// articles, conjunctions and prepositions (CSL.SKIP_WORDS), which this
// follows. Its multi-word entries ("according to") are left out.
var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a about above across afore after against al along alongside amid amidst
		among amongst an and anenst apropos apud around as aside astride at athwart atop barring before
		behind below beneath beside besides between beyond but by c ca circa d' de despite down during et
		except for forenenst from given in inside into lest like modulo near next nor notwithstanding of off
		on onto or out over per plus pro qua sans since so than the through thru throughout thruout till to
		toward towards under underneath until unto up upon v v. van versus via vis-à-vis von vs vs. with
		within without yet`) {
		stopWords[w] = true
	}
}

// applyCase transforms the text of n's leaves. english reports whether the
// item is in English: title case applies to English items only. NoCase and
// Verbatim leaves keep their text but still count for word boundaries. sc
// holds the language's case mappings (unicode.TurkishCase), nil for the
// default ones.
func applyCase(n *Node, tc csl.TextCase, english bool, sc unicode.SpecialCase) {
	if n == nil || tc == "" || (tc == csl.CaseTitle && !english) {
		return
	}
	var ls []*Node
	n.leaves(func(l *Node) { ls = append(ls, l) })
	var rs []rune
	var protect []bool
	var owner []int
	for i, l := range ls {
		for _, r := range l.Text {
			rs = append(rs, r)
			protect = append(protect, l.NoCase || l.Verbatim)
			owner = append(owner, i)
		}
	}
	switch tc {
	case csl.CaseLowercase:
		for i := range rs {
			if !protect[i] {
				rs[i] = sc.ToLower(rs[i])
			}
		}
	case csl.CaseUppercase:
		for i := range rs {
			if !protect[i] {
				rs[i] = sc.ToUpper(rs[i])
			}
		}
	case csl.CaseCapitalizeFirst:
		// As CSL 1.0.2 asks, only a lower-case word is capitalized: not
		// "arXiv", nor the ending of "5th".
		if ws := words(rs); len(ws) > 0 {
			w := ws[0]
			for w.start < w.end-1 && unicode.IsPunct(rs[w.start]) {
				w.start++ // an opening quote
			}
			if !protect[w.start] && isLower(rs[w.start:w.end]) {
				rs[w.start] = sc.ToUpper(rs[w.start])
			}
		}
	case csl.CaseCapitalizeAll:
		for _, w := range words(rs) {
			if !protect[w.start] && isLower(rs[w.start:w.end]) {
				rs[w.start] = sc.ToUpper(rs[w.start])
			}
		}
	case csl.CaseSentence:
		sentenceCase(rs, protect, sc)
	case csl.CaseTitle:
		titleCase(rs, protect, sc)
	}
	var b strings.Builder
	cur := 0
	for i, r := range rs {
		if owner[i] != cur {
			ls[cur].Text = b.String()
			b.Reset()
			for k := cur + 1; k < owner[i]; k++ {
				ls[k].Text = ""
			}
			cur = owner[i]
		}
		b.WriteRune(r)
	}
	if len(rs) > 0 {
		ls[cur].Text = b.String()
	}
}

type word struct{ start, end int }

// words splits rs at spaces and hyphens-free punctuation into words: runs
// of letters, digits, underscores and apostrophes.
func words(rs []rune) []word {
	var ws []word
	start := -1
	for i, r := range rs {
		in := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\'' || r == '’'
		switch {
		case in && start < 0:
			start = i
		case !in && start >= 0:
			ws = append(ws, word{start, i})
			start = -1
		}
	}
	if start >= 0 {
		ws = append(ws, word{start, len(rs)})
	}
	return ws
}

func isLower(rs []rune) bool {
	for _, r := range rs {
		if unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

func isUpper(rs []rune) bool {
	letters := false
	for _, r := range rs {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsLetter(r) {
			letters = true
		}
	}
	return letters
}

// sentenceCase follows CSL 1.0.2: an all-upper-case string is lower-cased
// except for its first character; otherwise only the first word is
// capitalized, if it is lower-case.
func sentenceCase(rs []rune, protect []bool, sc unicode.SpecialCase) {
	ws := words(rs)
	if len(ws) == 0 {
		return
	}
	// As citeproc-js, every word after the first is lower-cased and the
	// first is capitalized. An all-caps string is lower-cased first, as
	// CSL 1.0.2 asks ("ALL CAPS" → "All caps").
	from := ws[0].end
	if isUpper(rs) {
		from = 0
	}
	for i := from; i < len(rs); i++ {
		if !protect[i] {
			rs[i] = sc.ToLower(rs[i])
		}
	}
	w := ws[0]
	if !protect[w.start] {
		rs[w.start] = sc.ToUpper(rs[w.start])
	}
}

// titleCase follows CSL 1.0.2 as citeproc-js applies it: lower-case words
// are capitalized, except stop words that neither start nor end the
// string nor follow a colon; words with capitals are left alone (so "UK"
// stays "UK").
func titleCase(rs []rune, protect []bool, sc unicode.SpecialCase) {
	ws := words(rs)
	for k, w := range ws {
		if protect[w.start] || !isLower(rs[w.start:w.end]) {
			continue
		}
		// A stop word that starts a hyphenated compound is capitalized
		// ("Pro-Environmental"); inside one it is not ("Out-of-Fashion").
		stop := stopWords[string(rs[w.start:w.end])]
		if stop && w.end < len(rs) && rs[w.end] == '-' && (w.start == 0 || rs[w.start-1] != '-') {
			stop = false
		}
		if stop && k > 0 && k < len(ws)-1 && !afterColon(rs, ws[k-1].end, w.start) {
			continue
		}
		// As citeproc-js, a one-letter word is left alone unless it
		// starts the title or a subtitle ("07-x", "Shafi`i", "β-carotine").
		if w.end-w.start == 1 && k > 0 && !afterColon(rs, ws[k-1].end, w.start) {
			continue
		}
		rs[w.start] = sc.ToUpper(rs[w.start])
	}
}

// afterColon reports whether rs[from:to], the gap between two words,
// contains a colon (or another sentence-ending mark). A full stop before a
// comma ends an abbreviation ("gen. nov., the oldest").
func afterColon(rs []rune, from, to int) bool {
	gap := rs[from:to]
	for i, r := range gap {
		if r == '.' && i+1 < len(gap) && gap[i+1] == ',' {
			continue
		}
		if r == ':' || r == '?' || r == '!' || r == '.' {
			return true
		}
	}
	return false
}
