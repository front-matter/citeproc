// Package render turns a CSL style, a locale and items into an output tree,
// and writes the tree as HTML (matching citeproc-js) or plain text.
//
// The tree keeps formatting, quotes and display on inner nodes and text on
// leaves. Affixes and delimiters are ordinary leaves outside the formatted
// node they belong to, as CSL requires. Punctuation is tidied once, over the
// leaves in reading order, after the tree is complete (see punct.go).
package render

import (
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
)

// Node is one node of the output tree. A node with Children is an inner
// node; a node without is a leaf holding Text.
type Node struct {
	Text     string
	Children []*Node

	Fmt     csl.Formatting
	Display csl.Display

	// Flip marks formatting from rich text in the input (<i>, <b>, <sc>):
	// inside text that already has the format, it switches it off, as
	// citeproc-js's flip-flop does.
	Flip bool
	// NoDecor resets inherited formatting (<span class="nodecor">).
	NoDecor bool
	// NoCase protects the leaf from text-case transforms.
	NoCase bool
	// NoCaseSpan marks the node of a <span class="nocase"> in rich text,
	// which PandocHTML keeps.
	NoCaseSpan bool
	// Verbatim protects the leaf from punctuation tidying and text-case
	// (URLs, DOIs).
	Verbatim bool
	// Quote marks the open (1) and close (2) quotation-mark leaves of a
	// quoted node.
	Quote int8

	affix bool // a date-part affix (see stripOuterAffixes)
	term  bool // a cs:text term, capitalized after a sentence prefix
	// Link is an href: in HTML, the node is wrapped in <a href="…">.
	Link string
	// LinkRole, if set, is the link's ARIA role, such as "doc-biblioref".
	LinkRole string
	// stay marks the closing quotation mark of a cite affix: citeproc-js
	// doesn't move punctuation into it.
	stay bool
}

// leaf returns a text leaf, or nil for empty text.
func leaf(s string) *Node {
	if s == "" {
		return nil
	}
	return &Node{Text: s}
}

// seq returns an inner node holding the non-nil children, nil if there are
// none, or the only child.
func seq(children ...*Node) *Node {
	var kept []*Node
	for _, c := range children {
		if !c.empty() {
			kept = append(kept, c)
		}
	}
	switch len(kept) {
	case 0:
		return nil
	case 1:
		return kept[0]
	}
	return &Node{Children: kept}
}

// join returns the non-empty nodes separated by delim leaves.
func join(nodes []*Node, delim string) *Node {
	var out []*Node
	for _, n := range nodes {
		if n.empty() {
			continue
		}
		if len(out) > 0 && delim != "" {
			out = append(out, leaf(delim))
		}
		out = append(out, n)
	}
	return seq(out...)
}

// empty reports whether n renders no text.
func (n *Node) empty() bool {
	if n == nil {
		return true
	}
	if n.Children == nil {
		return n.Text == ""
	}
	for _, c := range n.Children {
		if !c.empty() {
			return false
		}
	}
	return true
}

// leaves calls fn for every leaf of n in reading order.
func (n *Node) leaves(fn func(*Node)) {
	if n == nil {
		return
	}
	if n.Children == nil {
		fn(n)
		return
	}
	for _, c := range n.Children {
		c.leaves(fn)
	}
}

// Plain returns n's text without formatting. Block displays start and end
// a line.
func Plain(n *Node) string {
	var b strings.Builder
	writePlain(&b, n)
	return strings.TrimSpace(b.String())
}

func writePlain(b *strings.Builder, n *Node) {
	if n == nil {
		return
	}
	if n.Children == nil {
		b.WriteString(n.Text)
		return
	}
	block := n.Display == csl.DisplayBlock
	if block && b.Len() > 0 {
		b.WriteByte('\n')
	}
	for _, c := range n.Children {
		writePlain(b, c)
	}
	if block {
		b.WriteByte('\n')
	}
}

// fmtState is the formatting in effect while writing HTML.
type fmtState struct {
	italic, bold, smallCaps, underline bool
	// inLink is set inside a link, where another link would be invalid:
	// a URL in a cite linked to its entry is written as text, as Pandoc
	// does.
	inLink bool
}

// HTML returns n as HTML in citeproc-js's form: <i>, <b>, <sup>, <sub>, and
// <span style="..."> for the other formats; <div class="csl-..."> for
// display. Text is escaped as citeproc-js does (&#38; &#60; &#62;).
func HTML(n *Node) string {
	var b strings.Builder
	writeHTML(&b, n, fmtState{})
	return b.String()
}

func writeHTML(b *strings.Builder, n *Node, st fmtState) {
	if n == nil || n.empty() {
		return
	}
	if n.Display != "" {
		b.WriteString(`<div class="csl-` + string(n.Display) + `">`)
		defer b.WriteString("</div>")
	}
	if n.Link != "" && !st.inLink {
		st.inLink = true
		b.WriteString(`<a href="` + strings.ReplaceAll(escape(n.Link), `"`, "&#34;") + `"`)
		if n.LinkRole != "" {
			b.WriteString(` role="` + n.LinkRole + `"`)
		}
		b.WriteString(">")
		defer b.WriteString("</a>")
	}
	open, closing, st := tags(n, st)
	b.WriteString(open)
	if n.Children == nil {
		writeSuperscripts(b, escape(n.Text))
	} else {
		for _, c := range n.Children {
			writeHTML(b, c, st)
		}
	}
	b.WriteString(closing)
}

// tags returns the opening and closing tags for n's formatting, given the
// formatting in effect, and the formatting inside n.
func tags(n *Node, st fmtState) (open, closing string, inner fmtState) {
	f := n.Fmt
	if n.NoDecor {
		if st.italic {
			f.FontStyle = csl.StyleNormal
		}
		if st.bold {
			f.FontWeight = csl.WeightNormal
		}
		if st.smallCaps {
			f.FontVariant = csl.VariantNormal
		}
		if st.underline {
			f.TextDecoration = csl.DecorationNone
		}
	}
	if n.Flip {
		if f.FontStyle == csl.StyleItalic && st.italic {
			f.FontStyle = csl.StyleNormal
		}
		if f.FontWeight == csl.WeightBold && st.bold {
			f.FontWeight = csl.WeightNormal
		}
		if f.FontVariant == csl.VariantSmallCaps && st.smallCaps {
			f.FontVariant = csl.VariantNormal
		}
	}
	var o, c []string
	add := func(start, end string) {
		o = append(o, start)
		c = append([]string{end}, c...)
	}
	switch f.VerticalAlign {
	case csl.AlignSup:
		add("<sup>", "</sup>")
	case csl.AlignSub:
		add("<sub>", "</sub>")
	case csl.AlignBaseline:
		add(`<span class="baseline">`, "</span>")
	}
	switch f.FontWeight {
	case csl.WeightBold:
		if !st.bold {
			add("<b>", "</b>")
			st.bold = true
		}
	case csl.WeightNormal:
		if st.bold {
			add(`<span style="font-weight:normal;">`, "</span>")
			st.bold = false
		}
	case csl.WeightLight:
		add(`<span style="font-weight:light;">`, "</span>")
		st.bold = false
	}
	switch f.FontStyle {
	case csl.StyleItalic:
		if !st.italic {
			add("<i>", "</i>")
			st.italic = true
		}
	case csl.StyleOblique:
		add(`<span style="font-style:oblique;">`, "</span>")
		st.italic = true
	case csl.StyleNormal:
		if st.italic {
			add(`<span style="font-style:normal;">`, "</span>")
			st.italic = false
		}
	}
	switch f.FontVariant {
	case csl.VariantSmallCaps:
		if !st.smallCaps {
			add(`<span style="font-variant:small-caps;">`, "</span>")
			st.smallCaps = true
		}
	case csl.VariantNormal:
		if st.smallCaps {
			add(`<span style="font-variant:normal;">`, "</span>")
			st.smallCaps = false
		}
	}
	switch f.TextDecoration {
	case csl.DecorationUnderline:
		if !st.underline {
			add(`<span style="text-decoration:underline;">`, "</span>")
			st.underline = true
		}
	case csl.DecorationNone:
		if st.underline {
			add(`<span style="text-decoration:none;">`, "</span>")
			st.underline = false
		}
	}
	return strings.Join(o, ""), strings.Join(c, ""), st
}

var htmlEscaper = strings.NewReplacer("&", "&#38;", "<", "&#60;", ">", "&#62;")

func escape(s string) string { return htmlEscaper.Replace(s) }

// Empty reports whether n renders no text.
func (n *Node) Empty() bool { return n.empty() }
