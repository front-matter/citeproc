package value

import (
	"reflect"
	"testing"
)

func TestParseRichText(t *testing.T) {
	tests := []struct {
		in   string
		want []Span
	}{
		{"", nil},
		{"plain", []Span{{"plain", 0}}},
		{"The <i>Origin</i> of Species", []Span{{"The ", 0}, {"Origin", Italic}, {" of Species", 0}}},
		{"<b>bold <i>both</i></b>", []Span{{"bold ", Bold}, {"both", Bold | Italic}}},
		{"H<sub>2</sub>O and E=mc<sup>2</sup>", []Span{{"H", 0}, {"2", Subscript}, {"O and E=mc", 0}, {"2", Superscript}}},
		{"<sc>NASA</sc>", []Span{{"NASA", SmallCaps}}},
		{`<span style="font-variant:small-caps;">NASA</span>`, []Span{{"NASA", SmallCaps}}},
		{`The <span class="nocase">iPhone</span>`, []Span{{"The ", 0}, {"iPhone", NoCase}}},
		{`<span class="nodecor">x</span>`, []Span{{"x", NoDecor}}},
		// Unmatched, unknown and bare markup stays text.
		{"a < b", []Span{{"a < b", 0}}},
		{"<i>open", []Span{{"<i>open", 0}}},
		{"close</i>", []Span{{"close</i>", 0}}},
		{"<u>under</u>", []Span{{"<u>under</u>", 0}}},
		{"<i>a <b>b</i> c", []Span{{"a <b>b", Italic}, {" c", 0}}},
		{`<span class="other">x</span>`, []Span{{`<span class="other">x</span>`, 0}}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := ParseRichText(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseRichText(%q)\n got %+v\nwant %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestPlainTextAndHasRichText(t *testing.T) {
	tests := []struct {
		in, plain string
		rich      bool
	}{
		{"plain", "plain", false},
		{"a < b", "a < b", false},
		{"The <i>Origin</i>", "The Origin", true},
		{"<i>open", "<i>open", true},
	}
	for _, tt := range tests {
		if got := PlainText(tt.in); got != tt.plain {
			t.Errorf("PlainText(%q) = %q, want %q", tt.in, got, tt.plain)
		}
		if got := HasRichText(tt.in); got != tt.rich {
			t.Errorf("HasRichText(%q) = %v, want %v", tt.in, got, tt.rich)
		}
	}
}
