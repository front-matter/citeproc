[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Reference](https://pkg.go.dev/badge/github.com/front-matter/citeproc.svg)](https://pkg.go.dev/github.com/front-matter/citeproc)

# citeproc

citeproc is a [Citation Style Language](http://citationstyles.org/) (CSL) 1.0.2 cite processor written in Go. It renders citations and bibliographies from CSL-JSON items (as exported by Zotero) as HTML compatible with citeproc-js, or as plain text.

v0.2.0 is the first working release; the API may still change before v1.0. citeproc passes 844 of the 845 fixtures of the official CSL test suite (the other needs a citeproc-js plugin). APA 7 is the verified style, in English and in German (checked against German APA 7 guides). MLA, Vancouver and other styles render, but are not yet verified. See the [changelog](CHANGELOG.md) and [docs/spike-report.md](docs/spike-report.md) for known gaps.

## Usage

### Library

```bash
go get github.com/front-matter/citeproc   # requires Go 1.27
```

```go
style, err := citeproc.LoadStyle(citeproc.Styles(), "apa") // or citeproc.ParseStyle(data)
items, err := citeproc.ParseItems(file)                   // CSL-JSON; parse once, share
proc, err := citeproc.NewProcessor(style, items, citeproc.Options{Locale: "en-US"})

// One Processor per document: register its citations in order.
c, err := proc.Cite(citeproc.Citation{Items: []citeproc.CitationItem{
	{Key: "doe2020", Locator: "12"},
}})

fmt.Println(c.Format(citeproc.HTML))                      // (Doe, 2020, p. 12)
fmt.Println(proc.Bibliography().Format(citeproc.HTML))    // <div class="csl-bib-body">…
```

`Format` takes `citeproc.HTML` (citeproc-js's HTML), `citeproc.Text` (no formatting), `citeproc.Markdown` (Pandoc Markdown, as Pandoc's citeproc writes it: `*italic*`, `^superscript^`, `[small caps]{.smallcaps}`, `[text](url)`, with text escaped) or `citeproc.PandocHTML` (HTML as Pandoc writes it: `<em>`, `<strong>`, `<span class="smallcaps">`, no flip-flop, `&amp;`).

In-text citations such as "Doe (2020, p. 12)" set `Narrative: true` on the `Citation`. `proc.ParseLocator("pp. 3-5, emphasis added")` splits a Pandoc-style locator into the label, locator and suffix, using the locale's terms. `Options.CiteLink` links each cite in HTML output to its bibliography entry, for example `func(key string) string { return "#ref-" + key }`. `Options.LinkURLs` makes URLs, DOIs, PMIDs and PMCIDs links. Unknown keys don't fail a citation: they are left out and listed in `c.Missing`. Positions ("ibid", "subsequent") are computed from the order of `Cite` calls; a `CitationItem` can override them with `Position` and `NearNote`.

Items are looked up by `citation-key`, then `id`. Only cited items appear in the bibliography; add others with `proc.Nocite(keys...)`, or `proc.Nocite("*")` for all. A `Style` and an `Items` set are safe to share between goroutines; a `Processor` is not.

### Command line

```bash
citeproc render --style apa refs.json                                  # bibliography of all items
citeproc render --cite "doe2020, 12" --cite "doe2020, chap. 3; roe1999" --format text refs.json
citeproc render --style my-style.csl --locale de-DE --output json refs.json
```

`--format` is `html` (the default), `text`, `markdown` or `pandoc-html`. `--style` takes an embedded style (`apa`, `chicago-author-date`, `chicago-notes-bibliography`, `harvard-cite-them-right`, `ieee`, `modern-language-association`, `nlm-citation-sequence`, `vancouver`, `vancouver-nlm`) or a path to a `.csl` file. See `citeproc render --help`.

### Zotero

`citeproc zotero export` writes a Zotero library or collection as one CSL-JSON file, ready for `citeproc render`:

```bash
citeproc zotero export -o refs.json                         # the Zotero app's whole library
citeproc zotero export --collection "My site" -o refs.json  # one collection, by name or key
citeproc zotero export --url https://api.zotero.org/groups/12345 --key-file ~/.zotero-key -o refs.json
```

By default it reads from the Zotero app, whose local API must be turned on in Zotero → Settings → Advanced: "Allow other applications on this computer to communicate with Zotero". `--url` reads from zotero.org or any other server with the Zotero Web API v3; the API key comes from `--key-file` or `$ZOTERO_API_KEY`. Items are written in the order they were added to Zotero, so a committed file changes little between exports. Items without a Citation Key can only be cited by their `id`, an item URI; the command warns about them. Files, web snapshots and notes without a parent item are left out, because they are not bibliographic items and cannot have a Citation Key.

## Installation

Citeproc is a single Go binary, available for download from the [releases page](https://github.com/front-matter/citeproc/releases). Download the binary for your platform (Linux, Mac, Windows; X86 or ARM architecture), and place it in your PATH.

### Homebrew

To install citeproc on macOS using [Homebrew](https://brew.sh/), run:

```bash
brew install --cask front-matter/citeproc/citeproc
```

The binaries are not signed, so the cask removes macOS's quarantine flag from the installed binary. Users of the earlier formula (v0.1.x) should run `brew uninstall citeproc` first.

### Go

To install citeproc using Go 1.27 or later, run:

```bash
go install github.com/front-matter/citeproc/cmd/citeproc@latest
```

## Credits

citeproc ports the architecture and algorithms of [hayagriva](https://github.com/typst/hayagriva) (MIT/Apache-2.0), the Typst project's citation processor, and its page-range formatting from [citationberg](https://github.com/typst/citationberg). Where they differ from [citeproc-js](https://github.com/Juris-M/citeproc-js), citeproc follows citeproc-js's behaviour, which the CSL test suite records; no citeproc-js code is used. The embedded CSL styles and locales are from the [CSL project](https://citationstyles.org/) (CC BY-SA 3.0). See [NOTICE](NOTICE).

## Meta

Please note that this project is released with a [Contributor Code of Conduct](https://github.com/front-matter/citeproc/blob/main/CODE_OF_CONDUCT.md). By participating in this project you agree to abide by its terms.  

License: [MIT](https://github.com/front-matter/citeproc/blob/main/LICENSE)
