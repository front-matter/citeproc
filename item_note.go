package citeproc

import (
	"regexp"
	"strings"

	"github.com/front-matter/citeproc/internal/csl"
)

// Zotero stores CSL variables it has no field for as "key: value" lines in
// its Extra field, which its CSL-JSON export passes through as "note".
// applyNoteFields lifts them into variables. It follows the behaviour of
// citeproc-js's CSL.parseNoteFieldHacks with the options citeproc-js uses
// by default (field_hack and allow_field_hack_date_override on, no per-type
// field validation). It is a reimplementation, not a translation:
// citeproc-js is CPAL/AGPL licensed (see NOTICE).
//
//   - Lines are read from the top. A first line that is not a field (a
//     title or comment) is skipped; parsing stops at the next line that is
//     not a field. Blank lines are skipped.
//   - A key is lower case with "-" and "_" (original-date) or all upper
//     case (DOI, PMID). Values run to the end of the line.
//   - Fields can also be written inline as {:key: value}.
//   - "type" replaces the item type if the value is a CSL type. Date variables replace an existing
//     date. Name variables are added as "family || given", or as a
//     literal without "||"; repeating a key adds names. Any other key sets
//     the variable only if the item doesn't have it.
//   - Lines that were used are removed from the note.
//
// Dates are parsed with the same rules as "raw" dates (ParseRawDate);
// citeproc-js's natural-language date parser is not ported, so other date
// strings become literals.
func (d *itemDecoder) applyNoteFields(it *Item, note string) {
	lines := strings.Split(expandInlineNoteFields(note), "\n")
	names := map[string][]Name{}
	var order []string // name keys in first-seen order
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := noteField.FindStringSubmatch(line)
		if m == nil {
			if i == 0 {
				continue
			}
			break
		}
		key, val := m[1], strings.TrimSpace(m[2])
		base := strings.TrimPrefix(key, "alt-")
		switch {
		case key == "type":
			// citeproc-js accepts any value; we keep lines whose value is
			// not a CSL type (Zotero users write "type: Billet") in the
			// note, as Better BibTeX does.
			if csl.IsItemType(val) {
				it.typ = val
				lines[i] = ""
			}
		case csl.VariableKindOf(base) == csl.DateVariable:
			if date, ok := rawOrLiteral(val); ok {
				it.dates[key] = date
			}
			lines[i] = ""
		case it.Has(key):
			// Keep the line: the item already sets this variable.
		case csl.VariableKindOf(base) == csl.NameVariable:
			if _, seen := names[key]; !seen {
				order = append(order, key)
			}
			if n, ok := noteName(val); ok {
				names[key] = append(names[key], n)
			}
			lines[i] = ""
		default:
			it.vars[key] = val
			lines[i] = ""
		}
	}
	for _, key := range order {
		it.names[key] = names[key]
	}
	if rest := strings.TrimSpace(strings.Join(lines, "\n")); rest != "" {
		it.vars["note"] = rest
	} else {
		delete(it.vars, "note")
	}
}

var (
	// The same patterns as citeproc-js's CSL.NOTE_FIELD_REGEXP and
	// CSL.NOTE_FIELDS_REGEXP, so that the same notes are accepted.
	noteField        = regexp.MustCompile(`^([\-_a-z]+|[A-Z]+):\s*([^}]+)$`)
	inlineNoteFields = regexp.MustCompile(`\{:(?:[\-_a-z]+|[A-Z]+):[^}]+\}`)
)

// expandInlineNoteFields puts each {:key: value} field on its own line, so
// that the line-based parser sees it. As in citeproc-js, a line is only
// expanded up to the first inline field that follows text which is not
// itself a field.
func expandInlineNoteFields(note string) string {
	if !strings.Contains(note, "{:") {
		return note
	}
	lines := strings.Split(note, "\n")
	for i, line := range lines {
		locs := inlineNoteFields.FindAllStringIndex(line, -1)
		if locs == nil {
			continue
		}
		var b strings.Builder
		prev := 0
		for j, loc := range locs {
			before := line[prev:loc[0]]
			field := line[loc[0]:loc[1]]
			if strings.TrimSpace(before) != "" && (i > 0 || j > 0) && !noteField.MatchString(before) {
				b.WriteString(line[prev:])
				prev = len(line)
				break
			}
			b.WriteString(before)
			b.WriteString("\n" + strings.TrimSpace(field[2:len(field)-1]) + "\n")
			prev = loc[1]
		}
		b.WriteString(line[prev:])
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// noteName parses a name written in a note field: "family || given", or a
// literal name. Like citeproc-js, it ignores values with more than one "||".
func noteName(val string) (Name, bool) {
	parts := strings.Split(val, "||")
	switch len(parts) {
	case 1:
		return Name{Literal: val}, true
	case 2:
		n := Name{
			Family:     strings.TrimSpace(parts[0]),
			Given:      strings.TrimSpace(parts[1]),
			ParseNames: true,
		}
		return n.Normalize(), true
	}
	return Name{}, false
}
