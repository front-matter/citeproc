package render

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// mergedPunct is citeproc-js's table for two punctuation marks that meet at
// an element boundary (CSL.Output.Queue.adjust, LtoR_MAP): the left mark,
// then the right one, give the result. A pair that is not listed keeps
// both marks; a repeated mark is kept once.
var mergedPunct = map[rune]map[rune]string{
	'!': {'.': "!", '?': "!?", ':': "!", ',': "!,", ';': "!;"},
	'?': {'!': "?!", '.': "?", ':': "?", ',': "?,", ';': "?;"},
	'.': {'!': ".!", '?': ".?", ':': ".:", ',': ".,", ';': ".;"},
	':': {'!': "!", '?': "?", '.': ":", ',': ":,", ';': ":;"},
	',': {'!': ",!", '?': ",?", ':': ",:", '.': ",.", ';': ",;"},
	';': {'!': "!", '?': "?", ':': ";", ',': ";,", '.': ";"},
}

func isPunct(r rune) bool { _, ok := mergedPunct[r]; return ok }

// tidy fixes punctuation where leaves meet, following hayagriva's push_str
// and citeproc-js's merge table:
//
//   - with punctInQuote, a period or comma after a closing quotation mark
//     moves inside it;
//   - two adjacent spaces collapse, and a space before ".,])" is dropped;
//   - two punctuation marks merge (". ." → ".", "? ." → "?").
//
// Verbatim leaves are left alone.
func tidy(n *Node, punctInQuote bool) {
	var ls []*Node
	n.leaves(func(l *Node) { ls = append(ls, l) })
	prevIdx := -1
	for i, next := range ls {
		if next.Text == "" {
			continue
		}
		if prevIdx < 0 {
			prevIdx = i
			continue
		}
		prev := ls[prevIdx]
		if !prev.Verbatim && !next.Verbatim {
			if punctInQuote && prev.Quote == 2 && !prev.stay {
				moveIntoQuote(ls[:prevIdx], next)
			}
			joinLeaves(prev, next)
		}
		if next.Text != "" {
			prevIdx = i
		}
	}
}

// moveIntoQuote moves a leading period or comma of next to the end of the
// last leaf inside the quotation marks (the last non-empty leaf of inner).
func moveIntoQuote(inner []*Node, next *Node) {
	r, size := utf8.DecodeRuneInString(next.Text)
	if r != '.' && r != ',' {
		return
	}
	for k := len(inner) - 1; k >= 0; k-- {
		in := inner[k]
		if in.Text == "" || in.Quote == 2 {
			continue
		}
		if in.Quote == 1 {
			return
		}
		next.Text = next.Text[size:]
		mark := &Node{Text: string(r)}
		joinLeaves(in, mark)
		in.Text += mark.Text
		return
	}
}

// joinLeaves applies the space and punctuation rules to the boundary
// between prev and next.
func joinLeaves(prev, next *Node) {
	if next.Text == "" || prev.Text == "" {
		return
	}
	last, lsize := utf8.DecodeLastRuneInString(prev.Text)
	first, fsize := utf8.DecodeRuneInString(next.Text)
	if unicode.IsSpace(last) {
		switch {
		case unicode.IsSpace(first):
			next.Text = strings.TrimLeftFunc(next.Text, unicode.IsSpace)
			return
		case first == '.' || first == ',' || first == ']' || first == ')':
			prev.Text = strings.TrimRightFunc(prev.Text, unicode.IsSpace)
			if prev.Text == "" {
				return
			}
			last, lsize = utf8.DecodeLastRuneInString(prev.Text)
		}
	}
	if !isPunct(last) || !isPunct(first) {
		return
	}
	if last == first {
		next.Text = next.Text[fsize:]
		return
	}
	if m, ok := mergedPunct[last][first]; ok {
		prev.Text = prev.Text[:len(prev.Text)-lsize] + m
		next.Text = next.Text[fsize:]
	}
}
