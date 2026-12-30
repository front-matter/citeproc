package render

import (
	"testing"

	"github.com/front-matter/citeproc/internal/csl"
)

func TestMarkdown(t *testing.T) {
	italic := csl.Formatting{FontStyle: csl.StyleItalic}
	bold := csl.Formatting{FontWeight: csl.WeightBold}
	fmtd := func(f csl.Formatting, children ...*Node) *Node { return &Node{Fmt: f, Children: children} }
	tests := []struct {
		name string
		n    *Node
		want string
	}{
		{"plain", leaf("Doe, 2020"), "Doe, 2020"},
		{"italic", seq(leaf("In "), fmtd(italic, leaf("Title")), leaf(".")), "In *Title*."},
		// Spaces go outside the markup.
		{"spaces", seq(leaf("a"), fmtd(italic, leaf(" b ")), leaf("c")), "a *b* c"},
		{"nested", fmtd(italic, leaf("a "), fmtd(bold, leaf("b"))), "*a **b***"},
		// A normal span in italics closes and reopens them.
		{"flip-flop", fmtd(italic, leaf("Book with "), &Node{Fmt: italic, Flip: true, Children: []*Node{leaf("Italic")}}, leaf(" inside")),
			"*Book with* Italic *inside*"},
		{"normal", fmtd(italic, leaf("a "), fmtd(csl.Formatting{FontStyle: csl.StyleNormal}, leaf("b"))), "*a* b"},
		{"nodecor", fmtd(bold, leaf("a "), &Node{NoDecor: true, Children: []*Node{leaf("b")}}), "**a** b"},
		{"sup and sub", seq(leaf("CO"), fmtd(csl.Formatting{VerticalAlign: csl.AlignSub}, leaf("2")),
			leaf(" E=mc"), fmtd(csl.Formatting{VerticalAlign: csl.AlignSup}, leaf("2 x"))), `CO~2~ E=mc^2\ x^`},
		{"superscript characters", leaf("1ᵉʳ"), "1^er^"},
		{"small caps and underline", seq(fmtd(csl.Formatting{FontVariant: csl.VariantSmallCaps}, leaf("nasa")),
			leaf(" "), fmtd(csl.Formatting{TextDecoration: csl.DecorationUnderline}, leaf("u"))), "[nasa]{.smallcaps} [u]{.underline}"},
		{"escapes", leaf(`a *star* [b] \ ` + "`c` ^d~ $5 <x> | Doe_Smith _e_ me@x @key"),
			`a \*star\* \[b\] \\ \` + "`c\\`" + ` \^d\~ \$5 \<x\> \| Doe_Smith \_e\_ me@x \@key`},
		{"link", &Node{Link: "#ref-a", Children: []*Node{leaf("Doe, "), fmtd(italic, leaf("T"))}}, "[Doe, *T*](#ref-a)"},
		{"autolink", &Node{Link: "https://doi.org/10.1/x_y", Children: []*Node{leaf("https://doi.org/10.1/x_y")}}, "<https://doi.org/10.1/x_y>"},
		{"link with parentheses", &Node{Link: "https://x.org/a_(b)", Children: []*Node{leaf("here")}}, "[here](<https://x.org/a_(b)>)"},
		// A link inside a link is text.
		{"nested link", &Node{Link: "#ref-a", Children: []*Node{leaf("Doe, "), &Node{Link: "https://x.org", Children: []*Node{leaf("https://x.org")}}}},
			"[Doe, https://x.org](#ref-a)"},
		{"display", seq(&Node{Display: csl.DisplayLeftMargin, Children: []*Node{leaf("1.")}}, leaf("x")), "[1.]{.csl-left-margin}x"},
		// What would start a block is escaped.
		{"list marker", leaf("1. Smith"), `1\. Smith`},
		{"bullet", leaf("- a"), `\- a`},
		{"heading", leaf("#hash"), `\#hash`},
		{"not a list", leaf("1.5 m"), "1.5 m"},
		{"fancy list", leaf("(2)"), `\(2)`},
		{"numbered", leaf("2) x"), `2\) x`},
		{"not a fancy list", leaf("(2a)"), "(2a)"},
		{"tab after the marker", leaf("1.\tx"), "1\\.\tx"},
		{"thematic break", leaf("---"), `\---`},
		{"dash in a word", leaf("-x"), "-x"},
		{"empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Markdown(tt.n); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
