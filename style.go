package citeproc

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/locale"
)

// ParseError describes a problem at a line and column of a style or locale
// file. Fatal problems are returned in an ErrorList; non-fatal ones are
// reported by Style.Warnings. Use errors.As to extract the first ParseError
// from an error.
type ParseError = csl.ParseError

// ErrorList holds all fatal problems found while parsing a style or locale.
type ErrorList = csl.ErrorList

// ErrUnknownStyle is returned (wrapped) by LoadStyle when the style file does
// not exist.
var ErrUnknownStyle = errors.New("citeproc: unknown style")

// Style is a parsed and validated CSL style. It is immutable and safe for
// concurrent use; one Style can serve any number of processors.
type Style struct {
	ast *csl.Style
}

// LoadStyle reads "<name>.csl" from fsys (for example LoadStyle(Styles,
// "apa")) and parses it. Parsed styles are cached by file content, so loading
// the same style again is cheap and returns the same *Style.
//
// A dependent style, such as vancouver-nlm, renders as its parent style if
// fsys has that too, with its own title and default locale. Without the
// parent, NewProcessor returns ErrDependentStyle.
func LoadStyle(fsys fs.FS, name string) (*Style, error) {
	file := strings.TrimSuffix(name, ".csl") + ".csl"
	data, err := fs.ReadFile(fsys, file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w %q: %w", ErrUnknownStyle, name, err)
	}
	if err != nil {
		return nil, fmt.Errorf("citeproc: reading style %q: %w", name, err)
	}
	s, err := styleCache.get(data, parseStyle)
	if err != nil {
		return nil, fmt.Errorf("citeproc: style %q: %w", name, err)
	}
	if s.ast.IsDependent() {
		return loadParent(fsys, name, s)
	}
	return s, nil
}

// loadParent returns the dependent style s with the formatting of its parent
// style, or s itself if fsys doesn't have the parent.
func loadParent(fsys fs.FS, name string, s *Style) (*Style, error) {
	data, err := fs.ReadFile(fsys, path.Base(s.ast.IndependentParent())+".csl")
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("citeproc: reading the parent of style %q: %w", name, err)
	}
	parent, err := styleCache.get(data, parseStyle)
	if err != nil {
		return nil, fmt.Errorf("citeproc: parent of style %q: %w", name, err)
	}
	if parent.ast.IsDependent() {
		return s, nil
	}
	key := [2]*Style{s, parent}
	if v, ok := dependentCache.Load(key); ok {
		return v.(*Style), nil
	}
	ast := *parent.ast
	ast.Info = s.ast.Info
	if s.ast.DefaultLocale != "" {
		ast.DefaultLocale = s.ast.DefaultLocale
	}
	v, _ := dependentCache.LoadOrStore(key, &Style{ast: &ast})
	return v.(*Style), nil
}

// ParseStyle parses a CSL style from XML without caching.
func ParseStyle(data []byte) (*Style, error) {
	s, err := parseStyle(data)
	if err != nil {
		return nil, fmt.Errorf("citeproc: %w", err)
	}
	return s, nil
}

func parseStyle(data []byte) (*Style, error) {
	ast, err := csl.ParseStyle(data)
	if err != nil {
		return nil, err
	}
	return &Style{ast: ast}, nil
}

// Title returns the style's title from its metadata.
func (s *Style) Title() string { return s.ast.Info.Title }

// ID returns the style's identifier URI from its metadata.
func (s *Style) ID() string { return s.ast.Info.ID }

// IsNote reports whether the style is a note style (class="note"), whose
// citations go in footnotes, as opposed to an in-text style. Give each
// citation of a note style the number of its footnote in
// Citation.NoteNumber.
func (s *Style) IsNote() bool { return s.ast.Class == csl.ClassNote }

// Warnings returns non-fatal problems found while parsing: unknown
// elements, attributes, terms or variables, which were ignored.
func (s *Style) Warnings() []*ParseError { return s.ast.Warnings }

// localeLoader returns a locale.Loader that reads "locales-<tag>.xml" from
// fsys and caches parsed locales by file content.
func localeLoader(fsys fs.FS) locale.Loader {
	return func(tag string) (*csl.Locale, error) {
		// The embedded locales can't change, so skip reading and hashing
		// the file again (embed.FS is comparable; a non-comparable fsys
		// has another dynamic type, so == is false without panicking).
		if fsys == locales {
			if l, ok := builtinLocaleCache.Load(tag); ok {
				return l.(*csl.Locale), nil
			}
		}
		data, err := fs.ReadFile(fsys, "locales-"+tag+".xml")
		if err != nil {
			return nil, err
		}
		l, err := localeCache.get(data, csl.ParseLocale)
		if err != nil {
			return nil, fmt.Errorf("citeproc: locale %q: %w", tag, err)
		}
		if fsys == locales {
			builtinLocaleCache.Store(tag, l)
		}
		return l, nil
	}
}

// Caches of parsed styles and locales, keyed by the SHA-256 of the file.
// Keying by content rather than by (fs.FS, name) works for every fs.FS
// implementation (some are not comparable) and picks up edited files. The
// cached values are immutable, so sharing them does not affect output.
var (
	styleCache  memo[*Style]
	localeCache memo[*csl.Locale]
	// dependentCache maps a dependent style and its parent to the style
	// that joins them.
	dependentCache sync.Map
	// builtinLocaleCache maps a tag to its parsed embedded locale.
	builtinLocaleCache sync.Map
)

type memo[T any] struct{ m sync.Map }

type memoEntry[T any] struct {
	once sync.Once
	val  T
	err  error
}

func (c *memo[T]) get(data []byte, parse func([]byte) (T, error)) (T, error) {
	key := sha256.Sum256(data)
	v, _ := c.m.LoadOrStore(key, &memoEntry[T]{})
	e := v.(*memoEntry[T])
	e.once.Do(func() { e.val, e.err = parse(data) })
	return e.val, e.err
}
