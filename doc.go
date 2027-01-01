// Package citeproc is a Citation Style Language (CSL) 1.0.2 processor.
//
// It renders citations and bibliographies from CSL-JSON items, as exported
// by Zotero or Better BibTeX, with CSL styles and locales. Output is
// citeproc-js-compatible HTML or plain text. The design ports the Rust crate
// hayagriva (https://github.com/typst/hayagriva); where hayagriva and
// citeproc-js differ, citeproc follows citeproc-js, as recorded by the CSL
// test suite.
//
// # Usage
//
// Load a style with LoadStyle (from Styles or any fs.FS) or ParseStyle, and
// items with ParseItems. Both can be shared between goroutines. Then create
// one Processor per document and register the document's citations in
// order with Processor.Cite:
//
//	style, err := citeproc.LoadStyle(citeproc.Styles(), "apa")
//	items, err := citeproc.ParseItems(file)
//	proc, err := citeproc.NewProcessor(style, items, citeproc.Options{})
//	c, err := proc.Cite(citeproc.Citation{Items: []citeproc.CitationItem{
//		{Key: "doe2020", Locator: "12"},
//	}})
//	fmt.Println(c.Format(citeproc.HTML))                   // (Doe, 2020, p. 12)
//	fmt.Println(proc.Bibliography().Format(citeproc.HTML)) // <div class="csl-bib-body">…
//
// The output of a citation, and the Bibliography, are computed when first
// read, because disambiguation, year-suffixes, positions ("ibid") and
// numbering depend on every citation in the document. The bibliography
// lists the cited items, plus those added with Processor.Nocite ("*" adds
// all). Unknown keys don't fail a citation; they are listed in
// RenderedCitation.Missing.
//
// Citations and entries are written in one of four formats: HTML, as
// citeproc-js writes it; Text, without formatting; Markdown, Pandoc
// Markdown as Pandoc's citeproc writes it; or PandocHTML, HTML as Pandoc
// writes it.
//
// # Styles and locales
//
// Styles returns the embedded styles (apa, chicago-author-date,
// chicago-notes-bibliography, harvard-cite-them-right, ieee,
// modern-language-association, nlm-citation-sequence, vancouver,
// vancouver-nlm) and Locales the embedded locales (en-US, en-GB,
// de-DE, es-ES, fr-FR). Pass other locale files in Options.Locales.
// Sorting uses locale-aware collation from golang.org/x/text/collate.
package citeproc
