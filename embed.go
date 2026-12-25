package citeproc

import (
	"embed"
	"io/fs"
)

//go:embed styles/*.csl
var embeddedStyles embed.FS

//go:embed locales/*.xml
var embeddedLocales embed.FS

var (
	styles  = mustSub(embeddedStyles, "styles")
	locales = mustSub(embeddedLocales, "locales")
)

// Styles returns the bundled CSL styles, one file per style named
// "<name>.csl" (for example "apa.csl") at the root of the file system.
func Styles() fs.FS { return styles }

// Locales returns the bundled CSL locale files, named "locales-<tag>.xml"
// (for example "locales-en-US.xml") at the root of the file system.
func Locales() fs.FS { return locales }

// mustSub panics if dir is missing, which can only happen if the go:embed
// patterns above and the directory names disagree.
func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic("citeproc: embedded " + dir + ": " + err.Error())
	}
	return sub
}
