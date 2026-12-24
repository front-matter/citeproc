package testsuite

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/front-matter/citeproc"
	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/locale"
	"github.com/front-matter/citeproc/internal/render"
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

// renderFixture produces a fixture's output: one line of plain text per citation
// in citation mode, citeproc-js HTML in bibliography mode. Like hayagriva's
// harness, it compares citations without formatting.
func renderFixture(f *Fixture) (string, error) {
	data := f.CSL
	if name := strings.TrimSpace(string(data)); !strings.Contains(name, "<") {
		// Our own goldens (testdata/apa) name an embedded style.
		var err error
		if data, err = fs.ReadFile(citeproc.Styles, name+".csl"); err != nil {
			return "", fmt.Errorf("style: %w", err)
		}
	}
	style, err := csl.ParseStyle(data)
	if err != nil {
		return "", fmt.Errorf("style: %w", err)
	}
	if style.Citation == nil {
		return "", errors.New("style: dependent styles are not supported")
	}
	chain, err := locale.New(style, "", localeLoader())
	if err != nil {
		return "", fmt.Errorf("locale: %w", err)
	}
	input, err := withIDs(f.Input)
	if err != nil {
		return "", fmt.Errorf("input: %w", err)
	}
	items, err := citeproc.ParseItems(bytes.NewReader(input))
	if err != nil {
		return "", fmt.Errorf("input: %w", err)
	}
	eng := &render.Engine{Style: style, Locale: chain}

	// Without CITATION-ITEMS, all items are cited together, once.
	citations := f.CitationItems
	if citations == nil {
		var all []CiteItem
		for it := range items.All() {
			all = append(all, CiteItem{ID: it.ID()})
		}
		citations = [][]CiteItem{all}
	}
	// Bibliography order is first-mention order until day 5 sorts.
	var cited []*citeproc.Item
	number := map[string]int{}
	resolved := make([][]render.Cite, len(citations))
	for i, c := range citations {
		for _, ci := range c {
			it, err := items.Lookup(ci.ID)
			if err != nil {
				return "", fmt.Errorf("citation items: %w", err)
			}
			if number[it.ID()] == 0 {
				cited = append(cited, it)
				number[it.ID()] = len(cited)
			}
			resolved[i] = append(resolved[i], render.Cite{Item: it, Locator: ci.Locator, Label: ci.Label, CitationNumber: number[it.ID()]})
		}
	}

	var b strings.Builder
	if f.Mode == Citation {
		for _, c := range resolved {
			b.WriteString(render.Plain(eng.Citation(c)))
			b.WriteByte('\n')
		}
		return strings.TrimSpace(b.String()), nil
	}
	if style.Bibliography == nil {
		return "", errors.New("style: no bibliography")
	}
	b.WriteString(`<div class="csl-bib-body">`)
	for i, it := range cited {
		e := eng.BibEntry(it, i+1)
		if e.Rest.Empty() && e.First.Empty() {
			continue
		}
		b.WriteString(`<div class="csl-entry">`)
		if e.First != nil {
			b.WriteString(`<div class="csl-left-margin">` + render.HTML(e.First) + `</div><div class="csl-right-inline">` + render.HTML(e.Rest) + `</div>`)
		} else {
			b.WriteString(render.HTML(e.Rest))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	// The fixture parser turns &#38; into &, as hayagriva's does.
	return strings.ReplaceAll(b.String(), "&#38;", "&"), nil
}

// localeLoader reads locales from CITEPROC_CSL_LOCALES (a checkout of
// citation-style-language/locales) if set, else from the embedded ones.
// Fixtures in other languages need the full set.
func localeLoader() locale.Loader {
	if dir := os.Getenv("CITEPROC_CSL_LOCALES"); dir != "" {
		return locale.FSLoader(os.DirFS(dir))
	}
	return locale.FSLoader(citeproc.Locales)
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
