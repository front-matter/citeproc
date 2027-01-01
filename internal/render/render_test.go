package render

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/locale"
)

func TestHTML(t *testing.T) {
	italic := csl.Formatting{FontStyle: csl.StyleItalic}
	tests := []struct {
		name string
		n    *Node
		want string
	}{
		{"escape", leaf("A & B <c>"), "A &#38; B &#60;c&#62;"},
		{"italic", &Node{Children: []*Node{leaf("T")}, Fmt: italic}, "<i>T</i>"},
		{"bold italic", &Node{Children: []*Node{leaf("T")}, Fmt: csl.Formatting{FontStyle: csl.StyleItalic, FontWeight: csl.WeightBold}}, "<b><i>T</i></b>"},
		{"small caps", &Node{Children: []*Node{leaf("T")}, Fmt: csl.Formatting{FontVariant: csl.VariantSmallCaps}}, `<span style="font-variant:small-caps;">T</span>`},
		{"sup", &Node{Children: []*Node{leaf("2")}, Fmt: csl.Formatting{VerticalAlign: csl.AlignSup}}, "<sup>2</sup>"},
		{"normal inside italic", &Node{Fmt: italic, Children: []*Node{leaf("A "), {Children: []*Node{leaf("B")}, Fmt: csl.Formatting{FontStyle: csl.StyleNormal}}}}, `<i>A <span style="font-style:normal;">B</span></i>`},
		{"flip-flop", &Node{Fmt: italic, Children: []*Node{leaf("A "), {Children: []*Node{leaf("B")}, Fmt: italic, Flip: true}}}, `<i>A <span style="font-style:normal;">B</span></i>`},
		{"italic inside italic", &Node{Fmt: italic, Children: []*Node{leaf("A "), {Children: []*Node{leaf("B")}, Fmt: italic}}}, `<i>A B</i>`},
		{"display", &Node{Children: []*Node{leaf("x")}, Display: csl.DisplayBlock}, `<div class="csl-block">x</div>`},
		{"empty", &Node{Children: []*Node{leaf("")}, Fmt: italic}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HTML(tt.n); got != tt.want {
				t.Errorf("HTML = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlain(t *testing.T) {
	n := seq(leaf("A"), &Node{Children: []*Node{leaf("B")}, Display: csl.DisplayBlock}, leaf("C"))
	if got, want := Plain(n), "A\nB\nC"; got != want {
		t.Errorf("Plain = %q, want %q", got, want)
	}
}

func TestTidy(t *testing.T) {
	quoted := func(s string) *Node {
		return &Node{Children: []*Node{{Text: "“", Quote: 1}, leaf(s), {Text: "”", Quote: 2}}}
	}
	tests := []struct {
		name         string
		n            *Node
		punctInQuote bool
		want         string
	}{
		{"duplicate period", seq(leaf("Ed."), leaf(".")), false, "Ed."},
		{"question then period", seq(leaf("Why?"), leaf(". Next")), false, "Why? Next"},
		{"period then comma", seq(leaf("Ed."), leaf(", B")), false, "Ed., B"},
		{"colon then period", seq(leaf("A:"), leaf(".")), false, "A:"},
		{"double space", seq(leaf("A "), leaf(" B")), false, "A B"},
		{"space before comma kept, as citeproc-js does", seq(leaf("A "), leaf(", B")), false, "A , B"},
		{"space before parenthesis", seq(leaf("A "), leaf(")")), false, "A)"},
		{"punctuation into quotes", seq(quoted("Title"), leaf(". Next")), true, "“Title.” Next"},
		{"merge inside quotes", seq(quoted("Why?"), leaf(".")), true, "“Why?”"},
		{"punctuation outside quotes", seq(quoted("Title"), leaf(".")), false, "“Title”."},
		{"line break kept", seq(leaf("A\n"), leaf("\nB")), false, "A\n\nB"},
		{"exclamation into quotes", seq(quoted("Wow"), leaf("! Next")), true, "“Wow!” Next"},
		{"colon stays outside quotes", seq(quoted("Title"), leaf(": Next")), true, "“Title”: Next"},
		{"colon absorbed by quoted question mark", seq(quoted("Why?"), leaf(": Next")), true, "“Why?” Next"},
		{"merge after quote moves inside", seq(quoted("Title"), leaf(":"), leaf("! Next")), true, "“Title!” Next"},
		{"verbatim kept", seq(&Node{Text: "https://x.org/a.", Verbatim: true}, leaf(".")), false, "https://x.org/a.."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tidy(tt.n, tt.punctInQuote)
			if got := Plain(tt.n); got != tt.want {
				t.Errorf("tidy = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestApplyCase(t *testing.T) {
	tests := []struct {
		in   string
		tc   csl.TextCase
		want string
	}{
		{"the title of a book", csl.CaseTitle, "The Title of a Book"},
		{"out-of-fashion initiatives: a second story", csl.CaseTitle, "Out-of-Fashion Initiatives: A Second Story"},
		{"employee pro-environmental behavior", csl.CaseTitle, "Employee Pro-Environmental Behavior"},
		{"UK", csl.CaseTitle, "UK"},
		{"on the iPhone", csl.CaseTitle, "On the iPhone"},
		{"the end of", csl.CaseTitle, "The End Of"},
		{"saline solution of β-carotine", csl.CaseTitle, "Saline Solution of β-Carotine"},
		{"x marks the spot", csl.CaseTitle, "X Marks the Spot"},
		{"hello world", csl.CaseCapitalizeFirst, "Hello world"},
		{"'hello' world", csl.CaseCapitalizeFirst, "'Hello' world"},
		{"(hello) world", csl.CaseCapitalizeFirst, "(Hello) world"},
		{"arXiv preprint", csl.CaseCapitalizeFirst, "arXiv preprint"},
		{"5th ed.", csl.CaseCapitalizeFirst, "5th ed."},
		{"the some_data file", csl.CaseTitle, "The Some_data File"},
		{"hello world", csl.CaseCapitalizeAll, "Hello World"},
		{"Hello World", csl.CaseLowercase, "hello world"},
		{"Hello", csl.CaseUppercase, "HELLO"},
		{"ALL CAPS TITLE", csl.CaseSentence, "All caps title"},
		// citeproc-js lower-cases the other words (textcase_SentenceCapitalization).
		{"a mixed Case", csl.CaseSentence, "A mixed case"},
	}
	for _, tt := range tests {
		t.Run(string(tt.tc)+"/"+tt.in, func(t *testing.T) {
			n := leaf(tt.in)
			applyCase(n, tt.tc, true, nil)
			if n.Text != tt.want {
				t.Errorf("applyCase(%q, %s) = %q, want %q", tt.in, tt.tc, n.Text, tt.want)
			}
		})
	}
	t.Run("nocase across leaves", func(t *testing.T) {
		n := seq(leaf("a study of "), &Node{Text: "eBay", NoCase: true}, leaf(" sellers"))
		applyCase(n, csl.CaseTitle, true, nil)
		if got, want := Plain(n), "A Study of eBay Sellers"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("title case only for English", func(t *testing.T) {
		n := leaf("la vie en rose")
		applyCase(n, csl.CaseTitle, false, nil)
		if n.Text != "la vie en rose" {
			t.Errorf("got %q", n.Text)
		}
	})
}

func TestQuoted(t *testing.T) {
	style := &csl.Style{}
	chain, err := locale.New(style, "en-US", locale.FSLoader(os.DirFS(filepath.Join("..", "..", "locales"))))
	if err != nil {
		t.Fatal(err)
	}
	c := &ctx{style: style, loc: chain}
	tests := []struct{ in, want string }{
		{`Speak "friend" and enter`, "Speak “friend” and enter"},
		{`The 'quoted' word`, "The “quoted” word"},
		{`He said "it's 'fine'"`, "He said “it’s ‘fine’”"},
		{`John's book`, "John’s book"},
		{`ETFA '09`, "ETFA ’09"},
		{`An "orphan quote`, `An "orphan quote`},
		{`My “Amazing” Title`, "My “Amazing” Title"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := Plain(c.quoted(tt.in)); got != tt.want {
				t.Errorf("quoted(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRoman(t *testing.T) {
	for n, want := range map[int]string{1: "i", 4: "iv", 9: "ix", 14: "xiv", 1999: "mcmxcix", 0: "0", 4000: "4000"} {
		if got := roman(n); got != want {
			t.Errorf("roman(%d) = %q, want %q", n, got, want)
		}
	}
}

func FuzzQuoted(f *testing.F) {
	for _, s := range []string{`a "b 'c' d" e`, `'09`, `“x”`, `"`, `''`, `a'b`, `'<i>T</i>'`, `“My ‘A’ <b>and</b> B”`, `<i>a <i>b</i></i>`, `<span class="nocase">"x"</span>`} {
		f.Add(s)
	}
	chain, err := locale.New(&csl.Style{}, "en-US", locale.FSLoader(os.DirFS(filepath.Join("..", "..", "locales"))))
	if err != nil {
		f.Fatal(err)
	}
	c := &ctx{style: &csl.Style{}, loc: chain}
	f.Fuzz(func(t *testing.T, s string) {
		n := c.quoted(s)
		tidy(n, true)
		_ = HTML(n)
		r := c.richText(s)
		tidy(r, true)
		_ = HTML(r)
	})
}

func FuzzApplyCase(f *testing.F) {
	f.Add("out-of-fashion initiatives: a second story", "eBay")
	f.Fuzz(func(t *testing.T, a, b string) {
		if !utf8.ValidString(a) || !utf8.ValidString(b) {
			return // ParseItems replaces invalid UTF-8 before rendering
		}
		for _, tc := range []csl.TextCase{csl.CaseTitle, csl.CaseSentence, csl.CaseCapitalizeAll, csl.CaseCapitalizeFirst, csl.CaseLowercase, csl.CaseUppercase} {
			n := seq(leaf(a), &Node{Text: b, NoCase: true}, leaf(a))
			before := utf8.RuneCountInString(Plain(n))
			applyCase(n, tc, true, nil)
			// Case mapping is rune for rune: no text is lost or added, and
			// protected text is kept.
			if got := utf8.RuneCountInString(Plain(n)); got != before {
				t.Fatalf("%s changed the length of %q %q: %d runes, want %d", tc, a, b, got, before)
			}
		}
	})
}

func TestStartsRomanesque(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"and", true},
		{"&", true},
		{"und", true},
		{"és", true},
		{"и", true},
		{"και", true},
		{"ו\u2008", false}, // Hebrew vav is joined to the next word
		{"של", true},
		{"等", false},
		{"と", false},
		{"", false},
		{"1", false},
	}
	for _, tt := range tests {
		if got := startsRomanesque(tt.in); got != tt.want {
			t.Errorf("startsRomanesque(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// TestNumberKey checks that number keys sort in numeric order, including
// negative years, and that the arithmetic fits a 32-bit int.
func TestNumberKey(t *testing.T) {
	ns := []int{-2147483648, -500, -1, 0, 1, 99, 1000, 2147483647}
	for i := 1; i < len(ns); i++ {
		a, b := numberKey(ns[i-1]), numberKey(ns[i])
		if a >= b {
			t.Errorf("numberKey(%d) = %q, not before numberKey(%d) = %q", ns[i-1], a, ns[i], b)
		}
	}
}
