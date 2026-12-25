# Spike report: a hayagriva-style CSL processor in Go

Status of the 7-day spike in [plan.md](../plan.md) §5, written on day 7
(2026-12-25). All numbers are at the commits pinned in
[testdata/README.md](../testdata/README.md), on an Apple M1 Pro with Go
1.27.5.

## Recommendation: go

citeproc renders APA 7 citations and bibliographies from CSL-JSON, passes
every APA-relevant fixture we targeted, and is fast enough that Hugo would
not notice it. The public API fits a goldmark extension: a proof-of-concept
renders Pandoc-style citations with it in about 360 lines. Four API changes
came out of that proof-of-concept (below); none of them changes the design.
We recommend continuing to a v0.2 release (estimate below), then the
goldmark extension.

## The three spike questions

1. **Can a hayagriva-style engine be ported to idiomatic Go in reasonable
   time?** Yes. The library is about 9,700 lines of Go plus 3,500 lines of
   tests, in the layout planned in plan.md §3 (the planned `internal/sortkey`
   ended up inside `internal/render`). It passes all 511 test-suite
   fixtures hayagriva 0.10.1 passes, plus 157 it fails. Where hayagriva and
   citeproc-js disagree we followed citeproc-js, because the test suite
   records its output; [port-map.md](port-map.md) §9 lists each case.
2. **Is parsing CSL XML at runtime fast enough for Hugo-scale sites?** Yes.
   A cold parse of APA takes 1.9 ms and a cached load 47 µs, so
   hayagriva's precompiled CBOR archive isn't needed.
3. **Does the public API fit a future goldmark extension?** Yes, with the
   four changes listed under "API changes".

## What works

- **CSL 1.0.2 parsing** of the whole schema: every style in the official
  repository parses (day 2).
- **CSL-JSON input**, decoded tolerantly in one streaming pass with
  `encoding/json/jsontext`, including what Zotero's built-in export and
  Better BibTeX produce (note-field variables, `journalAbbreviation`,
  string date parts, rich-text markup). Items are looked up by
  `citation-key`, then `id`.
- **Rendering** of all CSL elements to citeproc-js-compatible HTML and to
  plain text, with locale-aware sorting (`golang.org/x/text/collate`).
- **The `Processor`**, one per document:
  - positions;
  - disambiguation by adding names, given names (all rules), the
    `disambiguate` condition, and year-suffixes;
  - cite grouping and collapsing;
  - subsequent-author-substitute;
  - cite prefixes and suffixes, suppress-author and author-only;
  - `Nocite`.
- **A CLI**: `citeproc render --style apa [--cite …] [--format html|text]
  [--output json] items.json`. Errors go to stderr; the exit code is 1 for
  errors and 2 for invalid arguments.
- **Embedded styles and locales**: APA, MLA and Vancouver, and en-US,
  de-DE and es-ES. Any other `.csl` file or locale directory can be passed
  in.

## Test numbers

These are the numbers at the end of the spike. At v0.2, 844 of the 845
suite fixtures pass (1 skipped), all 263 of the APA subset, 14 of 14 APA
goldens (including two in de-DE) and 8 of 17 hayagriva fixtures; the
ratchet lists 866 fixtures.

| | Result |
|---|---|
| CSL test suite, all 845 fixtures | **668 pass**, 31 fail, 146 skipped |
| of which hayagriva 0.10.1 passes 511 | all 511 pass |
| `testdata/apa-target.txt` (target: 144 of 179) | **179 of 179** |
| `testdata/apa-subset.txt` (fixtures using only APA features) | 225 of 263 |
| Our APA 7 goldens (`testdata/apa/`) | 12 of 12 |
| hayagriva's local fixtures (`testdata/hayagriva/`) | 9 of 17 |
| Ratchet `testdata/pass.txt`, enforced in CI | 689 fixtures |

**Skipped (146).** We kept hayagriva's skip rules so that the counts
compare, except one: day 5 lifted the rule for cite prefixes and suffixes.

| Skip reason | Fixtures | Why |
|---|---:|---|
| HTML in a citation result | 54 | the harness compares citations as plain text, as hayagriva's does |
| `CITATIONS`, `BIBENTRIES` or `BIBSECTION` sections | 43 | they need citeproc-js's incremental API |
| HTML or a `note` field in the input | 24 | both are now supported |
| Date ranges in the input | 14 | ranges are supported |
| Cite position or near-note set by the fixture | 7 | the Processor computes positions itself |
| By name | 4 | quick-xml bugs in hayagriva |

The rules for HTML or a note in the input and for date ranges are probably
obsolete. Lifting them is the cheapest way to more coverage.

**Failing (31).**

| Area | Fixtures |
|---|---:|
| Citation labels and trigraphs (`disambiguate_CitationLabel*`, `disambiguate_Trigraph`, `magic_CitationLabel*`) | 5 |
| Names: Hebrew "and", markup inside names, et-al edge cases | 5 |
| Dates: undated items with year-suffixes and different access dates (2), negative and invalid dates (2) | 4 |
| Page-range formats (`page_Expand*`, `page_ChicagoWeird`) | 3 |
| citeproc-js bug reports | 3 |
| Other disambiguation (`IncrementalExtraText`, `InitializeWithButNoDisambiguation`) | 2 |
| Plurals and locator labels ("vol. 1, fol. 186", localized "&") | 3 |
| One each: capitalizing the first term, year-suffix delimiter, Turkish casing, French punctuation spacing, empty substitute term, `container-title-short` | 6 |

## Benchmarks

Details are in [benchmarks.md](benchmarks.md).

| Operation | Time |
|---|---:|
| Parse APA, cold / cached | 1.9 ms / 47 µs |
| Decode a real Zotero export (2,344 items, 3.4 MB) | 32 ms |
| A document with one citation (APA, including `NewProcessor`) | 117 µs |
| A 200-entry document, citations and bibliography as HTML | 7 ms (Vancouver), 18 ms (APA), 30 ms (MLA) |
| Citing all 2,344 items of a real library once, plus the bibliography | 52 ms (Vancouver), 228 ms (APA), 480 ms (MLA) |

A Hugo site parses its bibliography once per build and creates one
`Processor` per page. A typical page with a handful of citations costs well
under a millisecond.

## Hugo constraints

- **No cgo.** No package the library imports uses cgo, and it builds with
  `CGO_ENABLED=0`.
- **Dependencies.** The library imports only the standard library and
  `golang.org/x/text` (collation), at v0.45.0, the version Hugo requires.
  [hugo-citations.md](hugo-citations.md) §4 promised "standard library
  only"; that is no longer true, but Hugo gains no module. cobra is
  required only by the CLI, though it is listed in the root `go.mod`
  (plan.md §7, question 3).
- **Go version.** `go 1.27.0`, the same as Hugo.
- **Concurrency.** A `*Style` and an `*Items` set are immutable and shared;
  each document gets its own `Processor`. `TestProcessorConcurrent` renders
  the same document from eight goroutines sharing them, under `-race`, and
  gets identical output.
- **Global state.** There are process-wide caches of parsed styles and
  locales, keyed by file content (embedded locales by name). They hold
  immutable values and are safe for concurrent use. ~~The exported variables
  `Styles` and `Locales` can be reassigned by callers~~: in v0.2 they are
  functions, `Styles()` and `Locales()`.

## API changes found by the goldmark proof-of-concept

The proof-of-concept is in [examples/goldmark-poc/](../examples/goldmark-poc/),
a separate module, so goldmark stays out of citeproc's `go.mod`. It parses
`[@key]`, `[see @a, p. 12; @b]`, `[-@key]`, `@key` and `@key [p. 33]`. It
links citations to their entries and appends Pandoc's `<div id="refs">`
bibliography. Emails, links (`[@x](url)`) and Quarto cross-references
(`@fig-1`) are left alone, and unknown keys render as **key?** with a
warning.

These worked as designed:
- the two-phase flow: register all citations in an AST transformer, then
  render;
- sharing `*Style` and `*Items` between documents;
- `Bibliography.Entries` with their keys, used for anchors;
- `Bibliography.Meta`, used for a hanging-indent class.

These needed changes. All four were made at the start of v0.2
(`Citation.Narrative`, `Options.CiteLink`, `RenderedCitation.Missing` and
`Processor.ParseLocator`), and the proof-of-concept now uses them; it is
down to about 300 lines:

1. **Narrative citations need a composite mode.** "Doe (2020)" takes two
   `Cite` calls today, one author-only and one suppress-author. Those count
   as two citations for positions, so a following "ibid" or
   `et-al-subsequent` can come out wrong. Proposal: a `Narrative` field on
   `Citation` that renders "Doe (2020)" or "Doe (2020, p. 33)" as one
   citation, like citeproc-js's composite mode.
2. **Per-cite links.** Pandoc links each cite of a multi-cite citation to
   its own entry. citeproc renders a citation as a whole, and the style
   may reorder the cites (APA sorts them), so the extension can only link
   the whole citation to one entry. Proposal: an option
   (`Options.LinkCites`, or a link template) that wraps each cite's output
   in a link to `#ref-<key>`. The alternative is to return the output split
   by cite.
3. **Unknown keys.** `Cite` fails the whole citation on one unknown key, so
   the extension checks every key with `Items.Lookup` first. Proposal:
   `Cite` renders the known cites and reports the unknown ones in its
   result, which Pandoc's output needs anyway.
4. **Locator parsing.** Turning "p. 12" or "chap. 3" into a label and a
   locator needs the locale's terms. The proof-of-concept hard-codes
   English abbreviations. Proposal: a `Processor.ParseLocator(s)` that
   uses the locale's long, short and plural locator terms, as Pandoc does.

The proof-of-concept also confirmed the earlier plan to run the citation
parser ahead of goldmark's link parser and its Linkify extension.

## Gaps

- **Not verified:** ~~APA's de-DE conventions~~ (checked in v0.2, see
  below); es-ES; note styles; MLA and Vancouver beyond the unit tests.
- **APA in German (de-DE)**, checked in v0.2 against
  [Scribbr's German APA 7 handbook](https://www.scribbr.de/wp-content/uploads/2023/10/Die-deutschen-APA-Richtlinien-7-Auflage_Scribbr.pdf)
  and the [Uni Siegen summary](https://www.uni-siegen.de/files/default/media/documents/2026-07/apa_zitierregeln_kurzuebersicht.pdf)
  (goldens `testdata/apa/de-DE-*.txt`). The processor matches: Hrsg., S.,
  Aufl., Bd., Übers., "et al.", German titles keep their case, English
  periodical titles are title-cased, "von Bergen" sorts under V. Five
  differences come from `styles/apa.csl` or the de-DE locale, not the
  processor, and citeproc-js renders them the same way:
  - a comma before "&" ("Meyer, E., & Wagner, F."); the German guides
    omit it;
  - "2021, Mai 4"; the guides write "2021, 4. Mai" (the style fixes the
    month-day order);
  - "o. J."; Scribbr writes "o. D." (both are in use);
  - "Abgerufen 15. März 2023, von"; Scribbr writes "Abgerufen am";
  - "(Ursprünglich erschienen 1900)"; Scribbr writes "(Originalquelle
    veröffentlicht 1900)".

  Fixing them means a German variant of the APA style or upstream
  changes to the CSL style and locale repositories.
- **Not implemented:**
  - ~~citation labels and trigraphs~~ (done in v0.2);
  - ~~links in HTML output~~ (done in v0.2: `Options.LinkURLs`);
  - ~~rich-text markup inside names~~ (done in v0.2);
  - ~~locator label parsing inside locators ("vol. 1, fol. 186")~~ (done
    in v0.2);
  - citeproc-js's incremental API. The test runner now replays `CITATIONS`
    fixtures through the Processor and reproduces which citations
    citeproc-js reports as changed (`testdata/README.md`).
- **Our own decision:** an author-only citation drops the layout affixes
  ("Doe", not "(Doe)"), as in Pandoc. citeproc-js's behaviour here isn't
  covered by the test suite.
- **Licences:** NOTICE credits hayagriva (MIT/Apache-2.0) and citationberg.
  We followed citeproc-js's behaviour without copying code, though its
  note-field regexes match the same patterns. The CSL test suite has no
  licence, so it is fetched at a pinned commit, not vendored.

## Estimate to v0.2

v0.2 is the first release meant for use: APA is reliable, the API is
stable enough for the goldmark extension, and the docs are complete.

| Work | Estimate |
|---|---:|
| The four API changes above, with tests | 2–3 days |
| Lift the obsolete skip rules (HTML and notes in input, date ranges), and compare citations as HTML; fix what that exposes | 3–4 days |
| Links in HTML output (`link-bibliography`), rich text in names | 1 day |
| ~~de-DE APA check against real examples~~ (done) | 1 day |
| ~~Release: README, package docs and examples, changelog, goreleaser, and make `Styles`/`Locales` functions~~ (done) | 1 day |
| **Total** | **8–10 days** |

After v0.2, following [hugo-citations.md](hugo-citations.md) §5:
1. ~~`citeproc zotero export` in the CLI: 1–2 days.~~ Done after v0.2.0,
   without the optional `--cited`.
2. The goldmark extension in its own module, tested against Pandoc's
   output: 4–6 days.
3. A custom Hugo build on one real site, then the proposal to Hugo.

## Decisions to agree on for after the spike

1. Go ahead with v0.2 as scoped above.
2. The four API changes: a composite narrative mode, per-cite links, partial
   success on unknown keys, and locator parsing by locale.
3. ~~Where the goldmark extension lives~~ Decided: its own repository,
   `goldmark-citeproc`.
4. Whether to move the CLI into its own module, so cobra leaves the
   library's `go.mod` (plan.md §7, question 3).
