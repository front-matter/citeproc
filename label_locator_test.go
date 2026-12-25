package citeproc

import "testing"

func TestLabelInLocator(t *testing.T) {
	tests := []struct {
		name, typ, label, locator string
		wantLabel, wantLocator    string
	}{
		{"no label", "book", "", "12", "", "12"},
		{"label in locator", "book", "", "vol. 1, fol. 186", "volume", "1, fol. 186"},
		{"page label in locator", "book", "page", "ch. 3", "chapter", "3"},
		{"explicit label kept", "book", "folio", "vol. 1", "folio", "vol. 1"},
		{"unknown abbreviation", "book", "", "xyz. 3", "", "xyz. 3"},
		{"legal type", "legislation", "", "vol. 1", "", "vol. 1"},
		{"sub verbo with a space", "book", "sub verbo", "gargoyle", "sub-verbo", "gargoyle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			label, locator := labelInLocator(tt.typ, tt.label, tt.locator)
			if label != tt.wantLabel || locator != tt.wantLocator {
				t.Errorf("labelInLocator(%q, %q, %q) = %q, %q; want %q, %q",
					tt.typ, tt.label, tt.locator, label, locator, tt.wantLabel, tt.wantLocator)
			}
		})
	}
}
