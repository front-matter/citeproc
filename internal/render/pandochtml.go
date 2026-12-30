package render

import (
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
)

// PandocHTML returns n as HTML in the form Pandoc writes citeproc output:
// <em>, <strong>, <sup>, <sub>, <u> and <span class="smallcaps">, nested
// as given (Pandoc has no flip-flop: italic inside italic is <em> inside
// <em>, and a reset to normal is dropped); <span class="nodecoration">
// and <span class="nocase"> for those spans in rich text; quoted text in a <span>; <div class="csl-..."> for
// display. Text is escaped with named entities (&amp; &lt; &gt;).
func PandocHTML(n *Node) string {
	var b strings.Builder
	writePandocHTML(&b, n, false)
	return b.String()
}

var pandocEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func writePandocHTML(b *strings.Builder, n *Node, inLink bool) {
	if n == nil || n.empty() {
		return
	}
	if n.Display != "" {
		b.WriteString(`<div class="csl-` + string(n.Display) + `">`)
		defer b.WriteString("</div>")
	}
	if n.Link != "" && !inLink {
		inLink = true
		b.WriteString(`<a href="` + strings.ReplaceAll(pandocEscaper.Replace(n.Link), `"`, "&quot;") + `"`)
		if n.LinkRole != "" {
			b.WriteString(` role="` + n.LinkRole + `"`)
		}
		b.WriteString(">")
		defer b.WriteString("</a>")
	}
	open, closing := pandocTags(n)
	b.WriteString(open)
	if n.Children == nil {
		writeSuperscripts(b, pandocEscaper.Replace(n.Text))
	} else {
		for _, c := range n.Children {
			writePandocHTML(b, c, inLink)
		}
	}
	b.WriteString(closing)
}

// pandocTags returns the tags around n, outermost first.
func pandocTags(n *Node) (open, closing string) {
	f := n.Fmt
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
	}
	if f.FontWeight == csl.WeightBold {
		add("<strong>", "</strong>")
	}
	if f.FontStyle == csl.StyleItalic || f.FontStyle == csl.StyleOblique {
		add("<em>", "</em>")
	}
	if f.FontVariant == csl.VariantSmallCaps {
		add(`<span class="smallcaps">`, "</span>")
	}
	if f.TextDecoration == csl.DecorationUnderline {
		add("<u>", "</u>")
	}
	if n.NoCaseSpan {
		add(`<span class="nocase">`, "</span>")
	}
	if n.NoDecor {
		add(`<span class="nodecoration">`, "</span>")
	}
	if len(n.Children) > 0 && n.Children[0].Quote == 1 {
		add("<span>", "</span>") // Pandoc's Quoted, as its citeproc writes it
	}
	return strings.Join(o, ""), strings.Join(c, "")
}
