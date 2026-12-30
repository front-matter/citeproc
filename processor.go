package citeproc

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"github.com/front-matter/citeproc/internal/locale"
	"github.com/front-matter/citeproc/internal/render"
	"github.com/front-matter/citeproc/internal/trace"
)

// Format is an output format.
type Format int

// The output formats. HTML matches citeproc-js's HTML output; Text has no
// formatting. Markdown is Pandoc Markdown, as Pandoc's citeproc writes it:
// *italic*, **bold**, ^superscript^, ~subscript~, [small
// caps]{.smallcaps}, and links as [text](url) or <url>, with text escaped
// so that it reads back as text. PandocHTML is HTML as Pandoc writes it:
// <em>, <strong>, <span class="smallcaps">, <u>, no flip-flop, and
// &amp; for "&".
const (
	HTML Format = iota
	Text
	Markdown
	PandocHTML
)

// ErrDependentStyle is returned by NewProcessor for a dependent style,
// which only names its parent: load the parent style instead.
var ErrDependentStyle = errors.New("citeproc: dependent style")

// Options configure a Processor.
type Options struct {
	// Locale is the output locale, e.g. "en-US". Empty means the style's
	// default-locale, else "en-US".
	Locale string
	// Locales holds the locale files ("locales-<tag>.xml"); nil means the
	// embedded Locales().
	Locales fs.FS
	// CiteLink, if set, links each cite in HTML output to the href it
	// returns for the item's key ("" for no link), as Pandoc's
	// link-citations does: func(key string) string { return "#ref-" + key }.
	// Each cite of a multi-cite citation gets its own link.
	CiteLink func(key string) string
	// LinkURLs makes URLs, DOIs, PMIDs and PMCIDs links in HTML output, as
	// Pandoc's link-bibliography does. A DOI after a "https://doi.org/"
	// prefix links with the prefix. citeproc-js, and so the default,
	// renders them as text.
	LinkURLs bool
	// MarkMissing renders a cite whose key is unknown in the citation, as
	// Pandoc does: its key in bold with a question mark, between its
	// prefix and suffix ("(Doe, 2020; <b>nope?</b>)"). It comes last in a
	// style that sorts its citations, and keeps its place otherwise. By
	// default an unknown cite is left out. Either way it is listed in
	// RenderedCitation.Missing.
	MarkMissing bool
	// PandocCites follows Pandoc's citeproc in three places where it differs
	// from citeproc-js. A cite with a prefix or suffix keeps its place in
	// the citation, and only the cites between such cites are sorted
	// ("(see Roe, 1999; Doe, 2020)"). And a narrative citation in a style
	// whose citations have no names, such as a numeric one, has no author,
	// "(1)", not "Doe (1)". And a cite that renders nothing, like the rest
	// of a narrative MLA citation, is left out: "Doe", without
	// citeproc-js's "[CSL STYLE ERROR: …]".
	PandocCites bool
}

// CitationItem is one item cited in a citation.
type CitationItem struct {
	// Key is the item's citation key (or id, see Items.Lookup).
	Key string
	// Locator and Label point into the item: Locator "12", Label "page".
	// Label is a CSL locator term; empty means "page".
	Locator, Label string
	// Prefix and Suffix are text around the cite ("see ", ", emphasis
	// added").
	Prefix, Suffix string
	// SuppressAuthor leaves out the author (narrative citations,
	// "Doe (2000)" written as "Doe" plus a cite); AuthorOnly renders only
	// the author. A citation whose cites are all AuthorOnly has no layout
	// prefix or suffix ("Doe", not "(Doe)"), as in Pandoc.
	SuppressAuthor, AuthorOnly bool
	// Position, if not PositionAuto, overrides the position computed from
	// the order of citations, and NearNote, if not nil, overrides
	// near-note. They are for callers that track positions themselves,
	// as citeproc-js's citationItems "position" and "near-note" allow.
	Position Position
	NearNote *bool
}

// Position is a cite's position in the document, as CSL's position
// condition tests it.
type Position int

// The positions. PositionAuto means the Processor computes it.
const (
	PositionAuto Position = iota
	PositionFirst
	PositionSubsequent
	PositionIbid
	PositionIbidWithLocator
)

// Citation is one citation: one or more cited items.
type Citation struct {
	Items []CitationItem
	// Narrative makes an in-text citation: the first item's author in
	// running text, then the rest of the citation without it, "Doe (2020,
	// p. 33)" (Pandoc's "@doe2020 [p. 33]"). It counts as one citation
	// for positions, unlike separate AuthorOnly and SuppressAuthor
	// citations.
	Narrative bool
	// NoteNumber is the footnote holding the citation, for note styles;
	// 0 for in-text citations.
	NoteNumber int
}

// Processor renders the citations and the bibliography of one document.
// Register citations in document order with Cite; results are computed
// when first read, because disambiguation and numbering depend on all
// citations. A Processor is not safe for concurrent use; use one per
// document.
type Processor struct {
	style  *Style
	items  *Items
	eng    *render.Engine
	inputs []render.CitationInput
	nocite []*Item
	all    bool
	result *render.Result
	// markMissing is Options.MarkMissing.
	markMissing bool

	labelsOnce sync.Once
	labels     []labelForm // locator term forms, for ParseLocator
}

// NewProcessor returns a processor for a style and a set of items. Only
// the items cited (or added with Nocite) appear in the bibliography.
func NewProcessor(style *Style, items *Items, opts Options) (*Processor, error) {
	if style.ast.Citation == nil {
		return nil, fmt.Errorf("%w: load its parent %q", ErrDependentStyle, style.ast.IndependentParent())
	}
	fsys := opts.Locales
	if fsys == nil {
		fsys = locales
	}
	chain, err := locale.New(style.ast, opts.Locale, localeLoader(fsys))
	if err != nil {
		return nil, fmt.Errorf("citeproc: %w", err)
	}
	eng := &render.Engine{Style: style.ast, Locale: chain, LinkURLs: opts.LinkURLs, PandocCites: opts.PandocCites}
	if link := opts.CiteLink; link != nil {
		eng.CiteLink = func(it render.Item) string { return link(it.(*Item).Key()) }
	}
	return &Processor{style: style, items: items, eng: eng, markMissing: opts.MarkMissing}, nil
}

// RenderedCitation is the result of a citation registered with Cite.
type RenderedCitation struct {
	// Missing lists the keys of the citation's items that are not in the
	// Items set, in citation order. Unless Options.MarkMissing is set,
	// they are left out of the output.
	Missing []string

	p     *Processor
	index int
}

// Cite registers a citation. Its output is available from the returned
// value once all citations are registered. Items whose keys are unknown
// are listed in RenderedCitation.Missing and left out, unless
// Options.MarkMissing is set; if none is known, the citation then renders
// as "".
func (p *Processor) Cite(c Citation) (*RenderedCitation, error) {
	in := render.CitationInput{NoteNumber: c.NoteNumber, Narrative: c.Narrative}
	var missing []string
	for _, ci := range c.Items {
		it, err := p.items.Lookup(ci.Key)
		if errors.Is(err, ErrUnknownItem) {
			missing = append(missing, ci.Key)
			if p.markMissing {
				in.Missing = append(in.Missing, render.MissingCite{
					Key: ci.Key, Prefix: ci.Prefix, Suffix: ci.Suffix, Index: len(in.Cites),
				})
				if len(in.Cites) == 0 {
					// Without its author, a narrative citation is an
					// ordinary one, as in Pandoc: "(<b>nope?</b>)".
					in.Narrative = false
				}
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		label, locator := labelInLocator(it.Type(), ci.Label, ci.Locator)
		rc := render.Cite{
			Item: it, Locator: locator, Label: label,
			Prefix: ci.Prefix, Suffix: ci.Suffix,
			SuppressAuthor: ci.SuppressAuthor, AuthorOnly: ci.AuthorOnly,
			FixNearNote: ci.NearNote,
		}
		if ci.Position != PositionAuto {
			pos := map[Position]render.Position{
				PositionFirst: render.First, PositionSubsequent: render.Subsequent,
				PositionIbid: render.Ibid, PositionIbidWithLocator: render.IbidWithLocator,
			}[ci.Position]
			rc.FixPosition = &pos
		}
		in.Cites = append(in.Cites, rc)
	}
	p.inputs = append(p.inputs, in)
	p.result = nil
	return &RenderedCitation{Missing: missing, p: p, index: len(p.inputs) - 1}, nil
}

// Nocite adds items to the bibliography without citing them. The key "*"
// adds all items.
func (p *Processor) Nocite(keys ...string) error {
	for _, k := range keys {
		if k == "*" {
			p.all = true
			continue
		}
		it, err := p.items.Lookup(k)
		if err != nil {
			return err
		}
		p.nocite = append(p.nocite, it)
	}
	p.result = nil
	return nil
}

func init() {
	trace.Processor = func(v any) *render.Result {
		p := v.(*Processor)
		if !p.eng.Trace {
			p.eng.Trace = true
			p.result = nil
		}
		return p.finish()
	}
}

func (p *Processor) finish() *render.Result {
	if p.result == nil {
		var nocite []render.Item
		for _, it := range p.nocite {
			nocite = append(nocite, it)
		}
		if p.all {
			for it := range p.items.All() {
				nocite = append(nocite, it)
			}
		}
		p.result = p.eng.Process(p.inputs, nocite)
	}
	return p.result
}

// Format returns the citation in format f.
func (c *RenderedCitation) Format(f Format) string {
	return formatNode(c.p.finish().Citations[c.index], f)
}

// NarrativeParts returns a narrative citation in two parts: the first
// cite's author ("Doe") and the rest of the citation without it ("(2020,
// p. 33)"), which Format joins with a space. A note style puts the author
// in the text and the rest in the footnote, as Pandoc does. rest is "" if
// nothing follows the author. For a citation that is not narrative,
// author is "" and rest is the whole citation.
func (c *RenderedCitation) NarrativeParts(f Format) (author, rest string) {
	res := c.p.finish()
	n := res.Narratives[c.index]
	if n == nil {
		return "", formatNode(res.Citations[c.index], f)
	}
	if n.Rest != nil {
		rest = formatNode(n.Rest, f)
	}
	return formatNode(n.Author, f), rest
}

func formatNode(n *render.Node, f Format) string {
	switch f {
	case Text:
		return render.Plain(n)
	case Markdown:
		return render.Markdown(n)
	case PandocHTML:
		return render.PandocHTML(n)
	}
	return render.HTML(n)
}

// Bibliography is a rendered bibliography.
type Bibliography struct {
	Meta    BibliographyMeta
	Entries []Entry
}

// BibliographyMeta holds the style's layout settings for the
// bibliography, for the caller's CSS.
type BibliographyMeta struct {
	HangingIndent bool
	// SecondFieldAlign is "flush", "margin" or "" (none).
	SecondFieldAlign string
	LineSpacing      int
	EntrySpacing     int
}

// Entry is one bibliography entry.
type Entry struct {
	// ID is the item's id; Key its citation key (its id if it has none).
	ID, Key     string
	first, rest *render.Node
}

// Bibliography returns the bibliography: the cited items, then those added
// with Nocite, sorted as the style says. It is empty if the style has no
// bibliography.
func (p *Processor) Bibliography() *Bibliography {
	res := p.finish()
	b := &Bibliography{}
	if bib := p.style.ast.Bibliography; bib != nil {
		b.Meta = BibliographyMeta{
			HangingIndent:    bib.HangingIndent,
			SecondFieldAlign: string(bib.SecondFieldAlign),
			LineSpacing:      bib.LineSpacing,
			EntrySpacing:     bib.EntrySpacing,
		}
	}
	for _, e := range res.Bibliography {
		it := e.Item.(*Item)
		b.Entries = append(b.Entries, Entry{ID: it.ID(), Key: it.Key(), first: e.First, rest: e.Rest})
	}
	return b
}

// Format returns the entry in format f. In HTML, an entry with a first
// field (second-field-align) is split into citeproc-js's
// csl-left-margin and csl-right-inline divs, and in Markdown into
// [first]{.csl-left-margin}[rest]{.csl-right-inline} spans, as Pandoc
// writes them.
func (e Entry) Format(f Format) string {
	if e.first == nil {
		return formatNode(e.rest, f)
	}
	switch f {
	case Text:
		return strings.TrimSpace(render.Plain(e.first) + " " + render.Plain(e.rest))
	case Markdown:
		// The space that Text puts between the parts, inside the first
		// one, as Pandoc writes it: "[1. ]{.csl-left-margin}".
		first := render.MarkdownInline(e.first)
		if !strings.HasSuffix(first, " ") {
			first += " "
		}
		return "[" + first + "]{.csl-left-margin}[" + render.MarkdownInline(e.rest) + "]{.csl-right-inline}"
	}
	first := formatNode(e.first, f)
	if f == PandocHTML && !strings.HasSuffix(first, " ") {
		first += " " // as Pandoc writes it: "1. "
	}
	return `<div class="csl-left-margin">` + first + `</div><div class="csl-right-inline">` + formatNode(e.rest, f) + `</div>`
}

// Format returns the whole bibliography in format f: in HTML, citeproc-js's
// csl-bib-body and csl-entry divs; in Text, one entry per line; in
// Markdown, Pandoc's fenced divs with the same classes.
func (b *Bibliography) Format(f Format) string {
	var s strings.Builder
	if f == Text {
		for i, e := range b.Entries {
			if i > 0 {
				s.WriteByte('\n')
			}
			s.WriteString(e.Format(Text))
		}
		return s.String()
	}
	if f == Markdown {
		// Fenced divs, as Pandoc writes the bibliography.
		s.WriteString(":::: {.csl-bib-body}\n")
		for i, e := range b.Entries {
			if i > 0 {
				s.WriteByte('\n')
			}
			s.WriteString("::: {.csl-entry}\n" + e.Format(Markdown) + "\n:::\n")
		}
		s.WriteString("::::")
		return s.String()
	}
	s.WriteString(`<div class="csl-bib-body">`)
	for _, e := range b.Entries {
		s.WriteString(`<div class="csl-entry">` + e.Format(f) + `</div>`)
	}
	s.WriteString(`</div>`)
	return s.String()
}
