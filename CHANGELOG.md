# Changelog

All notable changes to this project are documented in this file. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
project uses [Semantic Versioning](https://semver.org/). Before v1.0.0, minor
versions may change the API.

## [0.3.3] - 2027-01-01

### Added

- The embedded styles include `chicago-author-date` (Chicago),
  `harvard-cite-them-right` (Harvard), `ieee` (IEEE) and `vancouver-nlm`
  (Vancouver) with its parent style `nlm-citation-sequence`.
- `LoadStyle` loads a dependent style, such as `vancouver-nlm`, with the
  formatting of its parent style if the file system has that too.
- The embedded locales include British English (`en-GB`) and French
  (`fr-FR`).

### Changed

- Updated the embedded `apa` and `modern-language-association` styles to the
  current official versions of February 2026. APA writes "[Data set]", gives
  the publisher as author of software without an author, and "No." only
  before numeric report numbers. MLA uses "———" for repeated authors.
- Updated the embedded English locale to the official version of January 2026.
  The short months are "June", "July" and "Sept."; this also changes
  `vancouver`, but not `vancouver-nlm`.

### Fixed

- An edition that is an ordinal already ("2nd") prints as "2nd ed.", not
  "2ndnd ed.".
- Labels and terms in English take title case for items in other languages
  too: "(Ed.)", not "(ed.)", for the editor of a German chapter in APA.
- Names that initials tell apart get them even if two other names with the
  same family name can't be told apart. "Fenner, M. H. (2010)" no longer
  gets a year-suffix because of "Fenner, M. (2010)".
- Conditions see the variables that `cs:substitute` has rendered, as in
  citeproc-js. A web page without an author has its title in the right
  place in Vancouver, and a report without one its number in APA:
  "T (TR-2024-017). (2024)."
- `text-case="capitalize-first"` leaves words with capitals ("arXiv") and
  numbers ("5th") alone, and title case the parts of a word after an
  underscore ("some_data"). Title case keeps "the" lower-case after an
  abbreviation and a comma ("Gen. Nov., the Oldest").
- A bibliography entry shows no more authors before "et al." than the style
  asks for when its citation needs more names to be told apart (Chicago).
- Names that were told apart by given names keep them if a year-suffix is
  needed too: "(M. Fenner 2013a)" and "(M. H. Fenner 2013a)", not
  "(Fenner 2013a)" and "(Fenner 2013c)" (Chicago).
- Labels take title case in every language: "(Éd.)", not "(éd.)", in French
  APA.
- In locales with punctuation outside quotation marks (British English,
  French, German), no period follows a quoted title that ends with one or
  with "?" or "!": "‘Why?’ Nature", not "‘Why?’. Nature".
- Quotation marks of the locale don't count in sorting: in British English,
  "‘Overview’" sorts before "‘Overview (Preprint)’".

## [0.3.2] - 2026-12-31

### Fixed

- A hyphenated identifier in a number variable, such as the report number
  "TR-2024-017" or "SP 800-53", is no longer read as a range. It prints
  unchanged and with a singular label, "No. TR-2024-017", not
  "Nos. TR-2024–17", as in citeproc-js.
- Numbers keep their leading zeros: "017", not "17".
- An escaped hyphen (`\-`) in a number variable that is not numeric prints
  as a hyphen, without the backslash.

## [0.3.1] - 2026-12-30

### Added

- `citeproc.Markdown`, an output format: Pandoc Markdown as Pandoc's
  citeproc writes it. `*italic*`, `**bold**`, `^superscript^`,
  `~subscript~`, `[small caps]{.smallcaps}` and `[underlined]{.underline}`;
  links as `[text](url)` or `<url>`; second-field-align entries as
  `[1. ]{.csl-left-margin}[…]{.csl-right-inline}`; and the bibliography as
  fenced divs. Text is escaped so that it reads back as text. A format
  switched off inside another, as CSL's flip-flop does, closes and reopens
  the outer one. `citeproc render --format markdown` writes it.
- `citeproc.PandocHTML`, an output format: HTML as Pandoc writes
  citeproc's output. `<em>`, `<strong>`, `<u>`, `<span class="smallcaps">`,
  `<span class="nocase">` and `<span class="nodecoration">`; formats nest
  without flip-flop, as in Pandoc; quoted text in a `<span>`; `&amp;`,
  `&lt;` and `&gt;`. `citeproc render --format pandoc-html` writes it.
- `MergeItems` joins sets of items. The last set that has a key wins, as in
  Pandoc.
- `Options.PandocCites` follows Pandoc's citeproc in three places where it
  differs from citeproc-js. A cite with a prefix or suffix keeps its place,
  and only the cites between such cites are sorted; a narrative citation in
  a style without names in its citations is "(1)", not "Doe (1)"; and a cite
  that renders nothing, such as the rest of a narrative MLA citation, is
  left out instead of printing "[CSL STYLE ERROR: …]".
- `Options.MarkMissing` renders a cite whose key is unknown in its
  citation, as Pandoc does: the key in bold with a question mark, between
  the cite's prefix and suffix, "(Doe, 2020; <b>nope?</b>)". It comes last
  in a style that sorts its citations and keeps its place otherwise.

### Changed

- With `Options.CiteLink`, the author of a narrative citation is no longer
  linked; only the rest of it is, as in Pandoc: "Doe (<a>2000</a>)".

### Fixed

- In an entry without an author, the title that stands in for it lost the
  label of its edition or volume: "T (2nd)" is now "T (2nd ed.)".
- A literal date ("in press") was written twice in styles that render the
  year and the month separately, such as APA.
- A date range whose ends differ in precision lost the parts only its end
  has, or kept a dangling dash: 2017 to February 2018 is now "2017–February
  2018", not "2017–2018", and in APA "2017–2018, February". A month and day
  that both years share is written once there: "2017–2018, March 2".
- `ParseLocator` reads a label inside braces, "{p. x}", as Pandoc does.
- Collapsing citation numbers into a range ("1–3") dropped the prefix and
  suffix of the cites in it. A cite with either is now left out of ranges.
- With `Options.CiteLink` and `Options.LinkURLs`, a cite holding a URL, as
  a note style's full note does, was written as a link inside a link. The
  URL is now text, as in Pandoc.

## [0.3.0] - 2026-12-30

### Added

- `Style.IsNote` reports whether a style is a note style, whose citations
  go in footnotes numbered with `Citation.NoteNumber`.
- `RenderedCitation.NarrativeParts` returns a narrative citation's author
  and the rest of it separately, so that a note style can put the author in
  the text and the rest in a footnote.
- The embedded styles include `chicago-notes-bibliography` (Chicago Manual
  of Style 18th edition, notes and bibliography), a note style.

## [0.2.2] - 2026-12-30

### Changed

- `citeproc zotero export` leaves out files, web snapshots and notes without
  a parent item, which cannot have a citation key, and says how many.

## [0.2.1] - 2026-12-25

### Added

- `citeproc zotero export` writes a Zotero library or collection as one
  CSL-JSON array. It reads from the Zotero app's local API, zotero.org or
  any server with the Zotero Web API v3, follows the pages, accepts a
  collection key or name, and warns about items without a citation key.

## [0.2.0] - 2026-12-25

The first working release. Versions 0.1.x were placeholders without a
processor.

### Added

- A CSL 1.0.2 processor as a Go library. Its design ports the Rust crate
  [hayagriva](https://github.com/typst/hayagriva), and its output follows
  [citeproc-js](https://github.com/Juris-M/citeproc-js).
  - `LoadStyle` and `ParseStyle` load CSL styles. Parsed styles and locales
    are cached by content.
  - `ParseItems` decodes CSL-JSON as exported by Zotero and Better BibTeX.
    It accepts numbers written as strings and string date parts, and it
    reads Zotero's notes in the Extra field. Problems that don't stop
    decoding are reported by `Items.Warnings`.
  - `NewProcessor`, `Processor.Cite`, `Processor.Nocite` and
    `Processor.Bibliography` render one document's citations and its
    bibliography as citeproc-js-compatible HTML or as plain text.
  - Sorting, disambiguation (adding names, given names and year suffixes,
    and the `disambiguate` condition), cite grouping and collapsing,
    positions ("ibid", subsequent, near-note), citation labels and
    trigraphs, and subsequent-author substitution.
  - Sorting is locale-aware, using `golang.org/x/text/collate`.
  - `Citation.Narrative` renders "Doe (2020)" as one citation.
  - `Processor.ParseLocator` splits "pp. 3-5, emphasis added" into a label,
    a locator and a suffix, using the locale's terms.
  - `RenderedCitation.Missing` lists unknown keys instead of failing the
    citation.
  - `Options.CiteLink` links each cite to its bibliography entry in HTML.
    `Options.LinkURLs` links URLs, DOIs, PMIDs and PMCIDs.
- Embedded styles (`Styles()`): APA 7, MLA and Vancouver. Embedded locales
  (`Locales()`): en-US, de-DE and es-ES. Any other style or locale
  directory can be passed in.
- The `citeproc render` command reads CSL-JSON and writes citations and a
  bibliography. It has `--style`, `--locale`, `--cite`, `--all`, `--format`
  (html or text) and `--output json`.
- Conformance:
  - 844 of the 845 fixtures of the official CSL test suite pass. The other
    one needs a citeproc-js plugin.
  - APA 7 goldens, in English and in German, pass. The German ones are
    checked against German APA 7 guides.
  - CI keeps every passing fixture passing.

### Changed

- The module root is now an importable library package. The command moved
  to `cmd/citeproc`.
- Requires Go 1.27, the version Hugo requires.
- Homebrew installs citeproc as a cask instead of a formula.

[0.3.3]: https://github.com/front-matter/citeproc/compare/v0.3.2...v0.3.3
[0.3.2]: https://github.com/front-matter/citeproc/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/front-matter/citeproc/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/front-matter/citeproc/compare/v0.2.2...v0.3.0
[0.2.2]: https://github.com/front-matter/citeproc/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/front-matter/citeproc/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/front-matter/citeproc/compare/v0.1.8...v0.2.0
