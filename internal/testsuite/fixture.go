// Package testsuite parses and runs fixtures in the format of the CSL test
// suite (github.com/citation-style-language/test-suite), as hayagriva's
// tests/citeproc.rs does. See docs/port-map.md §10.
package testsuite

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Mode is what a fixture tests.
type Mode string

// The fixture modes. BibliographyFull is hayagriva's: a bibliography whose
// expected HTML includes links.
const (
	Citation         Mode = "citation"
	Bibliography     Mode = "bibliography"
	BibliographyFull Mode = "bibliography-full"
)

// IsBibliography reports whether m renders a bibliography.
func (m Mode) IsBibliography() bool { return m == Bibliography || m == BibliographyFull }

// CiteItem is one item of a CITATION-ITEMS citation.
type CiteItem struct {
	ID             string
	Locator        string
	Label          string
	Prefix         string
	Suffix         string
	SuppressAuthor bool
	AuthorOnly     bool
	// HasPosition and HasNearNote record whether the fixture sets
	// position or near-note, which the runner does not support yet.
	HasPosition bool
	HasNearNote bool
}

// Fixture is one parsed test-suite file.
type Fixture struct {
	Name        string
	Mode        Mode
	Description string
	// Result is the expected output with "&#38;" decoded and line endings
	// normalized, as hayagriva does.
	Result string
	CSL    []byte
	Input  []byte // CSL-JSON
	// CitationItems is one []CiteItem per citation, or nil if the fixture
	// cites every item once.
	CitationItems [][]CiteItem
	// Sections the runner does not support yet, kept raw.
	Citations  []byte
	BibEntries []byte
	BibSection []byte
}

// Expected returns the result in the form the runner compares against:
// trimmed for citations; for bibliographies, without the line breaks and
// indentation the suite uses to pretty-print HTML.
func (f *Fixture) Expected() string {
	r := strings.TrimSpace(f.Result)
	if f.Mode.IsBibliography() {
		r = indent.ReplaceAllString(r, "")
	}
	return r
}

var (
	indent  = regexp.MustCompile(`\n\s*`)
	openTag = regexp.MustCompile(`^>>=+\s*([A-Z-]+)\s*=+>>\s*$`)
	endTag  = regexp.MustCompile(`^<<=+\s*([A-Z-]+)\s*=+<<\s*$`)
)

// ErrMissingSection is returned (wrapped) by Parse when MODE, RESULT, CSL or
// INPUT is absent.
var ErrMissingSection = errors.New("missing section")

// Parse parses a fixture. Section markers may use any number of "="
// (hayagriva's local fixtures use four, the suite five). Text outside
// sections and unknown sections are ignored, and so is a leading
// byte-order mark.
func Parse(name string, data []byte) (*Fixture, error) {
	// Some fixtures (date_LocalizedDateFormats-*) start with a byte-order
	// mark.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	sections, err := splitSections(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	f := &Fixture{Name: name}
	for _, tag := range []string{"MODE", "RESULT", "CSL", "INPUT"} {
		if _, ok := sections[tag]; !ok {
			return nil, fmt.Errorf("%s: %w %s", name, ErrMissingSection, tag)
		}
	}
	switch m := Mode(strings.TrimSpace(sections["MODE"])); m {
	case Citation, Bibliography, BibliographyFull:
		f.Mode = m
	default:
		return nil, fmt.Errorf("%s: unknown mode %q", name, m)
	}
	f.Description = strings.TrimSpace(sections["DESCRIPTION"])
	f.Result = strings.NewReplacer("&#38;", "&", "\r\n", "\n").Replace(sections["RESULT"])
	f.CSL = []byte(sections["CSL"])
	f.Input = []byte(sections["INPUT"])
	if s, ok := sections["CITATION-ITEMS"]; ok {
		if f.CitationItems, err = parseCitationItems([]byte(s)); err != nil {
			return nil, fmt.Errorf("%s: CITATION-ITEMS: %w", name, err)
		}
	}
	if s, ok := sections["CITATIONS"]; ok {
		f.Citations = []byte(s)
	}
	if s, ok := sections["BIBENTRIES"]; ok {
		f.BibEntries = []byte(s)
	}
	if s, ok := sections["BIBSECTION"]; ok {
		f.BibSection = []byte(s)
	}
	return f, nil
}

// splitSections returns the content of each section by tag. Content keeps
// its line breaks; the marker lines are dropped.
func splitSections(data []byte) (map[string]string, error) {
	sections := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	var tag string
	var body strings.Builder
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSuffix(sc.Text(), "\r")
		if tag == "" {
			if m := openTag.FindStringSubmatch(line); m != nil {
				tag = m[1]
				body.Reset()
			}
			continue
		}
		if m := endTag.FindStringSubmatch(line); m != nil {
			if m[1] != tag {
				return nil, fmt.Errorf("line %d: section %s closed by %s", lineNo, tag, m[1])
			}
			if _, dup := sections[tag]; dup {
				return nil, fmt.Errorf("line %d: section %s appears twice", lineNo, tag)
			}
			sections[tag] = body.String()
			tag = ""
			continue
		}
		body.WriteString(line)
		body.WriteByte('\n')
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if tag != "" {
		return nil, fmt.Errorf("section %s is not closed", tag)
	}
	return sections, nil
}

// parseCitationItems decodes CITATION-ITEMS: an array of citations, each an
// array of cite items. Ids and locators may be numbers.
func parseCitationItems(data []byte) ([][]CiteItem, error) {
	var raw [][]map[string]jsontext.Value
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	cites := make([][]CiteItem, len(raw))
	for i, citation := range raw {
		for _, fields := range citation {
			var it CiteItem
			var err error
			str := func(k string) string {
				if err != nil {
					return ""
				}
				var s string
				s, err = scalar(fields[k])
				return s
			}
			it.ID = str("id")
			it.Locator = str("locator")
			it.Label = str("label")
			it.Prefix = str("prefix")
			it.Suffix = str("suffix")
			it.SuppressAuthor = str("suppress-author") == "true"
			it.AuthorOnly = str("author-only") == "true"
			if err != nil {
				return nil, err
			}
			_, it.HasPosition = fields["position"]
			_, it.HasNearNote = fields["near-note"]
			if it.ID == "" {
				return nil, fmt.Errorf("citation %d: cite item without id", i)
			}
			cites[i] = append(cites[i], it)
		}
	}
	return cites, nil
}

// scalar returns a JSON string, number or boolean as a string, and "" for
// an absent value or null.
func scalar(v jsontext.Value) (string, error) {
	switch v.Kind() {
	case 0, 'n':
		return "", nil
	case '"':
		var s string
		err := json.Unmarshal(v, &s)
		return s, err
	case '0', 't', 'f':
		return string(v), nil
	}
	return "", fmt.Errorf("unexpected value %s", v)
}
