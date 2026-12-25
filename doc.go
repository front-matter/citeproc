// Package citeproc is a Citation Style Language (CSL) 1.0.2 processor.
//
// It renders citations and bibliographies from CSL-JSON items using CSL
// styles and locales. The design ports the architecture and algorithms of
// the Rust crate hayagriva (https://github.com/typst/hayagriva); see
// docs/port-map.md for how hayagriva modules map to packages in this module.
//
// Load a style with LoadStyle (or ParseStyle) and items with ParseItems,
// then create one Processor per document. Register the document's
// citations in order with Processor.Cite; their output, and the
// Bibliography, are computed when first read, because disambiguation,
// year-suffixes and numbering depend on every citation. The bibliography
// lists the cited items, plus those added with Processor.Nocite ("*" adds
// all). Output is citeproc-js-compatible HTML or plain text.
//
// Sorting uses locale-aware collation from golang.org/x/text/collate.
package citeproc
