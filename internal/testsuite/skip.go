package testsuite

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

// Skip is a reason not to run a fixture. The rules are hayagriva's
// (tests/citeproc.rs:401-410, 478-530), so that pass counts compare; each
// is removed from Skips once the feature it guards is implemented
// (docs/test-inventory.md §2).
type Skip struct {
	Name string
	// Applies reports whether the rule skips f. in holds the decoded
	// INPUT items as raw JSON objects.
	Applies func(f *Fixture, in []map[string]jsontext.Value) bool
}

// Skips are the active skip rules, in the order hayagriva checks them.
var Skips = []Skip{
	{"by name", func(f *Fixture, _ []map[string]jsontext.Value) bool {
		return skippedByName[f.Name]
	}},
	{"unsupported section", func(f *Fixture, _ []map[string]jsontext.Value) bool {
		return f.Citations != nil || f.BibEntries != nil || f.BibSection != nil
	}},
	// hayagriva also skips cite prefixes and suffixes; the Processor
	// renders them. Positions are computed, so a fixture that sets them
	// can't be run.
	{"cite item position or near-note", func(f *Fixture, _ []map[string]jsontext.Value) bool {
		for _, c := range f.CitationItems {
			for _, it := range c {
				if it.HasPosition || it.HasNearNote {
					return true
				}
			}
		}
		return false
	}},
	{"HTML in citation result", func(f *Fixture, _ []map[string]jsontext.Value) bool {
		return !f.Mode.IsBibliography() && strings.Contains(f.Result, "<")
	}},
	{"date range in input", func(_ *Fixture, in []map[string]jsontext.Value) bool {
		for _, item := range in {
			for k, v := range item {
				if csl.VariableKindOf(k) == csl.DateVariable && isDateRange(v) {
					return true
				}
			}
		}
		return false
	}},
	{"HTML or note in input", func(_ *Fixture, in []map[string]jsontext.Value) bool {
		for _, item := range in {
			if _, ok := item["note"]; ok {
				return true
			}
			for _, v := range item {
				if v.Kind() == '"' && strings.Contains(string(v), "<") {
					return true
				}
			}
		}
		return false
	}},
}

// Fixtures hayagriva skips by name: XML parser bugs in quick-xml
// (tafia/quick-xml#674) and a test that needs a plugin. Kept so that pass
// counts compare; to be re-checked with encoding/xml.
var skippedByName = map[string]bool{
	"flipflop_ApostropheInsideTag": true,
	"bugreports_SelfLink":          true,
	"bugreports_SingleQuoteXml":    true,
	"position_NearNoteWithPlugin":  true,
}

// SkipReason returns the name of the first rule that skips f, or "".
func SkipReason(f *Fixture) string {
	var in []map[string]jsontext.Value
	// A malformed INPUT is not a reason to skip; the runner reports it.
	_ = json.Unmarshal(f.Input, &in, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	for _, s := range Skips {
		if s.Applies(f, in) {
			return s.Name
		}
	}
	return ""
}

// isDateRange reports whether a raw CSL-JSON date has an end, as
// hayagriva's FixedDateRange conversion sees it: two date-parts, or a raw
// date with "/" whose halves parse.
func isDateRange(v jsontext.Value) bool {
	if v.Kind() != '{' {
		return false
	}
	var d struct {
		DateParts []jsontext.Value `json:"date-parts"`
		Raw       string           `json:"raw"`
	}
	if json.Unmarshal(v, &d) != nil {
		return false
	}
	if len(d.DateParts) > 0 {
		return len(d.DateParts) == 2
	}
	if !strings.Contains(d.Raw, "/") {
		return false
	}
	date, ok := value.ParseRawDate(d.Raw)
	return ok && date.Range && !date.End.IsZero()
}
