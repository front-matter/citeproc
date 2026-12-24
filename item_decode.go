package citeproc

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/value"
)

// The CSL-JSON decoder reads the input in one pass with encoding/json/
// jsontext, dispatching on token kinds; no value is decoded twice and no
// reflection is used.

// errSkip marks a value that was skipped because it has the wrong shape.
// The caller records a warning and carries on.
var errSkip = errors.New("skipped")

// decodeItems streams the items of a CSL-JSON array (or of the "items"
// array of an object) and calls add for each one.
func decodeItems(r io.Reader, add func(it *Item, index, line int, warnings []*ItemError)) error {
	lc := &lineCounter{r: skipBOM(r)}
	dec := jsontext.NewDecoder(lc,
		jsontext.AllowInvalidUTF8(true),
		// Duplicate names are allowed by the tokenizer so that we can
		// warn and keep the first, rather than fail the whole input.
		jsontext.AllowDuplicateNames(true),
	)
	fail := func(err error) error {
		var se *jsontext.SyntacticError
		if errors.As(err, &se) {
			return fmt.Errorf("citeproc: decoding items: line %d: %w", lc.line(se.ByteOffset), err)
		}
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return fmt.Errorf("citeproc: decoding items: %w", err)
	}
	errShape := errors.New(`citeproc: decoding items: expected an array of items or an object with "items"`)

	switch dec.PeekKind() {
	case '[':
	case '{':
		if found, err := seekItemsMember(dec); err != nil {
			return fail(err)
		} else if !found {
			return errShape
		}
	default:
		// Read the value so that malformed input reports a syntax error.
		if err := dec.SkipValue(); err != nil {
			return fail(err)
		}
		return errShape
	}
	if _, err := dec.ReadToken(); err != nil { // [
		return fail(err)
	}
	for index := 0; dec.PeekKind() != ']'; index++ {
		if dec.PeekKind() == jsontext.KindInvalid {
			_, err := dec.ReadToken()
			return fail(err)
		}
		d := itemDecoder{dec: dec, lc: lc, index: index}
		it, err := d.item()
		for _, w := range d.warnings {
			w.ID = d.id // the id may come after the fields warned about
		}
		if err != nil {
			var ie *ItemError
			if errors.As(err, &ie) {
				return fmt.Errorf("citeproc: %w", err)
			}
			return fail(err)
		}
		if it == nil {
			add(nil, index, d.line, d.warnings)
			continue
		}
		add(it, index, d.line, d.warnings)
	}
	if _, err := dec.ReadToken(); err != nil { // ]
		return fail(err)
	}
	// Skip the rest of a wrapper object, and reject trailing data.
	for dec.StackDepth() > 0 {
		if _, err := dec.ReadToken(); err != nil {
			return fail(err)
		}
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("unexpected data after the items")
		}
		return fail(err)
	}
	return nil
}

// skipBOM drops a leading UTF-8 byte-order mark, which some Windows tools
// write and JSON decoders reject.
func skipBOM(r io.Reader) io.Reader {
	br := bufio.NewReader(r)
	if b, err := br.Peek(3); err == nil && bytes.Equal(b, []byte("\xef\xbb\xbf")) {
		_, _ = br.Discard(3) // cannot fail: the bytes were just peeked
	}
	return br
}

// seekItemsMember reads an object up to the value of its "items" member.
func seekItemsMember(dec *jsontext.Decoder) (bool, error) {
	if _, err := dec.ReadToken(); err != nil { // {
		return false, err
	}
	for dec.PeekKind() == '"' {
		name, err := dec.ReadToken()
		if err != nil {
			return false, err
		}
		if name.String() == "items" && dec.PeekKind() == '[' {
			return true, nil
		}
		if err := dec.SkipValue(); err != nil {
			return false, err
		}
	}
	_, err := dec.ReadToken() // } or an error
	return false, err
}

// lineCounter counts the lines in the bytes read through it, so that byte
// offsets can be reported as line numbers. It keeps only the newlines the
// decoder has read ahead but not yet asked about: line must be called with
// offsets that do not decrease, which holds because the decoder reports
// positions in input order.
type lineCounter struct {
	r      io.Reader
	n      int64
	passed int     // newlines before the last offset asked about
	ahead  []int64 // offsets of newlines at or after it
}

func (lc *lineCounter) Read(p []byte) (int, error) {
	n, err := lc.r.Read(p)
	for i := bytes.IndexByte(p[:n], '\n'); i >= 0; {
		lc.ahead = append(lc.ahead, lc.n+int64(i))
		j := bytes.IndexByte(p[i+1:n], '\n')
		if j < 0 {
			break
		}
		i += j + 1
	}
	lc.n += int64(n)
	return n, err
}

// line returns the 1-based line of a byte offset already read.
func (lc *lineCounter) line(offset int64) int {
	k := 0
	for k < len(lc.ahead) && lc.ahead[k] < offset {
		k++
	}
	lc.passed += k
	lc.ahead = append(lc.ahead[:0], lc.ahead[k:]...)
	return lc.passed + 1
}

// fieldSet records the member names of one JSON object. Objects in CSL-JSON
// have few members, so a linear search beats a map.
type fieldSet []string

func (fs *fieldSet) add(name string) bool {
	for _, n := range *fs {
		if n == name {
			return false
		}
	}
	*fs = append(*fs, name)
	return true
}

// itemDecoder decodes one item and collects its warnings.
type itemDecoder struct {
	dec      *jsontext.Decoder
	lc       *lineCounter
	index    int
	line     int // line where the item starts
	id       string
	warnings []*ItemError
}

func (d *itemDecoder) warn(variable string, offset int64, format string, args ...any) {
	line := d.line
	if offset >= 0 {
		line = d.lc.line(offset)
	}
	d.warnings = append(d.warnings, &ItemError{Index: d.index, Line: line,
		Variable: variable, Msg: fmt.Sprintf(format, args...)})
}

func (d *itemDecoder) fail(format string, args ...any) error {
	return &ItemError{Index: d.index, ID: d.id, Line: d.line, Msg: fmt.Sprintf(format, args...)}
}

// Aliases written by Zotero's built-in CSL-JSON export, mapped to the CSL
// variables they stand for.
var variableAliases = map[string]string{
	"journalAbbreviation": "container-title-short",
	"shortTitle":          "title-short",
}

func (d *itemDecoder) item() (*Item, error) {
	dec := d.dec
	if dec.PeekKind() != '{' {
		if err := dec.SkipValue(); err != nil {
			return nil, err
		}
		d.line = d.lc.line(dec.InputOffset() - 1)
		return nil, d.fail("not a JSON object")
	}
	if _, err := dec.ReadToken(); err != nil { // {
		return nil, err
	}
	d.line = d.lc.line(dec.InputOffset() - 1)
	it := &Item{
		vars:  map[string]string{},
		names: map[string][]Name{},
		dates: map[string]Date{},
	}
	seen := make(fieldSet, 0, 32)
	var aliases map[string]string
	hasID := false
	for dec.PeekKind() == '"' {
		tok, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		key := tok.String()
		offset := dec.InputOffset()
		if !seen.add(key) {
			d.warn(key, offset, "field appears more than once; the first is used")
			if err := dec.SkipValue(); err != nil {
				return nil, err
			}
			continue
		}

		if target, ok := variableAliases[key]; ok {
			s, _, err := readScalar(dec)
			if err != nil {
				return nil, err
			}
			if s != "" {
				if aliases == nil {
					aliases = map[string]string{}
				}
				aliases[target] = s
			}
			continue
		}
		switch key {
		case "id":
			s, ok, err := readScalar(dec)
			if err != nil {
				return nil, err
			}
			it.id, d.id, hasID = s, s, ok && s != ""
			continue
		case "type":
			s, _, err := readScalar(dec)
			if err != nil {
				return nil, err
			}
			it.typ = s
			continue
		}
		switch csl.VariableKindOf(strings.TrimPrefix(key, "alt-")) {
		case csl.NameVariable:
			names, err := d.names(key, offset)
			if err != nil {
				return nil, err
			}
			if len(names) > 0 {
				it.names[key] = names
			}
		case csl.DateVariable:
			date, ok, err := d.date(key, offset)
			if err != nil {
				return nil, err
			}
			if ok {
				it.dates[key] = date
			}
		default:
			// Arrays and objects that are not CSL variables (Zotero's
			// "custom", "categories") are skipped by readScalar.
			s, ok, err := readScalar(dec)
			if err != nil {
				return nil, err
			}
			if ok {
				it.vars[key] = s
			}
		}
	}
	if _, err := dec.ReadToken(); err != nil { // }
		return nil, err
	}

	if !hasID {
		// An item without an id can't be cited. Skip it rather than fail
		// the whole input.
		d.warn("", -1, "missing id; the item is skipped")
		return nil, nil
	}
	for target, s := range aliases {
		if _, ok := it.vars[target]; !ok {
			it.vars[target] = s
		}
	}
	if note, ok := it.vars["note"]; ok {
		d.applyNoteFields(it, note)
	}
	switch {
	case it.typ == "":
		// citeproc-js renders such items; type conditions are false.
		d.warn("type", -1, "missing type")
	case !csl.IsItemType(it.typ):
		d.warn("type", -1, "unknown item type %q", it.typ)
	}
	if page, ok := it.vars["page"]; ok {
		if _, set := it.vars["page-first"]; !set {
			if first := pageFirst(page); first != "" {
				it.vars["page-first"] = first
			}
		}
	}
	return it, nil
}

// pageFirst derives page-first from page as citeproc-js does: the text
// before the first "&", ", ", "-" or "–", unless that dash is escaped.
func pageFirst(page string) string {
	cut := len(page)
	for _, sep := range []string{"&", ", ", "-", "–"} {
		if i := strings.Index(page, sep); i >= 0 && i < cut {
			cut = i
		}
	}
	first := strings.TrimSpace(page[:cut])
	if strings.HasSuffix(first, `\`) {
		return strings.TrimSpace(page)
	}
	return first
}

// readScalar reads a JSON string, number or boolean as a string. Null,
// arrays and objects are skipped and reported as not set.
func readScalar(dec *jsontext.Decoder) (string, bool, error) {
	switch dec.PeekKind() {
	case '"', '0':
		tok, err := dec.ReadToken()
		if err != nil {
			return "", false, err
		}
		return tok.String(), true, nil
	case 't':
		_, err := dec.ReadToken()
		return "true", err == nil, err
	case 'f':
		_, err := dec.ReadToken()
		return "false", err == nil, err
	}
	return "", false, dec.SkipValue()
}

// readBool reads true, "true", 1 and "1" as true.
func readBool(dec *jsontext.Decoder) (bool, error) {
	s, _, err := readScalar(dec)
	return s == "true" || s == "1", err
}

// readObject calls field for each member of an object, skipping members
// whose name was seen before. The caller has checked that the next token
// begins an object.
func readObject(dec *jsontext.Decoder, field func(name string) error) error {
	if _, err := dec.ReadToken(); err != nil { // {
		return err
	}
	var buf [8]string
	seen := fieldSet(buf[:0])
	for dec.PeekKind() == '"' {
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		name := tok.String()
		if !seen.add(name) {
			if err := dec.SkipValue(); err != nil {
				return err
			}
			continue
		}
		if err := field(name); err != nil {
			return err
		}
	}
	_, err := dec.ReadToken() // }
	return err
}

func (d *itemDecoder) names(key string, offset int64) ([]Name, error) {
	dec := d.dec
	switch dec.PeekKind() {
	case '[':
	case '"', '0', 't', 'f':
		s, _, err := readScalar(dec)
		if err != nil || s == "" {
			return nil, err
		}
		return []Name{{Literal: s}}, nil
	default:
		d.warn(key, offset, "expected an array of names")
		return nil, dec.SkipValue()
	}
	if _, err := dec.ReadToken(); err != nil { // [
		return nil, err
	}
	var names []Name
	for dec.PeekKind() != ']' {
		switch dec.PeekKind() {
		case '{':
		case '"', '0', 't', 'f':
			s, _, err := readScalar(dec)
			if err != nil {
				return nil, err
			}
			if s != "" {
				names = append(names, Name{Literal: s})
			}
			continue
		case jsontext.KindInvalid:
			_, err := dec.ReadToken()
			return nil, err
		default:
			d.warn(key, dec.InputOffset(), "expected a name object")
			if err := dec.SkipValue(); err != nil {
				return nil, err
			}
			continue
		}
		n := Name{ParseNames: true}
		err := readObject(dec, func(field string) error {
			var target *string
			switch field {
			case "family":
				target = &n.Family
			case "given":
				target = &n.Given
			case "dropping-particle":
				target = &n.DroppingParticle
			case "non-dropping-particle":
				target = &n.NonDroppingParticle
			case "suffix":
				target = &n.Suffix
			case "literal":
				target = &n.Literal
			case "comma-suffix":
				v, err := readBool(dec)
				n.CommaSuffix = v
				return err
			case "static-ordering":
				v, err := readBool(dec)
				n.StaticOrdering = v
				return err
			case "parse-names":
				v, err := readBool(dec)
				n.ParseNames = v
				return err
			default:
				return dec.SkipValue()
			}
			s, _, err := readScalar(dec)
			*target = s
			return err
		})
		if err != nil {
			return nil, err
		}
		if n == (Name{ParseNames: n.ParseNames}) {
			continue // an empty name
		}
		names = append(names, n.Normalize())
	}
	_, err := dec.ReadToken() // ]
	return names, err
}

func (d *itemDecoder) date(key string, offset int64) (Date, bool, error) {
	dec := d.dec
	switch dec.PeekKind() {
	case '{':
	case '"', '0':
		s, _, err := readScalar(dec)
		if err != nil {
			return Date{}, false, err
		}
		date, ok := rawOrLiteral(s)
		return date, ok, nil
	default:
		d.warn(key, offset, "expected a date object")
		return Date{}, false, dec.SkipValue()
	}
	var (
		date              Date
		parts             [][]int
		partsErr          error
		partsText         string
		raw, literal, sea string
		hasParts, circa   bool
	)
	err := readObject(dec, func(field string) error {
		var err error
		switch field {
		case "date-parts":
			hasParts = true
			var v jsontext.Value
			if v, err = dec.ReadValue(); err != nil {
				return err
			}
			partsText = string(bytes.TrimSpace(v))
			parts, partsErr = dateParts(v)
		case "raw":
			raw, _, err = readScalar(dec)
		case "literal":
			literal, _, err = readScalar(dec)
		case "season":
			sea, _, err = readScalar(dec)
		case "circa":
			circa, err = readBool(dec)
		default:
			err = dec.SkipValue()
		}
		return err
	})
	if err != nil {
		return Date{}, false, err
	}
	ok := false
	if hasParts {
		switch {
		case partsErr != nil:
			d.warn(key, offset, "%v", partsErr)
		case len(parts) > 0:
			if date, ok = value.DateFromParts(parts); !ok {
				d.warn(key, offset, "invalid date-parts %s", partsText)
			}
		}
	}
	if !ok && raw != "" {
		date, _ = rawOrLiteral(raw)
		ok = true
	}
	if literal != "" {
		date.Literal = literal
		ok = true
	}
	if !ok {
		return Date{}, false, nil
	}
	if season := parseSeason(sea); season > 0 {
		date.Season = season
	} else if sea != "" {
		d.warn(key, offset, "unknown season %q", sea)
	}
	date.Circa = date.Circa || circa
	return date, true, nil
}

// rawOrLiteral parses a raw date string, keeping it as a literal if it is
// not a date we can parse.
func rawOrLiteral(s string) (Date, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Date{}, false
	}
	if d, ok := value.ParseRawDate(s); ok {
		return d, true
	}
	return Date{Literal: s}, true
}

// dateParts decodes the raw "date-parts" value, whose numbers may be
// strings (as in Zotero exports); empty strings are skipped.
func dateParts(v jsontext.Value) ([][]int, error) {
	invalid := fmt.Errorf("invalid date-parts %s", bytes.TrimSpace(v))
	dec := jsontext.NewDecoder(bytes.NewReader(v), jsontext.AllowInvalidUTF8(true))
	if dec.PeekKind() != '[' {
		return nil, invalid
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, invalid
	}
	var parts [][]int
	for dec.PeekKind() == '[' {
		if _, err := dec.ReadToken(); err != nil {
			return nil, invalid
		}
		var p []int
		for k := dec.PeekKind(); k != ']'; k = dec.PeekKind() {
			if k != '"' && k != '0' {
				return nil, invalid
			}
			s, _, err := readScalar(dec)
			if err != nil {
				return nil, invalid
			}
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			n, err := strconv.Atoi(s)
			if err != nil {
				f, ferr := strconv.ParseFloat(s, 64)
				if ferr != nil || f != float64(int(f)) {
					return nil, fmt.Errorf("invalid number %q in date-parts", s)
				}
				n = int(f)
			}
			p = append(p, n)
		}
		if _, err := dec.ReadToken(); err != nil { // ]
			return nil, invalid
		}
		parts = append(parts, p)
	}
	if dec.PeekKind() != ']' {
		return nil, invalid
	}
	// [[]] and [[], []] mean no date.
	for len(parts) > 0 && len(parts[len(parts)-1]) == 0 {
		parts = parts[:len(parts)-1]
	}
	return parts, nil
}

func parseSeason(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "spring":
		return 1
	case "2", "summer":
		return 2
	case "3", "autumn", "fall":
		return 3
	case "4", "winter":
		return 4
	}
	return 0
}
