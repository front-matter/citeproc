package testsuite

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"

	"github.com/front-matter/citeproc"
)

// Outcome classifies the result of running one fixture.
type Outcome string

// The outcomes. Error means the processor could not produce output (a
// parse error, or a feature that is not implemented); Fail means it
// produced the wrong output.
const (
	Pass    Outcome = "pass"
	Fail    Outcome = "fail"
	Error   Outcome = "error"
	Skipped Outcome = "skip"
)

// ErrNotImplemented is returned by Run until the processor can render
// citations and bibliographies (spike days 4 and 5).
var ErrNotImplemented = errors.New("rendering is not implemented yet")

// Result is the outcome of running one fixture.
type Result struct {
	Outcome Outcome
	Reason  string // the skip rule, for Skipped
	Got     string // the rendered output, for Pass and Fail
	Err     error  // for Error
}

// Run runs a fixture: it applies the skip rules, parses the style and the
// input, renders, and compares the output with the expected result.
func Run(f *Fixture) Result {
	if reason := SkipReason(f); reason != "" {
		return Result{Outcome: Skipped, Reason: reason}
	}
	got, err := render(f)
	switch {
	case err != nil:
		return Result{Outcome: Error, Err: err}
	case got == f.Expected():
		return Result{Outcome: Pass, Got: got}
	}
	return Result{Outcome: Fail, Got: got}
}

// render produces a fixture's output: one line per citation in citation
// mode, citeproc-js HTML in bibliography mode.
func render(f *Fixture) (string, error) {
	if _, err := citeproc.ParseStyle(f.CSL); err != nil {
		return "", fmt.Errorf("style: %w", err)
	}
	input, err := withIDs(f.Input)
	if err != nil {
		return "", fmt.Errorf("input: %w", err)
	}
	items, err := citeproc.ParseItems(bytes.NewReader(input))
	if err != nil {
		return "", fmt.Errorf("input: %w", err)
	}
	for _, c := range f.CitationItems {
		for _, it := range c {
			if _, err := items.Lookup(it.ID); err != nil {
				return "", fmt.Errorf("citation items: %w", err)
			}
		}
	}
	return "", ErrNotImplemented
}

// withIDs gives items without an id the id "ITEM-<n>", n being the item's
// 1-based position (or the next free number). A few fixtures
// (flipflop_StartingApostrophe, group_SuppressValueWithEmptySubgroup,
// label_NoFirstCharCapWithInTextClass) have such items: citeproc-js's test
// runner caches items by id, so an item without one is still cited, while
// citeproc.ParseItems skips it.
func withIDs(input []byte) ([]byte, error) {
	var items []map[string]jsontext.Value
	if err := json.Unmarshal(input, &items, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)); err != nil {
		// Leave malformed input to ParseItems, which reports it.
		return input, nil
	}
	used := map[string]bool{}
	missing := false
	for _, it := range items {
		if v, ok := it["id"]; ok {
			s, _ := scalar(v)
			used[s] = true
		} else {
			missing = true
		}
	}
	if !missing {
		return input, nil
	}
	n := 0
	for i, it := range items {
		if _, ok := it["id"]; ok {
			continue
		}
		if n <= i {
			n = i + 1
		}
		for used[fmt.Sprintf("ITEM-%d", n)] {
			n++
		}
		id := fmt.Sprintf("ITEM-%d", n)
		used[id] = true
		it["id"] = jsontext.Value(strconv.Quote(id))
	}
	return json.Marshal(items, json.Deterministic(true))
}
