module github.com/front-matter/citeproc/examples/goldmark-poc

go 1.27.0

require (
	github.com/front-matter/citeproc v0.0.0
	github.com/yuin/goldmark v1.8.8
)

require golang.org/x/text v0.45.0 // indirect

replace github.com/front-matter/citeproc => ../..
