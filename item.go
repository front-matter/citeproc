package citeproc

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"

	"github.com/front-matter/citeproc/internal/value"
)

// Name is a CSL-JSON name: personal (family, given, particles, suffix) or
// literal.
type Name = value.Name

// Date is a CSL-JSON date: a date or date range, or a literal string.
type Date = value.Date

// DatePart is one end of a Date.
type DatePart = value.DatePart

// ErrUnknownItem is returned (wrapped) by Items.Lookup when no item has the
// requested key.
var ErrUnknownItem = errors.New("citeproc: unknown item")

// ItemError describes a problem with one item of a CSL-JSON input. It is
// used both for fatal errors and for the warnings returned by
// Items.Warnings.
type ItemError struct {
	Index    int    // 0-based position of the item in the input
	ID       string // the item's id, if known
	Line     int    // 1-based line of the item or variable; 0 if unknown
	Variable string // the variable concerned, if any
	Msg      string
}

func (e *ItemError) Error() string {
	var b strings.Builder
	if e.Line > 0 {
		fmt.Fprintf(&b, "line %d: ", e.Line)
	}
	fmt.Fprintf(&b, "item %d", e.Index)
	if e.ID != "" {
		fmt.Fprintf(&b, " (%q)", e.ID)
	}
	if e.Variable != "" {
		fmt.Fprintf(&b, ": %s", e.Variable)
	}
	b.WriteString(": ")
	b.WriteString(e.Msg)
	return b.String()
}

// Item is one bibliographic item, decoded from CSL-JSON. An Item is
// immutable once decoded and safe for concurrent use.
type Item struct {
	id    string
	typ   string
	vars  map[string]string
	names map[string][]Name
	dates map[string]Date
}

// ID returns the item's CSL-JSON id.
func (it *Item) ID() string { return it.id }

// Type returns the item's CSL type, such as "article-journal".
func (it *Item) Type() string { return it.typ }

// Key returns the key the item is cited by: its citation-key if it has one,
// and its id otherwise.
func (it *Item) Key() string {
	if k := it.vars["citation-key"]; k != "" {
		return k
	}
	return it.id
}

// Var returns a string or number variable as written in the input, or ""
// if it is not set. Strings may contain CSL-JSON rich-text markup.
func (it *Item) Var(name string) string { return it.vars[name] }

// Names returns a name variable, or nil if it is not set. The names are
// normalized (see Name.Normalize). The slice must not be modified.
func (it *Item) Names(name string) []Name { return it.names[name] }

// Date returns a date variable and whether it is set.
func (it *Item) Date(name string) (Date, bool) {
	d, ok := it.dates[name]
	return d, ok
}

// Has reports whether the variable is set, whatever its kind.
func (it *Item) Has(name string) bool {
	if _, ok := it.vars[name]; ok {
		return true
	}
	if _, ok := it.names[name]; ok {
		return true
	}
	_, ok := it.dates[name]
	return ok
}

// Items is a set of items parsed from CSL-JSON, indexed by key. It is
// immutable and safe for concurrent use, so one Items can serve every
// document of a site.
type Items struct {
	list     []*Item
	byKey    map[string]*Item
	byID     map[string]*Item
	warnings []*ItemError
	noKey    int // items whose id looks like a URI and have no citation-key
}

// ParseItems decodes a CSL-JSON array of items, as written by Zotero,
// Better BibTeX, Pandoc and the CSL test suite. An object with an "items"
// array, as some APIs return, is accepted too. The input is read in one
// streaming pass.
//
// Decoding is tolerant: numbers may be strings and the reverse, date parts
// may be strings, "raw" dates are parsed, and invalid UTF-8 is replaced by
// U+FFFD. Zotero's conventions are normalized: "key: value" lines in "note"
// (the Extra field) become variables, and journalAbbreviation and
// shortTitle are aliases of container-title-short and title-short.
// Problems that do not prevent decoding, such as an invalid date, a field
// that appears twice in an item (the first is used), a missing type, or an
// item without an id (which is skipped), are reported by Warnings. A
// leading byte-order mark is ignored.
//
// Items are looked up by citation-key, falling back to id. When two items
// have the same key, the first wins and a warning is recorded.
func ParseItems(r io.Reader) (*Items, error) {
	s := &Items{byKey: map[string]*Item{}, byID: map[string]*Item{}}
	err := decodeItems(r, func(it *Item, index, line int, warnings []*ItemError) {
		s.warnings = append(s.warnings, warnings...)
		if it != nil {
			s.add(it, index, line)
		}
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Items) add(it *Item, index, line int) {
	key := it.Key()
	if _, dup := s.byKey[key]; dup {
		s.warnings = append(s.warnings, &ItemError{Index: index, ID: it.id, Line: line,
			Msg: fmt.Sprintf("duplicate key %q; the first item with it is used", key)})
		return
	}
	s.list = append(s.list, it)
	s.byKey[key] = it
	if _, dup := s.byID[it.id]; !dup {
		s.byID[it.id] = it
	}
	if it.vars["citation-key"] == "" && strings.Contains(it.id, "://") {
		s.noKey++
	}
}

// MergeItems joins sets of items, such as those of several files. Of items
// with the same key, the one in the last set that has it is used, as in
// Pandoc, without a warning. The result has the warnings of all sets; the
// sets are not changed. A nil set is empty.
func MergeItems(sets ...*Items) *Items {
	last := map[string]*Item{}
	for _, set := range sets {
		if set != nil {
			for k, it := range set.byKey {
				last[k] = it
			}
		}
	}
	m := &Items{byKey: make(map[string]*Item, len(last)), byID: make(map[string]*Item, len(last))}
	for _, set := range sets {
		if set == nil {
			continue
		}
		m.warnings = append(m.warnings, set.warnings...)
		for _, it := range set.list {
			if last[it.Key()] == it {
				m.add(it, 0, 0)
			}
		}
	}
	return m
}

// Len returns the number of items.
func (s *Items) Len() int { return len(s.list) }

// All returns the items in input order.
func (s *Items) All() iter.Seq[*Item] {
	return func(yield func(*Item) bool) {
		for _, it := range s.list {
			if !yield(it) {
				return
			}
		}
	}
}

// Warnings returns the non-fatal problems found while decoding, in input
// order.
func (s *Items) Warnings() []*ItemError { return s.warnings }

// Lookup returns the item cited as key: the item with that citation-key,
// or else the item with that id. If there is none, the error wraps
// ErrUnknownItem.
func (s *Items) Lookup(key string) (*Item, error) {
	if it, ok := s.byKey[key]; ok {
		return it, nil
	}
	if it, ok := s.byID[key]; ok {
		return it, nil
	}
	hint := ""
	if s.noKey > 0 {
		hint = fmt.Sprintf(" (%d items have no citation key; set Citation Key in Zotero and re-export)", s.noKey)
	}
	return nil, fmt.Errorf("%w: no item with key %q%s", ErrUnknownItem, key, hint)
}
