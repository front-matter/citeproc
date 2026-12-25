package testsuite

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Skip is a reason not to run a fixture. The rules started as hayagriva's
// (tests/citeproc.rs:401-410, 478-530); each is removed once the feature
// it guards is implemented (docs/test-inventory.md §2). v0.2 removed the
// rules for HTML, notes and date ranges and three by-name skips.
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
		return f.BibEntries != nil || f.BibSection != nil
	}},
}

// Fixtures skipped by name. hayagriva also skips three fixtures for
// quick-xml bugs (tafia/quick-xml#674); encoding/xml has no such bugs, so
// they run here.
var skippedByName = map[string]bool{
	"position_NearNoteWithPlugin": true,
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
