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
	"github.com/front-matter/citeproc/internal/render"
	"github.com/front-matter/citeproc/internal/trace"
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
		style, err = citeproc.LoadStyle(citeproc.Styles(), name)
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
	opts := citeproc.Options{LinkURLs: f.LinkURLs, Locale: f.Locale}
	if dir := os.Getenv("CITEPROC_CSL_LOCALES"); dir != "" {
		// Fixtures in other languages need the full set of locales.
		opts.Locales = os.DirFS(dir)
	}
	newProc := func() (*citeproc.Processor, error) {
		proc, err := citeproc.NewProcessor(style, items, opts)
		if err != nil {
			return nil, fmt.Errorf("style: %w", err)
		}
		return proc, nil
	}
	if f.Clusters != nil {
		return renderClusters(f, newProc)
	}
	proc, err := newProc()
	if err != nil {
		return "", err
	}

	// Without CITATION-ITEMS, all items are cited together, once, in the
	// order of the sorted bibliography: citeproc-js's runner synthesizes
	// the citation after sorting the inputs (test-suite issue #66).
	citations := f.CitationItems
	if citations == nil {
		all, err := sortedItems(items, newProc)
		if err != nil {
			return "", err
		}
		citations = [][]CiteItem{all}
	}
	var cites []*citeproc.RenderedCitation
	for _, c := range citations {
		rc, err := proc.Cite(citation(c, 0))
		if err != nil {
			return "", fmt.Errorf("citation items: %w", err)
		}
		cites = append(cites, rc)
	}

	if f.Mode == Citation {
		var b strings.Builder
		for _, c := range cites {
			b.WriteString(c.Format(citeproc.HTML))
			b.WriteByte('\n')
		}
		return unescapeAmp(strings.TrimSpace(b.String())), nil
	}
	return bibliography(proc), nil
}

// sortedItems returns all items as cite items, in bibliography order if
// the style sorts its bibliography, else in input order.
func sortedItems(items *citeproc.Items, newProc func() (*citeproc.Processor, error)) ([]CiteItem, error) {
	var all []CiteItem
	for it := range items.All() {
		all = append(all, CiteItem{ID: it.ID(), Position: -1})
	}
	p, err := newProc()
	if err != nil {
		return nil, err
	}
	if err := p.Nocite("*"); err != nil {
		return nil, err
	}
	bib := p.Bibliography()
	if bib == nil || len(bib.Entries) != len(all) {
		return all, nil
	}
	sorted := make([]CiteItem, len(bib.Entries))
	for i, e := range bib.Entries {
		sorted[i] = CiteItem{ID: e.Key, Position: -1}
	}
	return sorted, nil
}

// citation converts fixture cite items to a citeproc.Citation.
func citation(items []CiteItem, note int) citeproc.Citation {
	ci := citeproc.Citation{NoteNumber: note}
	for _, it := range items {
		ci.Items = append(ci.Items, citeproc.CitationItem{
			Key: it.ID, Locator: it.Locator, Label: it.Label,
			Prefix: it.Prefix, Suffix: it.Suffix,
			SuppressAuthor: it.SuppressAuthor, AuthorOnly: it.AuthorOnly,
			NearNote: it.NearNote,
		})
		if it.Position >= 0 {
			ci.Items[len(ci.Items)-1].Position = citeproc.Position(it.Position + 1)
		}
	}
	return ci
}

// The fixture parser turns &#38; into &, as hayagriva's does.
func unescapeAmp(s string) string { return strings.ReplaceAll(s, "&#38;", "&") }

func bibliography(proc *citeproc.Processor) string {
	return unescapeAmp(proc.Bibliography().Format(citeproc.HTML))
}

// renderClusters replays CITATIONS, citeproc-js's processCitationCluster
// calls, with a batch Processor: after each call the document holds the
// call's citationsPre, its citation and its citationsPost, in that order.
// In citation mode the output lists the document's citations after the
// last call, as citeproc-js's test runner does: ">>[i]" for those the last
// call changed, moved or added, "..[i]" for the others.
func renderClusters(f *Fixture, newProc func() (*citeproc.Processor, error)) (string, error) {
	defs := map[string]Cluster{}
	type call struct {
		ids   []string
		out   []string
		proc  *citeproc.Processor
		trace *render.Trace
	}
	render := func(upto int) (*call, error) {
		last := f.Clusters[upto]
		for _, c := range f.Clusters[:upto+1] {
			defs[c.ID] = c
		}
		refs := append(append(append([]ClusterRef{}, last.Pre...), ClusterRef{ID: last.ID, NoteIndex: last.NoteIndex}), last.Post...)
		proc, err := newProc()
		if err != nil {
			return nil, err
		}
		cl := &call{proc: proc}
		var cites []*citeproc.RenderedCitation
		for _, r := range refs {
			c, ok := defs[r.ID]
			if !ok {
				return nil, fmt.Errorf("citations: unknown citation %q", r.ID)
			}
			rc, err := proc.Cite(citation(c.Items, r.NoteIndex))
			if err != nil {
				return nil, fmt.Errorf("citations: %w", err)
			}
			cl.ids = append(cl.ids, r.ID)
			cites = append(cites, rc)
		}
		cl.trace = trace.Processor(proc).Trace
		cl.out = make([]string, len(cites))
		for i, c := range cites {
			cl.out[i] = unescapeAmp(c.Format(citeproc.HTML))
		}
		return cl, nil
	}
	n := len(f.Clusters) - 1
	now, err := render(n)
	if err != nil {
		return "", err
	}
	if f.Mode != Citation {
		return bibliography(now.proc), nil
	}
	changed := map[string]bool{} // citation IDs citeproc-js re-renders
	if n == 0 {
		for _, id := range now.ids {
			changed[id] = true
		}
	} else {
		clear(defs)
		before, err := render(n - 1)
		if err != nil {
			return "", err
		}
		changed = tainted(before.ids, before.out, before.trace, now.ids, now.out, now.trace)
	}
	changed[f.Clusters[n].ID] = true
	var b strings.Builder
	for i, id := range now.ids {
		mark := ".."
		if changed[id] {
			mark = ">>"
		}
		fmt.Fprintf(&b, "%s[%d] %s\n", mark, i, now.out[i])
	}
	return strings.TrimSpace(b.String()), nil
}

// tainted returns the IDs of the citations that citeproc-js's
// processCitationCluster reports as changed when a call turns the
// citations before (ids0, texts0, tr0) into now (ids1, texts1, tr1). Like
// citeproc-js, it doesn't compare texts as such but marks citations
// "tainted":
//   - a citation whose cites changed position, near-note or
//     first-reference-note-number;
//   - every citation of a tainted item. An item is tainted if the
//     first-reference-note-number of one of its cites or its
//     disambiguation changed, if it was renumbered in a style that
//     renders citation-number, or, in a note style with a disambiguate
//     condition, if it went from one citation to several or back.
//
// A citation whose text changed is also reported, should none of these
// catch it.
func tainted(ids0, texts0 []string, tr0 *render.Trace, ids1, texts1 []string, tr1 *render.Trace) map[string]bool {
	type citeKey struct {
		pos   render.Position
		near  bool
		first int
	}
	key := func(c *render.Cite) citeKey {
		k := citeKey{pos: c.Position, near: c.NearNote}
		if c.Position != render.First {
			k.first = c.FirstNote
		}
		return k
	}
	type itemInfo struct {
		number, count int
		state         string
	}
	items := func(tr *render.Trace) map[string]*itemInfo {
		m := map[string]*itemInfo{}
		for _, cites := range tr.Cites {
			for _, c := range cites {
				id := c.Item.ID()
				in := m[id]
				if in == nil {
					in = &itemInfo{number: c.CitationNumber}
					if c.State != nil {
						in.state = fmt.Sprintf("%d %v %d %d %d", c.State.AddNames, c.State.Given, c.State.GivenAll, c.State.Disambiguate, c.State.YearSuffix)
					}
					m[id] = in
				}
				in.count++
			}
		}
		return m
	}
	old, cur := items(tr0), items(tr1)
	bad := map[string]bool{} // tainted item IDs
	for id, in := range cur {
		o, ok := old[id]
		if !ok {
			continue
		}
		if tr1.Numeric && o.number != in.number || o.state != in.state ||
			tr1.CountTaints && (o.count < 2) != (in.count < 2) {
			bad[id] = true
		}
	}
	before := map[string]int{}
	for i, id := range ids0 {
		before[id] = i
	}
	// A changed first-reference-note-number taints the item.
	for i, id := range ids1 {
		j, ok := before[id]
		if !ok || len(tr0.Cites[j]) != len(tr1.Cites[i]) {
			continue
		}
		for k, c := range tr1.Cites[i] {
			if key(tr0.Cites[j][k]).first != key(c).first {
				bad[c.Item.ID()] = true
			}
		}
	}
	out := map[string]bool{}
	for i, id := range ids1 {
		j, ok := before[id]
		if !ok || texts0[j] != texts1[i] {
			out[id] = true
			continue
		}
		c0, c1 := tr0.Cites[j], tr1.Cites[i]
		if len(c0) != len(c1) {
			out[id] = true
			continue
		}
		for k := range c1 {
			if key(c0[k]) != key(c1[k]) || bad[c1[k].Item.ID()] {
				out[id] = true
			}
		}
	}
	return out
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
	// citeproc-js's runner stores items by id, so of two items with one
	// id the last wins, in the first one's place.
	pos := map[string]int{}
	var kept []map[string]jsontext.Value
	dup := false
	for _, it := range items {
		v, ok := it["id"]
		if !ok {
			kept = append(kept, it)
			continue
		}
		id, _ := scalar(v)
		if i, seen := pos[id]; seen {
			kept[i] = it
			dup = true
			continue
		}
		pos[id] = len(kept)
		kept = append(kept, it)
	}
	items = kept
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
		if dup {
			return json.Marshal(items, json.Deterministic(true))
		}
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
