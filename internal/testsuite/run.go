package testsuite

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"strconv"
	"strings"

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
	got, err := renderFixture(f)
	switch {
	case err != nil:
		return Result{Outcome: Error, Err: err}
	case got == f.Expected():
		return Result{Outcome: Pass, Got: got}
	}
	return Result{Outcome: Fail, Got: got}
}

// renderFixture produces a fixture's output through citeproc.Processor:
// one line of plain text per citation in citation mode, citeproc-js HTML
// in bibliography mode. Like hayagriva's harness, it compares citations
// without formatting.
func renderFixture(f *Fixture) (string, error) {
	var style *citeproc.Style
	var err error
	if name := strings.TrimSpace(string(f.CSL)); !strings.Contains(name, "<") {
		// Our own goldens (testdata/apa) name an embedded style.
		style, err = citeproc.LoadStyle(citeproc.Styles, name)
	} else {
		style, err = citeproc.ParseStyle(f.CSL)
	}
	if err != nil {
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
	var opts citeproc.Options
	if dir := os.Getenv("CITEPROC_CSL_LOCALES"); dir != "" {
		// Fixtures in other languages need the full set of locales.
		opts.Locales = os.DirFS(dir)
	}
	proc, err := citeproc.NewProcessor(style, items, opts)
	if err != nil {
		return "", fmt.Errorf("style: %w", err)
	}

	// Without CITATION-ITEMS, all items are cited together, once.
	citations := f.CitationItems
	if citations == nil {
		var all []CiteItem
		for it := range items.All() {
			all = append(all, CiteItem{ID: it.ID()})
		}
		citations = [][]CiteItem{all}
	}
	var cites []*citeproc.RenderedCitation
	for _, c := range citations {
		var ci citeproc.Citation
		for _, it := range c {
			ci.Items = append(ci.Items, citeproc.CitationItem{
				Key: it.ID, Locator: it.Locator, Label: it.Label,
				Prefix: it.Prefix, Suffix: it.Suffix,
				SuppressAuthor: it.SuppressAuthor, AuthorOnly: it.AuthorOnly,
			})
		}
		rc, err := proc.Cite(ci)
		if err != nil {
			return "", fmt.Errorf("citation items: %w", err)
		}
		cites = append(cites, rc)
	}

	if f.Mode == Citation {
		var b strings.Builder
		for _, c := range cites {
			b.WriteString(c.Format(citeproc.Text))
			b.WriteByte('\n')
		}
		return strings.TrimSpace(b.String()), nil
	}
	// The fixture parser turns &#38; into &, as hayagriva's does.
	return strings.ReplaceAll(proc.Bibliography().Format(citeproc.HTML), "&#38;", "&"), nil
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
