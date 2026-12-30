// Package cli implements the citeproc command's subcommands on top of the
// public citeproc API, so that cmd/citeproc only parses flags.
package cli

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/front-matter/citeproc"
)

// ErrUsage marks errors in the command's arguments (exit code 2).
var ErrUsage = errors.New("invalid arguments")

// RenderOptions configure Render.
type RenderOptions struct {
	// Style is an embedded style name ("apa") or a path to a .csl file.
	Style string
	// Locale is a BCP 47 tag; empty means the style's default.
	Locale string
	// Format is the markup of citations and entries: "html", "text",
	// "markdown" or "pandoc-html".
	Format string
	// JSON writes one JSON object instead of text.
	JSON bool
	// Cites are citations to render, in document order. Each is a
	// ";"-separated list of cites "key" or "key, locator" (a page).
	// Without cites, every item is listed in the bibliography.
	Cites []string
	// All adds every item to the bibliography, cited or not.
	All bool
}

// Output is Render's JSON output.
type Output struct {
	Citations    []string     `json:"citations"`
	Bibliography Bibliography `json:"bibliography"`
	Warnings     []string     `json:"warnings"`
}

// Bibliography is the bibliography part of Output.
type Bibliography struct {
	HangingIndent    bool    `json:"hanging_indent"`
	SecondFieldAlign string  `json:"second_field_align,omitempty"`
	LineSpacing      int     `json:"line_spacing"`
	EntrySpacing     int     `json:"entry_spacing"`
	Entries          []Entry `json:"entries"`
}

// Entry is one bibliography entry of Output.
type Entry struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Output string `json:"output"`
}

// Render reads CSL-JSON items from in and writes the citations and the
// bibliography to stdout. Warnings go to stderr.
func Render(stdout, stderr io.Writer, in io.Reader, opts RenderOptions) error {
	format, err := parseFormat(opts.Format)
	if err != nil {
		return err
	}
	style, err := loadStyle(opts.Style)
	if err != nil {
		return err
	}
	items, err := citeproc.ParseItems(in)
	if err != nil {
		return fmt.Errorf("reading items: %w", err)
	}
	var warnings []string
	for _, w := range style.Warnings() {
		warnings = append(warnings, "style: "+w.Error())
	}
	for _, w := range items.Warnings() {
		warnings = append(warnings, "items: "+w.Error())
	}

	p, err := citeproc.NewProcessor(style, items, citeproc.Options{Locale: opts.Locale})
	if err != nil {
		return err
	}
	var cites []*citeproc.RenderedCitation
	for _, spec := range opts.Cites {
		c, err := parseCitation(p, spec)
		if err != nil {
			return err
		}
		rc, err := p.Cite(c)
		if err != nil {
			return fmt.Errorf("citation %q: %w", spec, err)
		}
		for _, k := range rc.Missing {
			warnings = append(warnings, fmt.Sprintf("citation %q: no item with key %q", spec, k))
		}
		cites = append(cites, rc)
	}
	if len(opts.Cites) == 0 || opts.All {
		if err := p.Nocite("*"); err != nil {
			return err
		}
	}

	for _, w := range warnings {
		if _, err := fmt.Fprintln(stderr, "warning:", w); err != nil {
			return err
		}
	}
	bib := p.Bibliography()
	if opts.JSON {
		out := Output{
			Citations: []string{},
			Bibliography: Bibliography{
				HangingIndent:    bib.Meta.HangingIndent,
				SecondFieldAlign: bib.Meta.SecondFieldAlign,
				LineSpacing:      bib.Meta.LineSpacing,
				EntrySpacing:     bib.Meta.EntrySpacing,
				Entries:          []Entry{},
			},
			Warnings: append([]string{}, warnings...),
		}
		for _, c := range cites {
			out.Citations = append(out.Citations, c.Format(format))
		}
		for _, e := range bib.Entries {
			out.Bibliography.Entries = append(out.Bibliography.Entries, Entry{ID: e.ID, Key: e.Key, Output: e.Format(format)})
		}
		if err := json.MarshalWrite(stdout, out, json.Deterministic(true)); err != nil {
			return err
		}
		_, err := fmt.Fprintln(stdout)
		return err
	}
	var b strings.Builder
	for _, c := range cites {
		b.WriteString(c.Format(format) + "\n")
	}
	if len(cites) > 0 && len(bib.Entries) > 0 {
		b.WriteString("\n")
	}
	if len(bib.Entries) > 0 {
		b.WriteString(bib.Format(format) + "\n")
	}
	_, err = io.WriteString(stdout, b.String())
	return err
}

func parseFormat(s string) (citeproc.Format, error) {
	switch s {
	case "", "html":
		return citeproc.HTML, nil
	case "text":
		return citeproc.Text, nil
	case "markdown":
		return citeproc.Markdown, nil
	case "pandoc-html":
		return citeproc.PandocHTML, nil
	}
	return 0, fmt.Errorf("%w: --format must be html, text, markdown or pandoc-html, not %q", ErrUsage, s)
}

// loadStyle loads an embedded style by name, or a .csl file by path.
func loadStyle(s string) (*citeproc.Style, error) {
	if strings.HasSuffix(s, ".csl") || strings.ContainsRune(s, filepath.Separator) {
		data, err := os.ReadFile(s)
		if err != nil {
			return nil, fmt.Errorf("reading style: %w", err)
		}
		st, err := citeproc.ParseStyle(data)
		if err != nil {
			return nil, fmt.Errorf("parsing style %s: %w", s, err)
		}
		return st, nil
	}
	st, err := citeproc.LoadStyle(citeproc.Styles(), s)
	if err != nil {
		return nil, fmt.Errorf("%w: style %q is not embedded; pass a path to a .csl file: %w", ErrUsage, s, err)
	}
	return st, nil
}

// parseCitation parses "key1; key2, p. 12" into a citation. The locator
// after a key's first comma is split into label, locator and suffix with the
// processor's locale terms, so "Kap. 3" is a chapter in de-DE.
func parseCitation(p *citeproc.Processor, spec string) (citeproc.Citation, error) {
	var c citeproc.Citation
	for part := range strings.SplitSeq(spec, ";") {
		key, locator, _ := strings.Cut(part, ",")
		key = strings.TrimPrefix(strings.TrimSpace(key), "@")
		if key == "" {
			return c, fmt.Errorf("%w: empty key in --cite %q", ErrUsage, spec)
		}
		item := citeproc.CitationItem{Key: key}
		if strings.TrimSpace(locator) != "" {
			item.Label, item.Locator, item.Suffix = p.ParseLocator(locator)
		}
		c.Items = append(c.Items, item)
	}
	return c, nil
}
