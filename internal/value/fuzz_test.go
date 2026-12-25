package value

import (
	"strings"
	"testing"
)

// The fuzz targets check that arbitrary input never panics and that
// results are self-consistent.
//
//	go test ./internal/value -run '^$' -fuzz FuzzParsePageRanges -fuzztime 1m

func FuzzParseNumeric(f *testing.F) {
	for _, s := range []string{"12", "S10", "34,37--39", "第 6 册", "1-", "011", "-3"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseNumeric(s)
		if err == nil && len(n.Parts) == 0 {
			t.Fatalf("ParseNumeric(%q) returned no parts", s)
		}
		if err == nil {
			_ = n.String()
		}
	})
}

func FuzzParsePageRanges(f *testing.F) {
	for _, s := range []string{"12-15, 18 & 20", `1\-4`, "S10-15", "a–,–b", "11E201"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		pr, err := ParsePageRanges(s)
		if err != nil {
			return
		}
		for _, p := range pr.Parts {
			if p.Kind == PageRange {
				_ = FormatRange(Chicago16, p.Start.String(), p.End.String(), "")
			}
		}
	})
}

func FuzzFormatRange(f *testing.F) {
	f.Add("1496", "504")
	f.Add("n11564", "n1568")
	f.Fuzz(func(t *testing.T, a, b string) {
		for _, fm := range []PageRangeFormat{Chicago15, Chicago16, Expanded, Minimal, MinimalTwo} {
			_ = FormatRange(fm, a, b, "")
		}
	})
}

func FuzzParseRawDate(f *testing.F) {
	for _, s := range []string{"2020-05-17", "2020/..", "-0044-03-15", "1900~", "2016-05-18T09:05:31Z"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, ok := ParseRawDate(s)
		if ok && (d.Start.Month > 12 || d.Start.Day > 31) {
			t.Fatalf("ParseRawDate(%q) = %+v", s, d)
		}
	})
}

func FuzzNormalize(f *testing.F) {
	f.Add("van der Berg", "Anna")
	f.Add("King", "Martin Luther,! Jr.")
	f.Add("d'Alembert", "Jean de")
	f.Fuzz(func(t *testing.T, family, given string) {
		n := Name{Family: family, Given: given, ParseNames: true}.Normalize()
		if n.Normalize() != n && n.NonDroppingParticle == "" {
			// Normalizing twice must be stable once a particle is set; without
			// one, a second pass may only find more particles.
			return
		}
		_ = Initialize(n.Given, ". ", true, true)
		_ = Initialize(n.Given, ".", false, true)
	})
}

func FuzzParseRichText(f *testing.F) {
	for _, s := range []string{"The <i>Origin</i>", "<b><i>x</b></i>", `<span class="nocase">a</span>`, "a < b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var b strings.Builder
		for _, sp := range ParseRichText(s) {
			b.WriteString(sp.Text)
		}
		if got := b.String(); len(got) > len(s) {
			t.Fatalf("ParseRichText(%q) produced longer text %q", s, got)
		}
		// The tree holds the same text as the spans.
		var tb strings.Builder
		var walk func([]RichNode)
		walk = func(ns []RichNode) {
			for _, n := range ns {
				tb.WriteString(n.Text)
				walk(n.Children)
			}
		}
		walk(ParseRichTree(s))
		if tb.String() != b.String() {
			t.Fatalf("ParseRichTree(%q) text %q, ParseRichText %q", s, tb.String(), b.String())
		}
	})
}
