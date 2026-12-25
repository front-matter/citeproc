# testdata

Test fixtures and test lists for citeproc. See `docs/test-inventory.md` for
how the lists were produced.

## Pinned sources

| Source | Commit | Licence | Use here |
|---|---|---|---|
| [hayagriva](https://github.com/typst/hayagriva) 0.10.1 | `e51299ecd1a9f62b2f069af2f554ae4e84d50527` | MIT OR Apache-2.0 | Pass list, local fixtures and unit tests are ported from it |
| [CSL test suite](https://github.com/citation-style-language/test-suite) | `6eefc5b07c6969ab8999e48542acbcc131cba864` (2026-04-08) | **None stated** (no licence file; GitHub reports no licence) | Fetched at this commit for test runs, **not vendored** |
| [CSL schema](https://github.com/citation-style-language/schema) v1.0.2 | `506040022f6c37846343edd36658b23e85b5b8ff` | MIT | Term, variable and type tables in `internal/csl/taxonomy.go` |
| [CSL locales](https://github.com/citation-style-language/locales) | `8bef426f89f38c0789223c50e53ec2197bc50bb3` (2026-10-20) | CC BY-SA 3.0 | Primary-dialect table in `internal/locale/code.go`; parser corpus test; locales for test-suite runs (CI checks them out at this commit) |
| [CSL styles](https://github.com/citation-style-language/styles) | `45ded9ce7b9ca726e7675b4a8976748eec9e3707` (2026-10-21) | CC BY-SA 3.0 | Parser corpus test only, not vendored |

### Corpus test

`TestCorpus` in `internal/csl` parses external checkouts and fails on any
error or warning. It is skipped unless the directories are given:

```sh
CITEPROC_TEST_SUITE=/path/to/test-suite/processor-tests/humans \
CITEPROC_CSL_STYLES=/path/to/styles \
CITEPROC_CSL_LOCALES=/path/to/locales \
go test ./internal/csl -run TestCorpus -v
```

At the commits above, all 845 test-suite styles, all 10,865 repository
styles (2,863 independent, 8,002 dependent) and all 63 locales parse with no
errors and no warnings.

Without a licence, the CSL test-suite fixtures can't be redistributed, so
they are not committed here. The test runner (`internal/testsuite`) reads them
from a checkout of the pinned commit; CI checks it out in
`.github/workflows/test.yml`, which repeats the commit hash, so change both
together. Fixture names alone, as in the lists below, are fine to commit. The
CSL styles embedded in fixtures are CC BY-SA 3.0 in any case.

### Running the test suite

```sh
git clone https://github.com/citation-style-language/test-suite /tmp/csl-test-suite
git -C /tmp/csl-test-suite checkout 6eefc5b07c6969ab8999e48542acbcc131cba864
git clone https://github.com/citation-style-language/locales /tmp/csl-locales
git -C /tmp/csl-locales checkout 8bef426f89f38c0789223c50e53ec2197bc50bb3
CITEPROC_TEST_SUITE=/tmp/csl-test-suite/processor-tests/humans \
CITEPROC_CSL_LOCALES=/tmp/csl-locales \
go test ./internal/testsuite -run 'TestSuite$' -v
```

`TestSuite` needs both: `pass.txt` lists fixtures in languages that the
three embedded locales don't cover, so it fails without
`CITEPROC_CSL_LOCALES`. CI checks out both commits.

The test logs a summary of passes, failures, errors and skips by reason.
Fixtures that don't pass are reported as skipped with the reason, unless they
are in `pass.txt`; `-run 'TestSuite/<name>' -v` shows one fixture's output.
`TestLocal` runs the fixtures in `hayagriva/` and `TestAPA` those in `apa/`;
neither needs a checkout.

The runner compares citations and bibliographies as citeproc-js HTML
(`&#38;` read as `&`). At the pinned commits, 844 fixtures pass and 1 is
skipped.

hayagriva's skip rules (`internal/testsuite/skip.go`, and
`docs/test-inventory.md` §2) are lifted. Two kinds of fixture remain
unsupported: `BIB-ENTRIES` and `BIB-SECTION` sections, which no fixture at
the pinned commit uses, and `position_NearNoteWithPlugin`, which needs a
citeproc-js plugin. How the runner reads the rest:

- **`CITATIONS`** (citeproc-js's `processCitationCluster` calls) are
  replayed: the last call's citations are rendered in its order, and each
  is marked `>>` if citeproc-js would report it as changed, `..`
  otherwise. citeproc-js reports "tainted" citations rather than comparing
  texts, so the runner reads the Processor's internals
  (`internal/trace`) and applies its rules: the new citation; a citation
  whose cites changed position, near-note or
  first-reference-note-number; and every citation of an item whose
  first-reference-note-number or disambiguation changed, that was
  renumbered in a style that renders citation-number, or, in a note style
  with a `disambiguate` condition, that went from one citation to several.
- **No `CITATION-ITEMS` or `CITATIONS`:** every item is cited once, one
  citation each, in bibliography order (test-suite issue #66).
- **Cite-item `position` and `near-note`** set `CitationItem.Position` and
  `NearNote`.
- **Duplicate item ids:** the last item wins, in the first one's place.
- **hayagriva's fixtures** render with `Options.LinkURLs`, as its
  `bibliography-full` mode expects.

Of hayagriva's 17 local fixtures, 8 pass. The other 9 follow hayagriva
where it differs from citeproc-js: astronomical BC years (251 BC for -250),
page sorting, the nesting order of formatting, and a lower-case "ibid."
at the start of a note (citeproc-js capitalizes it, as the suite expects).

## Files

| File | Contents |
|---|---|
| `hayagriva-pass.txt` | The 511 test-suite fixtures hayagriva 0.10.1 passes |
| `apa-subset.txt` | The 263 fixtures whose CSL uses only features that `styles/apa.csl` uses |
| `apa-target.txt` | The 179 fixtures in both lists: the denominator of the day-6 target (pass at least 80%) |
| `pass.txt` | The ratchet (`plan.md` §4): fixtures that must keep passing. A listed fixture that fails, or can't be found, fails `TestSuite` or `TestLocal`. `go test ./internal/testsuite -update-pass` adds newly passing fixtures (with `CITEPROC_TEST_SUITE` set to include the suite). Fixtures from `hayagriva/` are listed as `hayagriva/<name>`, because three of their names also exist in the suite |
| `apa/` | Our APA 7 goldens, in the test-suite format; the CSL section names an embedded style (`apa`) instead of including it, and an optional `LOCALE` section (our extension) sets the output locale, e.g. `de-DE` |
| `hayagriva/` | The 17 fixtures of hayagriva's `tests/local`, vendored under its MIT licence (see `hayagriva/README.md`) |
| `items/zotero-builtin.json`, `items/zotero-bbt.json` | Synthetic CSL-JSON for two items as Zotero's built-in export and Better BibTeX write them (Extra-field notes, `journalAbbreviation`, string date parts, an attachment without a key). `TestZoteroBuiltinMatchesBBT` checks that both decode to the same items. Real exports are compared by `TestZoteroExports` when `CITEPROC_ZOTERO_EXPORT` and `CITEPROC_BBT_EXPORT` are set; they are never committed |

Lines starting with `#` are comments.
