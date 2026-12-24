// Package value parses the values of CSL-JSON variables: numbers, page
// ranges, dates, names and rich text. It is a port of hayagriva's src/types
// (see docs/port-map.md §8), adapted to CSL-JSON. Name-particle parsing
// follows the behaviour of citeproc-js instead, because the CSL test suite
// is built on it.
//
// The types here are plain values with no locale or style knowledge.
// Rendering them (ordinals, localized dates, et-al) is internal/render's job.
package value
