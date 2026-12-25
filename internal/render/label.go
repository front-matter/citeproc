package render

import (
	"strings"
	"unicode"
)

// labelNameVariables are the name variables a generated citation-label
// takes its names from, in citeproc-js's order (CSL.NAME_VARIABLES).
var labelNameVariables = []string{
	"author", "chair", "collection-editor", "compiler", "composer", "container-author",
	"contributor", "curator", "director", "editor", "editor-translator", "editorial-director",
	"executive-producer", "guest", "host", "illustrator", "interviewer", "narrator",
	"organizer", "original-author", "performer", "producer", "recipient", "reviewed-author",
	"script-writer", "series-creator", "translator", "commenter",
}

// trigraph is citeproc-js's default citation-label pattern: by number of
// names (1, 2, 3, 4 or more), the letters taken from each family name,
// then the number of year digits.
var trigraph = []struct {
	letters []int
	year    int
}{
	{[]int{4}, 2},          // Aaaa00
	{[]int{2, 2}, 2},       // AaAa00
	{[]int{2, 1, 1}, 2},    // AaAA00
	{[]int{1, 1, 1, 1}, 2}, // AAAA00
}

// citationLabel generates a citation-label as citeproc-js does when the
// item has none: "Doe65", "RoNo78", "DEFG26".
func (c *ctx) citationLabel() string {
	cfg := trigraph[0]
	label := ""
	for _, v := range labelNameVariables {
		names := c.item.Names(v)
		if len(names) == 0 {
			continue
		}
		cfg = trigraph[min(len(names), len(trigraph))-1]
		for j, n := range names {
			if j == len(cfg.letters) {
				break
			}
			s := n.Family
			if n.NonDroppingParticle == "" {
				s = dropLowerWords(s)
			}
			if n.IsLiteral() {
				s = n.Literal
			}
			s = labelLetters(s)
			if s == "" {
				break
			}
			label += labelWord(s, cfg.letters[j])
		}
		break
	}
	if label == "" {
		var words []string
		for _, w := range strings.Fields(c.item.Var("title")) {
			if !stopWords[w] {
				words = append(words, w)
			}
		}
		if s := strings.Join(words, ""); s != "" {
			label = labelWord(s, trigraph[0].letters[0])
		}
	}
	year := "0000"
	if d, ok := c.item.Date("issued"); ok && d.Start.Year != 0 {
		year = itoa(d.Start.Year)
	}
	if len(year) > cfg.year {
		year = year[len(year)-cfg.year:]
	}
	return label + year
}

// dropLowerWords drops leading lower-case words (particles such as "von"
// in an unparsed family name).
func dropLowerWords(s string) string {
	for {
		w, rest, ok := strings.Cut(s, " ")
		if !ok || w == "" || !isLower([]rune(w)) {
			return s
		}
		s = rest
	}
}

// labelLetters keeps the letters of s, dropping a leading article.
func labelLetters(s string) string {
	lower := strings.ToLower(s)
	for _, a := range []string{"a ", "the ", "an "} {
		if strings.HasPrefix(lower, a) {
			s = s[len(a):]
			break
		}
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return r
		}
		return -1
	}, s)
}

// labelWord takes the first n letters of s, capitalized.
func labelWord(s string, n int) string {
	rs := []rune(s)
	if len(rs) > n {
		rs = rs[:n]
	}
	for i := range rs {
		if i == 0 {
			rs[i] = unicode.ToUpper(rs[i])
		} else {
			rs[i] = unicode.ToLower(rs[i])
		}
	}
	return string(rs)
}
