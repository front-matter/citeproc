// Package trace lets the test-suite runner see how a citeproc.Processor
// processed a document, without adding that to the public API.
package trace

import "github.com/front-matter/citeproc/internal/render"

// Processor is set by package citeproc. It processes p, a
// *citeproc.Processor, with tracing on and returns the result.
var Processor func(p any) *render.Result
