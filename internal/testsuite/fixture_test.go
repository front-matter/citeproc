package testsuite

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const sample = `Free text before the first section is ignored.

>>===== MODE =====>>
citation
<<===== MODE =====<<

>>==== RESULT ====>>
Doe &#38; Roe (2000)
<<==== RESULT ====<<

>>===== DESCRIPTION =====>>
A sample.
<<===== DESCRIPTION =====<<

>>===== CITATION-ITEMS =====>>
[[{"id": "ITEM-1", "locator": 12, "label": "page"}], [{"id": 2, "suppress-author": true, "position": 1}]]
<<===== CITATION-ITEMS =====<<

>>===== CSL =====>>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
<citation><layout><text variable="title"/></layout></citation>
</style>
<<===== CSL =====<<

>>===== INPUT =====>>
[{"id": "ITEM-1", "type": "book"}, {"id": 2, "type": "book"}]
<<===== INPUT =====<<

>>===== VERSION =====>>
1.0
<<===== VERSION =====<<
`

func TestParse(t *testing.T) {
	f, err := Parse("sample", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if f.Mode != Citation || f.Description != "A sample." {
		t.Errorf("Mode = %q, Description = %q", f.Mode, f.Description)
	}
	if got := f.Expected(); got != "Doe & Roe (2000)" {
		t.Errorf("Expected() = %q", got)
	}
	if !strings.HasPrefix(string(f.CSL), "<style") || !strings.HasPrefix(string(f.Input), "[{") {
		t.Errorf("CSL = %q, Input = %q", f.CSL, f.Input)
	}
	want := [][]CiteItem{
		{{ID: "ITEM-1", Locator: "12", Label: "page"}},
		{{ID: "2", SuppressAuthor: true, HasPosition: true}},
	}
	if !reflect.DeepEqual(f.CitationItems, want) {
		t.Errorf("CitationItems = %+v, want %+v", f.CitationItems, want)
	}
}

func TestExpectedBibliography(t *testing.T) {
	f := &Fixture{Mode: Bibliography, Result: "<div class=\"csl-bib-body\">\n  <div class=\"csl-entry\">A</div>\n</div>\n"}
	if got, want := f.Expected(), `<div class="csl-bib-body"><div class="csl-entry">A</div></div>`; got != want {
		t.Errorf("Expected() = %q, want %q", got, want)
	}
}

func TestParseErrors(t *testing.T) {
	section := func(tag, body string) string {
		return ">>===== " + tag + " =====>>\n" + body + "\n<<===== " + tag + " =====<<\n"
	}
	base := section("MODE", "citation") + section("RESULT", "x") + section("CSL", "<style/>")
	tests := []struct {
		name, in, want string
	}{
		{"missing INPUT", base, "missing section INPUT"},
		{"unknown mode", strings.Replace(base, "citation", "note", 1) + section("INPUT", "[]"), `unknown mode "note"`},
		{"wrong closing tag", ">>===== MODE =====>>\ncitation\n<<===== RESULT =====<<\n", "section MODE closed by RESULT"},
		{"unclosed", ">>===== MODE =====>>\ncitation\n", "section MODE is not closed"},
		{"duplicate", base + section("MODE", "citation"), "section MODE appears twice"},
		{"bad citation items", base + section("INPUT", "[]") + section("CITATION-ITEMS", `[[{"locator": 1}]]`), "cite item without id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse("x", []byte(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Parse error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
	_, err := Parse("x", []byte(base))
	if !errors.Is(err, ErrMissingSection) {
		t.Errorf("missing section error = %v, want ErrMissingSection", err)
	}
}

func TestSkipReason(t *testing.T) {
	cite := func(it CiteItem) [][]CiteItem { return [][]CiteItem{{it}} }
	tests := []struct {
		name string
		f    Fixture
		want string
	}{
		{"none", Fixture{Mode: Citation, Result: "Doe", Input: []byte(`[{"id": "a", "title": "T"}]`)}, ""},
		{"by name", Fixture{Name: "bugreports_SelfLink", Mode: Citation, Input: []byte(`[]`)}, "by name"},
		{"CITATIONS", Fixture{Mode: Citation, Citations: []byte(`[]`), Input: []byte(`[]`)}, "unsupported section"},
		{"prefix runs", Fixture{Mode: Citation, CitationItems: cite(CiteItem{ID: "a", Prefix: "see "}), Input: []byte(`[]`)}, ""},
		{"position", Fixture{Mode: Citation, CitationItems: cite(CiteItem{ID: "a", HasPosition: true}), Input: []byte(`[]`)}, "cite item position or near-note"},
		{"near-note", Fixture{Mode: Citation, CitationItems: cite(CiteItem{ID: "a", HasNearNote: true}), Input: []byte(`[]`)}, "cite item position or near-note"},
		{"HTML result", Fixture{Mode: Citation, Result: "<i>Doe</i>", Input: []byte(`[]`)}, "HTML in citation result"},
		{"HTML result in bibliography is fine", Fixture{Mode: Bibliography, Result: "<div/>", Input: []byte(`[]`)}, ""},
		{"date-parts range", Fixture{Mode: Citation, Input: []byte(`[{"issued": {"date-parts": [[2000], [2001]]}}]`)}, "date range in input"},
		{"raw range", Fixture{Mode: Citation, Input: []byte(`[{"issued": {"raw": "2000/2001"}}]`)}, "date range in input"},
		{"open raw range is not one", Fixture{Mode: Citation, Input: []byte(`[{"issued": {"raw": "2000/"}}]`)}, ""},
		{"HTML in input", Fixture{Mode: Citation, Input: []byte(`[{"title": "<i>T</i>"}]`)}, "HTML or note in input"},
		{"note in input", Fixture{Mode: Citation, Input: []byte(`[{"note": "x"}]`)}, "HTML or note in input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SkipReason(&tt.f); got != tt.want {
				t.Errorf("SkipReason() = %q, want %q", got, tt.want)
			}
		})
	}
}
