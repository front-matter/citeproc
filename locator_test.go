package citeproc_test

import (
	"strings"
	"testing"

	"github.com/front-matter/citeproc"
)

func TestParseLocator(t *testing.T) {
	p := newProcessor(t, "apa")
	tests := []struct {
		in                     string
		label, locator, suffix string
	}{
		{"p. 33", "page", "33", ""},
		{"pp. 33-35 and *passim*", "page", "33-35", " and *passim*"},
		{"pp. 33–35, 40", "page", "33–35, 40", ""},
		{"page 7, emphasis added", "page", "7", ", emphasis added"},
		{"chap. 3", "chapter", "3", ""},
		{"chapter iv", "chapter", "iv", ""},
		{"sec. 2.1", "section", "2.1", ""},
		{"§ 12", "section", "12", ""},
		{"vol. 2", "volume", "2", ""},
		{"fig. 3a", "figure", "3a", ""},
		{"12", "page", "12", ""},
		{"12 and 15", "page", "12 and 15", ""},
		{"{p. x}, y", "page", "x", ", y"},
		{"{ii, A, D-Z}, suffix", "page", "ii, A, D-Z", ", suffix"},
		{"chap. {Intro}", "chapter", "Intro", ""},
		{"and elsewhere", "", "", "and elsewhere"},
		{"did it", "", "", "did it"},
		{"12, ix", "page", "12", ", ix"},
		{"99 years later", "page", "99", " years later"},
		{"", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			label, locator, suffix := p.ParseLocator(tt.in)
			if label != tt.label || locator != tt.locator || suffix != tt.suffix {
				t.Errorf("ParseLocator(%q) = %q, %q, %q; want %q, %q, %q", tt.in, label, locator, suffix, tt.label, tt.locator, tt.suffix)
			}
		})
	}
}

func TestParseLocatorGerman(t *testing.T) {
	st, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	items, err := citeproc.ParseItems(strings.NewReader(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := citeproc.NewProcessor(st, items, citeproc.Options{Locale: "de-DE"})
	if err != nil {
		t.Fatal(err)
	}
	if label, locator, _ := p.ParseLocator("Kap. 3"); label != "chapter" || locator != "3" {
		t.Errorf("Kap. 3 = %q, %q", label, locator)
	}
	if label, locator, _ := p.ParseLocator("S. 12"); label != "page" || locator != "12" {
		t.Errorf("S. 12 = %q, %q", label, locator)
	}
}
