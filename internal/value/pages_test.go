package value

import (
	"reflect"
	"testing"
)

func num(t *testing.T, s string) Numeric {
	t.Helper()
	n, err := ParseNumeric(s)
	if err != nil {
		t.Fatalf("ParseNumeric(%q): %v", s, err)
	}
	return n
}

// Ported from hayagriva types/page.rs group_by.
func TestSplitPageGroups(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"a", []string{"a"}},
		{"a,", []string{"a", ","}},
		{",a", []string{",", "a"}},
		{",a,", []string{",", "a", ","}},
		{"a,b", []string{"a", ",", "b"}},
		{"a-", []string{"a-"}},
		{"a–", []string{"a–"}},
		{"–a", []string{"–a"}},
		{"–a,", []string{"–a", ","}},
		{"a–,–b", []string{"a–", ",", "–b"}},
		{"1&2", []string{"1", "&", "2"}},
	}
	for _, tt := range tests {
		if got := splitPageGroups(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("splitPageGroups(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestParsePageRanges(t *testing.T) {
	tests := []struct {
		in   string
		want []PagePart
	}{
		{"12", []PagePart{{Kind: SinglePage, Start: num(t, "12")}}},
		// hayagriva types/page.rs nonnumeric_page.
		{"S10-15", []PagePart{{Kind: PageRange, Start: num(t, "S10"), End: num(t, "15")}}},
		{"011-012", []PagePart{{Kind: PageRange, Start: num(t, "011"), End: num(t, "012")}}},
		{"1–4", []PagePart{{Kind: PageRange, Start: num(t, "1"), End: num(t, "4")}}},
		{`1\-4`, []PagePart{{Kind: EscapedRange, Start: num(t, "1"), End: num(t, "4")}}},
		{"12-15, 18 & 20", []PagePart{
			{Kind: PageRange, Start: num(t, "12"), End: num(t, "15")},
			{Kind: PageComma},
			{Kind: SinglePage, Start: num(t, "18")},
			{Kind: PageAmpersand},
			{Kind: SinglePage, Start: num(t, "20")},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParsePageRanges(tt.in)
			if err != nil {
				t.Fatalf("ParsePageRanges(%q): %v", tt.in, err)
			}
			if !reflect.DeepEqual(got.Parts, tt.want) {
				t.Errorf("ParsePageRanges(%q) = %+v, want %+v", tt.in, got.Parts, tt.want)
			}
		})
	}
}

func TestParsePageRangesErrors(t *testing.T) {
	// hayagriva types/page.rs nonnumeric_page: these stay strings.
	for _, in := range []string{"11E201", "1.36", "", "5-", "1-2-3", "iv-x"} {
		t.Run(in, func(t *testing.T) {
			if got, err := ParsePageRanges(in); err == nil {
				t.Errorf("ParsePageRanges(%q) = %+v, want an error", in, got)
			}
		})
	}
}

func TestPageRangesMethods(t *testing.T) {
	tests := []struct {
		in     string
		first  string
		plural bool
	}{
		{"12", "12", false},
		{"12-15", "12", true},
		{"12-12", "12", false},
		{"12, 15", "12", true},
		{"S10-15", "S10", true},
		{`327\-30`, "327", false}, // an escaped hyphen is not a range
	}
	for _, tt := range tests {
		pr, err := ParsePageRanges(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		first, ok := pr.First()
		if !ok || first.String() != tt.first {
			t.Errorf("%q: First() = %q, %v; want %q", tt.in, first.String(), ok, tt.first)
		}
		if got := pr.IsPlural(); got != tt.plural {
			t.Errorf("%q: IsPlural() = %v, want %v", tt.in, got, tt.plural)
		}
	}
}

// Ported from citationberg 0.7.0 src/lib.rs: page_range, page_range_prefix
// and test_bug_hayagriva_115. The cases come from Appendix V of the CSL
// specification.
func TestFormatRange(t *testing.T) {
	tests := []struct {
		f          PageRangeFormat
		start, end string
		want       string
	}{
		{Chicago15, "3", "10", "3–10"},
		{Chicago15, "71", "72", "71–72"},
		{Chicago15, "100", "4", "100–104"},
		{Chicago15, "600", "613", "600–613"},
		{Chicago15, "1100", "1123", "1100–1123"},
		{Chicago15, "107", "108", "107–8"},
		{Chicago15, "505", "517", "505–17"},
		{Chicago15, "1002", "1006", "1002–6"},
		{Chicago15, "321", "325", "321–25"},
		{Chicago15, "415", "532", "415–532"},
		{Chicago15, "11564", "11568", "11564–68"},
		{Chicago15, "13792", "13803", "13792–803"},
		{Chicago15, "1496", "1504", "1496–1504"},
		{Chicago15, "2787", "2816", "2787–2816"},
		{Chicago15, "101", "108", "101–8"},

		{Chicago16, "3", "10", "3–10"},
		{Chicago16, "71", "72", "71–72"},
		{Chicago16, "92", "113", "92–113"},
		{Chicago16, "100", "4", "100–104"},
		{Chicago16, "600", "613", "600–613"},
		{Chicago16, "1100", "1123", "1100–1123"},
		{Chicago16, "107", "108", "107–8"},
		{Chicago16, "505", "517", "505–17"},
		{Chicago16, "1002", "1006", "1002–6"},
		{Chicago16, "321", "325", "321–25"},
		{Chicago16, "415", "532", "415–532"},
		{Chicago16, "1087", "1089", "1087–89"},
		{Chicago16, "1496", "1500", "1496–500"},
		{Chicago16, "11564", "11568", "11564–68"},
		{Chicago16, "13792", "13803", "13792–803"},
		{Chicago16, "12991", "13001", "12991–3001"},
		{Chicago16, "12991", "123001", "12991–123001"},

		{Expanded, "42", "45", "42–45"},
		{Expanded, "321", "328", "321–328"},
		{Expanded, "2787", "2816", "2787–2816"},
		{Expanded, "321", "8", "321–328"}, // APA's format expands shorthand

		{Minimal, "42", "45", "42–5"},
		{Minimal, "321", "328", "321–8"},
		{Minimal, "2787", "2816", "2787–816"},

		{MinimalTwo, "7", "8", "7–8"},
		{MinimalTwo, "42", "45", "42–45"},
		{MinimalTwo, "321", "328", "321–28"},
		{MinimalTwo, "2787", "2816", "2787–816"},

		// Prefixes.
		{Chicago15, "8n11564", "8n1568", "8n11564–68"},
		{Chicago15, "n11564", "n1568", "n11564–68"},
		{Chicago15, "n11564", "1568", "n11564–1568"},
		{Expanded, "N110 ", " 5", "N110–5"},
		{Expanded, "N110 ", " N5", "N110–N115"},
		{Expanded, "110 ", " N6", "110–N6"},
		{Expanded, "N110 ", " P5", "N110–P5"},
		{Expanded, "123N110 ", " N5", "123N110–N5"},
		{Expanded, "456K200 ", " 99", "456K200–99"},
		{Expanded, "000c23 ", " 22", "000c23–22"},
		{Minimal, "n11564 ", " n1568", "n11564–8"},
		{Minimal, "n11564 ", " 1568", "n11564–1568"},
	}
	for _, tt := range tests {
		if got := FormatRange(tt.f, tt.start, tt.end, ""); got != tt.want {
			t.Errorf("FormatRange(%s, %q, %q) = %q, want %q", tt.f, tt.start, tt.end, got, tt.want)
		}
	}
	if got := FormatRange(Expanded, "1", "4", "-"); got != "1-4" {
		t.Errorf("custom delimiter: got %q, want %q", got, "1-4")
	}
}
