package render

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/front-matter/citeproc/internal/value"
)

func TestYearSuffix(t *testing.T) {
	tests := []struct {
		n    int
		want string
	}{{1, "a"}, {2, "b"}, {26, "z"}, {27, "aa"}, {28, "ab"}, {52, "az"}, {53, "ba"}}
	for _, tt := range tests {
		if got := yearSuffix(tt.n); got != tt.want {
			t.Errorf("yearSuffix(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestSortText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"“Quoted” title", "Quoted title"},
		{"[F]linders", "Flinders"},
		{"Doe,  Jane", "Doe Jane"},
		{"  spaced  ", "spaced"},
		{"+000000002000", "+000000002000"},
		{"l’Homme", "l’Homme"},
		{"’t Horvath", "t Horvath"},
		{"d'Wander", "d’Wander"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := sortText(tt.in); got != tt.want {
			t.Errorf("sortText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSpliceDelimiter(t *testing.T) {
	tests := []struct {
		name               string
		prevSuffix, prefix string
		want               string
	}{
		{"plain", "", "", "; "},
		{"prefix", "", "see ", "; "},
		{"comma prefix", "", ", cited in ", ""},
		{"suffix with period", ", emphasis added.", "", " "},
		{"suffix without punctuation", ", passim", "", "; "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := spliceDelimiter(&Cite{Suffix: tt.prevSuffix}, &Cite{Prefix: tt.prefix}, "; ")
			if got != tt.want {
				t.Errorf("spliceDelimiter = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSentencePrefix(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"See also. ", true},
		{"Compare this: ", true},
		{"As shown in “Doe.” ", true},
		{"Nocapsafter. ", false}, // one word
		{"see ", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := sentencePrefix(tt.in); got != tt.want {
			t.Errorf("sentencePrefix(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestPersonKey(t *testing.T) {
	a := personKey(value.Name{Family: "Doe", Given: "J. J."})
	b := personKey(value.Name{Family: "Doe", Given: "J.J."})
	c := personKey(value.Name{Family: "Doe", Given: "John"})
	if a != b {
		t.Errorf("spacing in initials should not matter: %q != %q", a, b)
	}
	if a == c {
		t.Errorf("initials and full given name should differ")
	}
}

func FuzzSortText(f *testing.F) {
	for _, s := range []string{"“Quoted”", "[F]linders", "+000000002000", "a  b", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := sortText(s)
		if utf8.ValidString(s) && !utf8.ValidString(got) {
			t.Errorf("sortText(%q) = %q is not valid UTF-8", s, got)
		}
		if strings.HasPrefix(got, " ") || strings.HasSuffix(got, " ") || strings.Contains(got, "  ") {
			t.Errorf("sortText(%q) = %q has stray spaces", s, got)
		}
		if sortText(got) != got {
			t.Errorf("sortText is not idempotent on %q", s)
		}
	})
}
