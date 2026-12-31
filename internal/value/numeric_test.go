package value

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseNumeric(t *testing.T) {
	tests := []struct {
		in   string
		want Numeric
	}{
		{"12", Numeric{Parts: []NumPart{{12, NoDelimiter}}}},
		{" 12 ", Numeric{Parts: []NumPart{{12, NoDelimiter}}}},
		{"-3", Numeric{Parts: []NumPart{{-3, NoDelimiter}}}},
		{"0", Numeric{Parts: []NumPart{{0, NoDelimiter}}}},
		{"S10", Numeric{Parts: []NumPart{{10, NoDelimiter}}, Prefix: "S"}},
		{"011", Numeric{Parts: []NumPart{{11, NoDelimiter}}, Prefix: "0"}},
		{"2nd", Numeric{Parts: []NumPart{{2, NoDelimiter}}, Suffix: "nd"}},
		{"第 6 册", Numeric{Parts: []NumPart{{6, NoDelimiter}}, Prefix: "第 ", Suffix: " 册"}},
		{"1-7", Numeric{Parts: []NumPart{{1, Hyphen}, {7, NoDelimiter}}}},
		{"1–7", Numeric{Parts: []NumPart{{1, Hyphen}, {7, NoDelimiter}}}},
		{"2 & 4", Numeric{Parts: []NumPart{{2, Ampersand}, {4, NoDelimiter}}}},
		// hayagriva types/numeric.rs test_mixed_range.
		{"34,37--39", Numeric{Parts: []NumPart{{34, Comma}, {37, Hyphen}, {39, NoDelimiter}}}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseNumeric(tt.in)
			if err != nil {
				t.Fatalf("ParseNumeric(%q): %v", tt.in, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseNumeric(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseNumericErrors(t *testing.T) {
	for _, in := range []string{"", "spring", "11E201", "1.36", "1-", "١٢", "99999999999"} {
		t.Run(in, func(t *testing.T) {
			if got, err := ParseNumeric(in); err == nil {
				t.Errorf("ParseNumeric(%q) = %+v, want an error", in, got)
			}
		})
	}
}

func TestNumericMethods(t *testing.T) {
	tests := []struct {
		in               string
		str              string
		plural, pluralOf bool
		single           bool
	}{
		{"1", "1", false, false, true},
		{"5", "5", false, true, true},
		{"2nd", "2nd", false, true, false},
		{"1-3", "1–3", true, true, false},
		{"34,37--39", "34, 37–39", true, true, false},
		{"2 & 4", "2 & 4", true, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			n, err := ParseNumeric(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := n.String(); got != tt.str {
				t.Errorf("String() = %q, want %q", got, tt.str)
			}
			if got := n.IsPlural(false); got != tt.plural {
				t.Errorf("IsPlural(false) = %v, want %v", got, tt.plural)
			}
			if got := n.IsPlural(true); got != tt.pluralOf {
				t.Errorf("IsPlural(true) = %v, want %v", got, tt.pluralOf)
			}
			if _, got := n.IsSingle(); got != tt.single {
				t.Errorf("IsSingle() = %v, want %v", got, tt.single)
			}
		})
	}
}

func TestNumericCompare(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"2", "10", -1},
		{"10", "2", 1},
		{"S10", "10", 0},
		{"1-3", "1", 1},
		{"1-3", "1-4", -1},
	}
	for _, tt := range tests {
		a, _ := ParseNumeric(tt.a)
		b, _ := ParseNumeric(tt.b)
		if got := a.Compare(b); got != tt.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

// Ported from hayagriva types/mod.rs parse_num.
func TestParseNumericHayagriva(t *testing.T) {
	tests := []struct {
		in           string
		parts        []NumPart
		prefix, suff string
		str          string
	}{
		{"1", []NumPart{{1, NoDelimiter}}, "", "", "1"},
		{"-5", []NumPart{{-5, NoDelimiter}}, "", "", "-5"},
		{"01", []NumPart{{1, NoDelimiter}}, "0", "", "01"},
		{"1st", []NumPart{{1, NoDelimiter}}, "", "st", "1st"},
		{"1, 2", []NumPart{{1, Comma}, {2, NoDelimiter}}, "", "", "1, 2"},
		{"A16y", []NumPart{{16, NoDelimiter}}, "A", "y", "A16y"},
		{"1-4", []NumPart{{1, Hyphen}, {4, NoDelimiter}}, "", "", "1–4"},
		{"1 - 4", []NumPart{{1, Hyphen}, {4, NoDelimiter}}, "", "", "1–4"},
		{"2 , 3", []NumPart{{2, Comma}, {3, NoDelimiter}}, "", "", "2, 3"},
		{"2 & 3 & 4", []NumPart{{2, Ampersand}, {3, Ampersand}, {4, NoDelimiter}}, "", "", "2 & 3 & 4"},
	}
	for _, tt := range tests {
		n, err := ParseNumeric(tt.in)
		if err != nil {
			t.Errorf("ParseNumeric(%q): %v", tt.in, err)
			continue
		}
		if !reflect.DeepEqual(n.Parts, tt.parts) || n.Prefix != tt.prefix || n.Suffix != tt.suff {
			t.Errorf("ParseNumeric(%q) = %+v", tt.in, n)
		}
		if got := n.String(); got != tt.str {
			t.Errorf("ParseNumeric(%q).String() = %q, want %q", tt.in, got, tt.str)
		}
	}
	for _, in := range []string{"second", "2nd edition"} {
		if _, err := ParseNumeric(in); err == nil {
			t.Errorf("ParseNumeric(%q) should fail", in)
		}
	}
}

// numericOrString renders s as hayagriva's MaybeTyped<Numeric> does: parsed
// if it is numeric, as is otherwise.
func numericOrString(s string) string {
	if n, err := ParseNumeric(s); err == nil {
		return n.String()
	}
	return s
}

// Ported from hayagriva types/mod.rs test_preserve_space_separator
// (hayagriva issues 312 and 440).
func TestNumericPreservesSpaces(t *testing.T) {
	for _, s := range []string{"ISO/IEC 23009-1:2022(E)", "GB/T 7714—2025", "GB/T 7714", "第 6 册"} {
		if got := numericOrString(s); got != s {
			t.Errorf("%q renders as %q", s, got)
		}
	}
	// GB standards recommend an em dash; hyphen and en dash work too.
	toEm := strings.NewReplacer("-", "—", "–", "—")
	for _, dash := range []string{"-", "–", "—"} {
		s := "GB/T 7714" + dash + "2015"
		if got := toEm.Replace(numericOrString(s)); got != "GB/T 7714—2015" {
			t.Errorf("%q renders as %q", s, got)
		}
	}
}

// Hyphens as citeproc-js 2.5.0 reads them: those of identifiers are not those
// of ranges, and leading zeros are kept.
func TestNumericHyphens(t *testing.T) {
	tests := []struct {
		in      string
		numeric bool
		str     string
	}{
		{"TR-2024-017", false, "TR-2024-017"},
		{"TR–2024–017", false, "TR–2024–017"},
		{"TR 2024-017", false, "TR 2024-017"},
		{"TR-017", false, "TR-017"},
		{"RFC-2119", false, "RFC-2119"},
		{"SP 800-53", false, "SP 800-53"},
		{"ISO 9001-2015", false, "ISO 9001-2015"},
		{"#5-6", false, "#5-6"},
		{"D23-1045", true, "D23-1045"},
		{"X12-05", true, "X12-05"},
		{"2024-017", true, "2024–017"},
		{"01-03", true, "01–03"},
		{"1-3, 05", true, "1–3, 05"},
		{"1-000", true, "1–000"},
		{"1-0", true, "1–0"},
		{"007", true, "007"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			_, err := ParseNumeric(tt.in)
			if (err == nil) != tt.numeric {
				t.Errorf("ParseNumeric(%q) error = %v, want numeric %v", tt.in, err, tt.numeric)
			}
			if got := numericOrString(tt.in); got != tt.str {
				t.Errorf("%q renders as %q, want %q", tt.in, got, tt.str)
			}
		})
	}
}
