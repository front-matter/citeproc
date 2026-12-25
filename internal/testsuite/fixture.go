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
	"strconv"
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
	// Position is citeproc-js's position (0 first, 1 subsequent, 2 ibid,
	// 3 ibid-with-locator), or -1 if not set; NearNote is nil if not set.
	Position int
	NearNote *bool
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
	Citations []byte
	// Clusters are the decoded CITATIONS: citeproc-js's
	// processCitationCluster calls, in order.
	Clusters []Cluster
	// LinkURLs renders with citeproc.Options.LinkURLs.
	LinkURLs bool
	// Locale is the output locale from the optional LOCALE section, our
	// own extension used by the APA goldens; empty means the style's
	// default locale.
	Locale     string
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
	f.Locale = strings.TrimSpace(sections["LOCALE"])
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
		if f.Clusters, err = parseCitations(f.Citations); err != nil {
			return nil, fmt.Errorf("%s: CITATIONS: %w", name, err)
		}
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
			it, err := decodeCiteItem(fields)
			if err != nil {
				return nil, fmt.Errorf("citation %d: %w", i, err)
			}
			cites[i] = append(cites[i], it)
		}
	}
	return cites, nil
}

func decodeCiteItem(fields map[string]jsontext.Value) (CiteItem, error) {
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
		return CiteItem{}, err
	}
	it.Position = -1
	if p := str("position"); p != "" {
		it.Position, _ = strconv.Atoi(p)
	}
	if nn := str("near-note"); nn != "" {
		b := nn == "true"
		it.NearNote = &b
	}
	if err != nil {
		return CiteItem{}, err
	}
	if it.ID == "" {
		return CiteItem{}, errors.New("cite item without id")
	}
	return it, nil
}

// Cluster is one processCitationCluster call: a citation, and the ids and
// note numbers of the citations before and after it.
type Cluster struct {
	ID        string
	Items     []CiteItem
	NoteIndex int
	Pre, Post []ClusterRef
}

// ClusterRef is an entry of citationsPre or citationsPost.
type ClusterRef struct {
	ID        string
	NoteIndex int
}

// parseCitations decodes CITATIONS: an array of [citation, citationsPre,
// citationsPost].
func parseCitations(data []byte) ([]Cluster, error) {
	var raw [][3]jsontext.Value
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	refs := func(v jsontext.Value) ([]ClusterRef, error) {
		var pairs [][2]jsontext.Value
		if err := json.Unmarshal(v, &pairs); err != nil {
			return nil, err
		}
		out := make([]ClusterRef, len(pairs))
		for i, p := range pairs {
			id, err := scalar(p[0])
			if err != nil {
				return nil, err
			}
			n, err := scalar(p[1])
			if err != nil {
				return nil, err
			}
			out[i].ID = id
			out[i].NoteIndex, _ = strconv.Atoi(n)
		}
		return out, nil
	}
	clusters := make([]Cluster, len(raw))
	for i, r := range raw {
		var c struct {
			CitationID    jsontext.Value              `json:"citationID"`
			CitationItems []map[string]jsontext.Value `json:"citationItems"`
			Properties    struct {
				NoteIndex jsontext.Value `json:"noteIndex"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(r[0], &c); err != nil {
			return nil, fmt.Errorf("call %d: %w", i, err)
		}
		cl := &clusters[i]
		var err error
		if cl.ID, err = scalar(c.CitationID); err != nil {
			return nil, err
		}
		n, err := scalar(c.Properties.NoteIndex)
		if err != nil {
			return nil, err
		}
		cl.NoteIndex, _ = strconv.Atoi(n)
		for _, fields := range c.CitationItems {
			it, err := decodeCiteItem(fields)
			if err != nil {
				return nil, fmt.Errorf("call %d: %w", i, err)
			}
			cl.Items = append(cl.Items, it)
		}
		if cl.Pre, err = refs(r[1]); err != nil {
			return nil, fmt.Errorf("call %d: citationsPre: %w", i, err)
		}
		if cl.Post, err = refs(r[2]); err != nil {
			return nil, fmt.Errorf("call %d: citationsPost: %w", i, err)
		}
	}
	return clusters, nil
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
