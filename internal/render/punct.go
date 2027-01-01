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
//   - without it, a period after the closing mark is dropped if the quoted
//     text ends a sentence itself ("‘Why?’." → "‘Why?’");
//   - two adjacent spaces collapse, and a space before ".,])" is dropped;
//   - two punctuation marks merge (". ." → ".", "? ." → "?").
//
// Verbatim leaves are left alone.
func tidy(n *Node, punctInQuote bool) {
	var ls []*Node
	n.leaves(func(l *Node) { ls = append(ls, l) })
	prevIdx, quoteIdx := -1, -1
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
			if prev.Quote == 2 && !prev.stay {
				if punctInQuote {
					moveIntoQuote(ls[:prevIdx], next)
				} else {
					dropAfterQuote(ls[:prevIdx], next)
				}
			}
			joinLeaves(prev, next)
			// A merge right after a closing quotation mark ("”:" and
			// "!" → "”!") may leave movable punctuation there.
			if punctInQuote && quoteIdx >= 0 && quoteIdx == prevIdx-1 {
				moveIntoQuote(ls[:quoteIdx], prev)
			}
		}
		if next.Text != "" {
			if prev.Quote == 2 && !prev.stay {
				quoteIdx = prevIdx
			} else {
				quoteIdx = -1
			}
			prevIdx = i
		}
	}
}

// moveIntoQuote moves a leading period, comma, exclamation or question
// mark of next to the end of the last leaf inside the quotation marks (the
// last non-empty leaf of inner), as citeproc-js does.
func moveIntoQuote(inner []*Node, next *Node) {
	r, size := utf8.DecodeRuneInString(next.Text)
	movable := r == '.' || r == ',' || r == '!' || r == '?'
	if !movable && r != ':' && r != ';' {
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
		if !movable {
			// A colon or semicolon stays outside, unless the quoted
			// text's own punctuation absorbs it ("“Why?”:" → "“Why?”").
			p, _ := utf8.DecodeLastRuneInString(in.Text)
			if m, ok := mergedPunct[p][r]; ok && m == string(p) {
				next.Text = next.Text[size:]
			}
			return
		}
		next.Text = next.Text[size:]
		mark := &Node{Text: string(r)}
		joinLeaves(in, mark)
		in.Text += mark.Text
		return
	}
}

// dropAfterQuote removes a leading period of next if the last leaf inside the
// quotation marks (the last non-empty leaf of inner) ends with a period,
// exclamation or question mark, as citeproc-js does.
func dropAfterQuote(inner []*Node, next *Node) {
	if !strings.HasPrefix(next.Text, ".") {
		return
	}
	for k := len(inner) - 1; k >= 0; k-- {
		in := inner[k]
		if in.Text == "" || in.Quote == 2 {
			continue
		}
		if in.Quote == 0 && strings.ContainsAny(in.Text[len(in.Text)-1:], ".!?") {
			next.Text = next.Text[1:]
		}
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
		case first == '\n' || last == '\n':
			// A line break is kept: styles use "&#x0A;" delimiters and
			// values to lay out blocks.
		case unicode.IsSpace(first):
			next.Text = strings.TrimLeftFunc(next.Text, func(r rune) bool { return unicode.IsSpace(r) && r != '\n' })
			return
		case first == ']' || first == ')':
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
		if m == string(last)+string(first) {
			return // both kept: each stays inside its own formatting
		}
		prev.Text = prev.Text[:len(prev.Text)-lsize] + m
		next.Text = next.Text[fsize:]
	}
}
