// Package poc is a throwaway goldmark extension that renders Pandoc-style
// citations with citeproc. It exists to check citeproc's API from a
// goldmark extension's point of view (docs/hugo-citations.md §2, §4); it is
// not the published extension.
//
// Supported: [@key], [@a; @b], [see @key, p. 12, suffix], [-@key], @key
// and @key [p. 12]. Citations link to their bibliography entry
// (link-citations), and the bibliography is appended to the document.
package poc

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/front-matter/citeproc"
)

// Extension renders citations against one set of items and one style.
// Items and Style are shared and immutable, as Hugo would share them
// between pages; each document gets its own Processor.
type Extension struct {
	Items  *citeproc.Items
	Style  *citeproc.Style
	Locale string
	// Warn receives warnings such as unknown keys; nil drops them.
	Warn func(string)
}

// Extend implements goldmark.Extender.
func (e *Extension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		// Ahead of the link parser (priority 200), so "[@key]" is seen.
		parser.WithInlineParsers(util.Prioritized(&citationParser{}, 150)),
		parser.WithASTTransformers(util.Prioritized(&transformer{e}, 100)),
	)
	m.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(&nodeRenderer{}, 100)))
}

// Cite is one parsed cite.
type Cite struct {
	Key            string
	Prefix, Suffix string
	Locator, Label string
	SuppressAuthor bool
}

// KindCitation is the kind of Citation nodes.
var KindCitation = ast.NewNodeKind("Citation")

// Citation is a citation in the document.
type Citation struct {
	ast.BaseInline
	Cites     []Cite
	Narrative bool // @key: "Doe (2020)"
	// Set by the transformer.
	rendered []*citeproc.RenderedCitation
	unknown  []string
}

// Kind implements ast.Node.
func (n *Citation) Kind() ast.NodeKind { return KindCitation }

// Dump implements ast.Node.
func (n *Citation) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Cites": fmt.Sprint(n.Cites)}, nil)
}

// KindBibliography is the kind of the Bibliography node.
var KindBibliography = ast.NewNodeKind("Bibliography")

// Bibliography is the rendered bibliography, appended to the document.
type Bibliography struct {
	ast.BaseBlock
	bib *citeproc.Bibliography
}

// Kind implements ast.Node.
func (n *Bibliography) Kind() ast.NodeKind { return KindBibliography }

// Dump implements ast.Node.
func (n *Bibliography) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// keyRe matches a citation key: a letter, digit or "_", then word
// characters and internal punctuation (Pandoc's rule, simplified: trailing
// punctuation is not part of the key).
var keyRe = regexp.MustCompile(`^@([\p{L}\p{N}_](?:[\p{L}\p{N}_]|[:.#$%&\-+?<>~/][\p{L}\p{N}_])*)`)

// crossRef matches Quarto cross-reference prefixes, which are not
// citations.
var crossRef = regexp.MustCompile(`^(fig|tbl|sec|eq|lst|thm|lem|cor|prp|cnj|def|exm|exr)-`)

type citationParser struct{}

func (p *citationParser) Trigger() []byte { return []byte{'[', '@'} }

func (p *citationParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if len(line) == 0 {
		return nil
	}
	if line[0] == '@' {
		return p.narrative(block, line)
	}
	return p.bracketed(block, line)
}

// narrative parses "@key" and "@key [locator]".
func (p *citationParser) narrative(block text.Reader, line []byte) ast.Node {
	// "@" after a word character is an email address, not a citation.
	if prev := block.PrecendingCharacter(); prev != ' ' && prev != '\n' && prev != '(' && prev != '\t' {
		return nil
	}
	m := keyRe.FindSubmatch(line)
	if m == nil || crossRef.Match(m[1]) {
		return nil
	}
	n := &Citation{Narrative: true, Cites: []Cite{{Key: string(m[1])}}}
	advance := len(m[0])
	// "@key [p. 33]": a locator in brackets right after the key.
	rest := line[advance:]
	if len(rest) > 1 && rest[0] == ' ' && rest[1] == '[' && !strings.Contains(string(rest[1:]), "@") {
		if end := strings.IndexByte(string(rest), ']'); end > 0 {
			c := &n.Cites[0]
			c.Locator, c.Label, c.Suffix = parseLocator(string(rest[2:end]))
			advance += end + 1
		}
	}
	block.Advance(advance)
	return n
}

// bracketed parses "[...@key...; ...]".
func (p *citationParser) bracketed(block text.Reader, line []byte) ast.Node {
	end := strings.IndexByte(string(line), ']')
	if end < 0 || !strings.Contains(string(line[:end]), "@") {
		return nil
	}
	// "[@key](url)" and "[@key][ref]" are links.
	if end+1 < len(line) && (line[end+1] == '(' || line[end+1] == '[') {
		return nil
	}
	var cites []Cite
	for part := range strings.SplitSeq(string(line[1:end]), ";") {
		c, ok := parseCite(part)
		if !ok {
			return nil // not a citation: leave it to the other parsers
		}
		cites = append(cites, c)
	}
	block.Advance(end + 1)
	return &Citation{Cites: cites}
}

// parseCite parses "see -@key, p. 12, suffix".
func parseCite(s string) (Cite, bool) {
	at := strings.IndexByte(s, '@')
	if at < 0 {
		return Cite{}, false
	}
	var c Cite
	prefix := s[:at]
	if strings.HasSuffix(prefix, "-") {
		c.SuppressAuthor = true
		prefix = prefix[:len(prefix)-1]
	}
	c.Prefix = strings.TrimLeft(prefix, " ")
	m := keyRe.FindStringSubmatch(s[at:])
	if m == nil {
		return Cite{}, false
	}
	c.Key = m[1]
	rest := strings.TrimSpace(s[at+len(m[0]):])
	if after, ok := strings.CutPrefix(rest, ","); ok {
		c.Locator, c.Label, c.Suffix = parseLocator(strings.TrimSpace(after))
	} else if rest != "" {
		c.Suffix = " " + rest
	}
	return c, true
}

// locatorTerms maps English locator abbreviations to CSL locator labels.
// The real extension would read them from the locale's terms.
var locatorTerms = map[string]string{
	"p.": "page", "pp.": "page", "page": "page", "pages": "page",
	"chap.": "chapter", "chapter": "chapter", "sec.": "section", "§": "section",
	"fig.": "figure", "vol.": "volume", "para.": "paragraph", "n.": "note",
}

// parseLocator splits "p. 12, emphasis added" into the locator "12", the
// label "page" and the suffix ", emphasis added". A bare number is a page;
// anything else is a suffix.
func parseLocator(s string) (locator, label, suffix string) {
	head, tail, _ := strings.Cut(s, ",")
	head = strings.TrimSpace(head)
	if tail != "" {
		suffix = "," + tail
	}
	if word, num, ok := strings.Cut(head, " "); ok {
		if l, known := locatorTerms[strings.ToLower(word)]; known {
			return strings.TrimSpace(num), l, suffix
		}
	}
	if head != "" && strings.ContainsAny(head[:1], "0123456789") {
		return head, "page", suffix
	}
	return "", "", ", " + s
}

// transformer registers the document's citations with a new Processor,
// in document order, and appends the bibliography. Registration has to
// finish before anything is rendered, because disambiguation and
// numbering depend on every citation.
type transformer struct{ e *Extension }

func (t *transformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	p, err := citeproc.NewProcessor(t.e.Style, t.e.Items, citeproc.Options{Locale: t.e.Locale})
	if err != nil {
		t.warn(err.Error())
		return
	}
	found := false
	// The walk function never returns an error.
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		n, ok := node.(*Citation)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		found = true
		var items []citeproc.CitationItem
		for _, c := range n.Cites {
			if _, err := t.e.Items.Lookup(c.Key); err != nil {
				n.unknown = append(n.unknown, c.Key)
				t.warn(err.Error())
				continue
			}
			items = append(items, citeproc.CitationItem{
				Key: c.Key, Locator: c.Locator, Label: c.Label,
				Prefix: c.Prefix, Suffix: c.Suffix, SuppressAuthor: c.SuppressAuthor,
			})
		}
		if len(items) == 0 {
			return ast.WalkContinue, nil
		}
		if n.Narrative {
			// "Doe (2020)" is two citations: the author, then the rest.
			// citeproc has no composite mode, so this counts as two
			// citations for positions (see the spike report).
			author := items[0]
			author.AuthorOnly, author.Locator, author.Label, author.Suffix = true, "", "", ""
			rest := items[0]
			rest.SuppressAuthor = true
			a, err1 := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{author}})
			r, err2 := p.Cite(citeproc.Citation{Items: []citeproc.CitationItem{rest}})
			if err1 != nil || err2 != nil {
				t.warn(fmt.Sprint(err1, err2))
				return ast.WalkContinue, nil
			}
			n.rendered = []*citeproc.RenderedCitation{a, r}
			return ast.WalkContinue, nil
		}
		r, err := p.Cite(citeproc.Citation{Items: items})
		if err != nil {
			t.warn(err.Error())
			return ast.WalkContinue, nil
		}
		n.rendered = []*citeproc.RenderedCitation{r}
		return ast.WalkContinue, nil
	})
	if found {
		doc.AppendChild(doc, &Bibliography{bib: p.Bibliography()})
	}
}

func (t *transformer) warn(s string) {
	if t.e.Warn != nil {
		t.e.Warn(s)
	}
}

type nodeRenderer struct{}

func (r *nodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(KindCitation, r.citation)
	reg.Register(KindBibliography, r.bibliography)
}

// citation writes Pandoc's markup: <span class="citation" data-cites="…">,
// linked to the first cited entry.
func (r *nodeRenderer) citation(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*Citation)
	var keys []string
	for _, c := range n.Cites {
		keys = append(keys, c.Key)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<span class="citation" data-cites="%s">`, html.EscapeString(strings.Join(keys, " ")))
	for _, k := range n.unknown {
		fmt.Fprintf(&b, "<strong>%s?</strong>", html.EscapeString(k))
	}
	if len(n.rendered) > 0 {
		fmt.Fprintf(&b, `<a href="#ref-%s" role="doc-biblioref">`, html.EscapeString(firstKnown(n)))
		for i, rc := range n.rendered {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(rc.Format(citeproc.HTML))
		}
		b.WriteString("</a>")
	}
	b.WriteString("</span>")
	_, err := w.WriteString(b.String())
	return ast.WalkContinue, err
}

func firstKnown(n *Citation) string {
	for _, c := range n.Cites {
		known := true
		for _, u := range n.unknown {
			if u == c.Key {
				known = false
			}
		}
		if known {
			return c.Key
		}
	}
	return ""
}

// bibliography writes Pandoc's markup: <div id="refs" class="references
// csl-bib-body"> with one <div id="ref-key" class="csl-entry"> per entry.
func (r *nodeRenderer) bibliography(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	b := node.(*Bibliography).bib
	class := "references csl-bib-body"
	if b.Meta.HangingIndent {
		class += " hanging-indent"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<div id=\"refs\" class=\"%s\" role=\"list\">\n", class)
	for _, e := range b.Entries {
		fmt.Fprintf(&sb, "<div id=\"ref-%s\" class=\"csl-entry\" role=\"listitem\">%s</div>\n", html.EscapeString(e.Key), e.Format(citeproc.HTML))
	}
	sb.WriteString("</div>\n")
	if _, err := w.WriteString(sb.String()); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkSkipChildren, nil
}
