// Package citeproc is a Citation Style Language (CSL) 1.0.2 processor.
//
// It renders citations and bibliographies from CSL-JSON items using CSL
// styles and locales. The design ports the architecture and algorithms of
// the Rust crate hayagriva (https://github.com/typst/hayagriva); see
// docs/port-map.md for how hayagriva modules map to packages in this module.
//
// The package is under construction: today it exposes the embedded styles
// and locales, parses styles with LoadStyle and ParseStyle, and decodes
// CSL-JSON items with ParseItems.
package citeproc
