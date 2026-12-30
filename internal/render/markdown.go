package render

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/front-matter/citeproc/internal/csl"
)

// Markdown returns n as Pandoc Markdown, as Pandoc's citeproc writes it:
// *italic*, **bold**, ^superscript^, ~subscript~, [small caps]{.smallcaps},
// [underlined]{.underline}, links as [text](url) or <url>, and displays
// as [text]{.csl-block}. Text is escaped so that it reads back as text.
//
// Formatting is written in runs of leaves with the same formatting, so a
// format switched off inside another ("Book with Italic inside", italic
// with a normal "Italic") closes and reopens the outer one, which Markdown
// can't nest.
func Markdown(n *Node) string { return escapeLineStart(MarkdownInline(n)) }

// MarkdownInline is Markdown for text that doesn't start a line, such as
// the parts of a bibliography entry in brackets: it leaves "1. " as it is.
func MarkdownInline(n *Node) string {
	var leaves []mdLeaf
	flattenMarkdown(n, mdState{}, nil, &leaves)
	return writeMarkdownLeaves(leaves, 0)
}

// mdState is the formatting in effect on a leaf.
type mdState struct {
	italic, bold, smallCaps, underline bool
	align                              csl.VerticalAlign // sup, sub or ""
}

// mdLeaf is a run of text with its formatting and the links and displays
// around it, outermost first.
type mdLeaf struct {
	text  string
	st    mdState
	boxes []*Node
}

func flattenMarkdown(n *Node, st mdState, boxes []*Node, out *[]mdLeaf) {
	if n == nil || n.empty() {
		return
	}
	if n.Display != "" || n.Link != "" && !inLink(boxes) {
		boxes = append(boxes[:len(boxes):len(boxes)], n)
	}
	st = markdownState(n, st)
	if n.Children != nil {
		for _, c := range n.Children {
			flattenMarkdown(c, st, boxes, out)
		}
		return
	}
	// Superscript characters ("1ᵉʳ") are written as superscripts, as in
	// HTML.
	start := 0
	for i, r := range n.Text {
		sup, ok := superscripts[r]
		if !ok {
			continue
		}
		if start < i {
			*out = append(*out, mdLeaf{n.Text[start:i], st, boxes})
		}
		s := st
		s.align = csl.AlignSup
		*out = append(*out, mdLeaf{sup, s, boxes})
		start = i + utf8.RuneLen(r)
	}
	if start < len(n.Text) {
		*out = append(*out, mdLeaf{n.Text[start:], st, boxes})
	}
}

// inLink reports whether boxes hold a link, inside which a link is
// written as text, as in HTML.
func inLink(boxes []*Node) bool {
	for _, b := range boxes {
		if b.Link != "" {
			return true
		}
	}
	return false
}

// markdownState returns the formatting inside n, given the formatting in
// effect: tags' rules, without the markup.
func markdownState(n *Node, st mdState) mdState {
	f := n.Fmt
	if n.NoDecor {
		st.italic, st.bold, st.smallCaps, st.underline = false, false, false, false
	}
	switch {
	case n.Flip && f.FontStyle == csl.StyleItalic && st.italic:
		st.italic = false
	case f.FontStyle == csl.StyleItalic || f.FontStyle == csl.StyleOblique:
		st.italic = true
	case f.FontStyle == csl.StyleNormal:
		st.italic = false
	}
	switch {
	case n.Flip && f.FontWeight == csl.WeightBold && st.bold:
		st.bold = false
	case f.FontWeight == csl.WeightBold:
		st.bold = true
	case f.FontWeight == csl.WeightNormal || f.FontWeight == csl.WeightLight:
		st.bold = false
	}
	switch {
	case n.Flip && f.FontVariant == csl.VariantSmallCaps && st.smallCaps:
		st.smallCaps = false
	case f.FontVariant == csl.VariantSmallCaps:
		st.smallCaps = true
	case f.FontVariant == csl.VariantNormal:
		st.smallCaps = false
	}
	switch f.TextDecoration {
	case csl.DecorationUnderline:
		st.underline = true
	case csl.DecorationNone:
		st.underline = false
	}
	switch f.VerticalAlign {
	case csl.AlignSup, csl.AlignSub:
		st.align = f.VerticalAlign
	case csl.AlignBaseline:
		st.align = ""
	}
	return st
}

// writeMarkdownLeaves writes leaves, which share the boxes before depth.
// Consecutive leaves in the same link or display are written inside it.
func writeMarkdownLeaves(leaves []mdLeaf, depth int) string {
	var b strings.Builder
	for i := 0; i < len(leaves); {
		var box *Node
		if len(leaves[i].boxes) > depth {
			box = leaves[i].boxes[depth]
		}
		j := i + 1
		for j < len(leaves) && boxAt(leaves[j], depth) == box {
			j++
		}
		if box == nil {
			b.WriteString(writeMarkdownRuns(leaves[i:j], 0))
		} else {
			b.WriteString(wrapBox(box, writeMarkdownLeaves(leaves[i:j], depth+1)))
		}
		i = j
	}
	return b.String()
}

func boxAt(l mdLeaf, depth int) *Node {
	if len(l.boxes) > depth {
		return l.boxes[depth]
	}
	return nil
}

// wrapBox writes a link or display around s.
func wrapBox(n *Node, s string) string {
	if n.Link != "" {
		if s == escapeMarkdown(n.Link) && isAutolink(n.Link) {
			return "<" + n.Link + ">"
		}
		s = "[" + s + "](" + linkDestination(n.Link) + ")"
	}
	if n.Display != "" {
		s = "[" + s + "]{.csl-" + string(n.Display) + "}"
	}
	return s
}

func isAutolink(u string) bool {
	return (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !strings.ContainsAny(u, " <>")
}

// linkDestination writes a URL as a link destination, in angle brackets
// if it has spaces or parentheses.
func linkDestination(u string) string {
	if strings.ContainsAny(u, " ()<>") {
		return "<" + strings.NewReplacer("<", "%3C", ">", "%3E").Replace(u) + ">"
	}
	return u
}

// The formats are nested in this order, outermost first, so that runs
// share their outer markup: "*a **b***".
const (
	levelAlign = iota
	levelItalic
	levelBold
	levelSmallCaps
	levelUnderline
	levels
)

func formatAt(st mdState, level int) any {
	switch level {
	case levelAlign:
		return st.align
	case levelItalic:
		return st.italic
	case levelBold:
		return st.bold
	case levelSmallCaps:
		return st.smallCaps
	}
	return st.underline
}

// writeMarkdownRuns writes leaves grouped by their formats from level on.
func writeMarkdownRuns(leaves []mdLeaf, level int) string {
	if level == levels {
		var b strings.Builder
		for _, l := range leaves {
			b.WriteString(escapeMarkdown(l.text))
		}
		return b.String()
	}
	var b strings.Builder
	for i := 0; i < len(leaves); {
		v := formatAt(leaves[i].st, level)
		j := i + 1
		for j < len(leaves) && formatAt(leaves[j].st, level) == v {
			j++
		}
		b.WriteString(wrapFormat(leaves[i].st, level, writeMarkdownRuns(leaves[i:j], level+1)))
		i = j
	}
	return b.String()
}

// wrapFormat writes the markup for st's format at level around s, with
// the spaces at either end outside it, where Markdown needs them.
func wrapFormat(st mdState, level int, s string) string {
	var open, closing string
	switch level {
	case levelAlign:
		switch st.align {
		case csl.AlignSup:
			open, closing = "^", "^"
		case csl.AlignSub:
			open, closing = "~", "~"
		}
	case levelItalic:
		if st.italic {
			open, closing = "*", "*"
		}
	case levelBold:
		if st.bold {
			open, closing = "**", "**"
		}
	case levelSmallCaps:
		if st.smallCaps {
			open, closing = "[", "]{.smallcaps}"
		}
	case levelUnderline:
		if st.underline {
			open, closing = "[", "]{.underline}"
		}
	}
	if open == "" {
		return s
	}
	inner := strings.TrimSpace(s)
	if inner == "" {
		return s
	}
	if open == "^" || open == "~" {
		// Pandoc's superscripts and subscripts can't hold a bare space.
		inner = strings.ReplaceAll(inner, " ", `\ `)
	}
	lead := s[:strings.Index(s, strings.TrimLeftFunc(s, unicode.IsSpace))]
	trail := s[len(strings.TrimRightFunc(s, unicode.IsSpace)):]
	return lead + open + inner + closing + trail
}

// escapeMarkdown escapes the characters that would read as Markdown, as
// Pandoc does: "\*star\* \[study\]". An "_" inside a word, or an "@" in
// one, stays as it is.
func escapeMarkdown(s string) string {
	var b strings.Builder
	var prev rune
	for i, r := range s {
		next, _ := utf8.DecodeRuneInString(s[i+utf8.RuneLen(r):])
		switch r {
		case '\\', '*', '[', ']', '`', '^', '~', '$', '<', '>', '|':
			b.WriteByte('\\')
		case '_':
			if !isWordRune(prev) || !isWordRune(next) {
				b.WriteByte('\\')
			}
		case '@':
			// "@key" at the start of a word is a citation.
			if !isWordRune(prev) && (isWordRune(next) || next == '{') {
				b.WriteByte('\\')
			}
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// escapeLineStart escapes what would start a block at the start of s:
// a list marker ("1. ", "(2) ", "- "), a thematic break ("---"), a
// heading or a block quote.
func escapeLineStart(s string) string {
	blankAt := func(i int) bool { return i >= len(s) || s[i] == ' ' || s[i] == '\t' }
	if len(s) > 2 && s[0] == '(' {
		// Pandoc's fancy lists: "(2) ".
		i := 1
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i > 1 && i < len(s) && s[i] == ')' && blankAt(i+1) {
			return `\` + s
		}
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i < len(s) && (s[i] == '.' || s[i] == ')') && blankAt(i+1) {
		return s[:i] + `\` + s[i:]
	}
	if s == "" {
		return s
	}
	switch s[0] {
	case '#', '>', ':':
		return `\` + s
	case '-', '+', '=':
		if blankAt(1) || strings.Trim(s, "-= \t") == "" {
			return `\` + s
		}
	}
	return s
}
