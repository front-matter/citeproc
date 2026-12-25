package value

import "strings"

// Format is a set of rich-text formatting flags.
type Format uint8

// The formats CSL-JSON strings can carry. NoCase protects text from
// text-case transforms; NoDecor protects it from the style's font
// formatting.
const (
	Italic Format = 1 << iota
	Bold
	SmallCaps
	Superscript
	Subscript
	NoCase
	NoDecor
)

// Span is a run of text with one set of formats.
type Span struct {
	Text   string
	Format Format
}

// richTags maps the opening tags CSL-JSON processors accept to their
// format and closing tag. The list follows citeproc-js; <sc> is Zotero's
// rich-text form of small caps.
var richTags = map[string]struct {
	format Format
	close  string
}{
	`<i>`:   {Italic, `</i>`},
	`<b>`:   {Bold, `</b>`},
	`<sup>`: {Superscript, `</sup>`},
	`<sub>`: {Subscript, `</sub>`},
	`<sc>`:  {SmallCaps, `</sc>`},
	`<span style="font-variant:small-caps;">`:  {SmallCaps, `</span>`},
	`<span style="font-variant: small-caps;">`: {SmallCaps, `</span>`},
	`<span class="nocase">`:                    {NoCase, `</span>`},
	`<span class="nodecor">`:                   {NoDecor, `</span>`},
}

// HasRichText reports whether s contains any markup ParseRichText
// recognises.
func HasRichText(s string) bool {
	if !strings.Contains(s, "<") {
		return false
	}
	for _, t := range tokenizeRich(s) {
		if t.tag {
			return true
		}
	}
	return false
}

// ParseRichText splits a CSL-JSON string into formatted spans. Tags are
// recognised only in matched pairs; an unmatched or unknown tag, or a bare
// "<", stays literal text. Nested tags combine their formats. Entities are
// not decoded, and text is not escaped: that is the output formatter's
// job.
func ParseRichText(s string) []Span {
	if !strings.Contains(s, "<") {
		if s == "" {
			return nil
		}
		return []Span{{Text: s}}
	}
	return spansOf(matchRich(s))
}

// RichNode is a node of a parsed rich-text string: text, or a tag with
// its format and children.
type RichNode struct {
	Text     string
	Format   Format // 0 for text
	Children []RichNode
}

// ParseRichTree parses a CSL-JSON string into a tree of tags and text, by
// the rules of ParseRichText. Unlike ParseRichText it keeps the nesting,
// so "<i>a <i>b</i></i>" has an italic tag inside another.
func ParseRichTree(s string) []RichNode {
	if !strings.Contains(s, "<") {
		if s == "" {
			return nil
		}
		return []RichNode{{Text: s}}
	}
	root := &RichNode{}
	stack := []*RichNode{root}
	for _, t := range matchRich(s) {
		top := stack[len(stack)-1]
		switch {
		case !t.tag || !t.matched:
			if n := len(top.Children); n > 0 && top.Children[n-1].Format == 0 {
				top.Children[n-1].Text += t.text
			} else {
				top.Children = append(top.Children, RichNode{Text: t.text})
			}
		case t.open:
			top.Children = append(top.Children, RichNode{Format: t.format})
			stack = append(stack, &top.Children[len(top.Children)-1])
		default:
			stack = stack[:len(stack)-1]
		}
	}
	return root.Children
}

// matchRich tokenizes s and matches opening and closing tags with a
// stack. Tags left unmatched are turned back into text.
func matchRich(s string) []richToken {
	toks := tokenizeRich(s)
	var stack []int
	for i := range toks {
		t := &toks[i]
		if !t.tag {
			continue
		}
		if t.open {
			stack = append(stack, i)
			continue
		}
		// Find the nearest open tag this one closes.
		j := len(stack) - 1
		for j >= 0 && toks[stack[j]].close != t.text {
			j--
		}
		if j < 0 {
			t.tag = false
			continue
		}
		// Tags opened after it are never closed: they become text.
		for _, k := range stack[j+1:] {
			toks[k].tag = false
		}
		toks[stack[j]].matched = true
		t.matched = true
		stack = stack[:j]
	}
	return toks
}

func spansOf(toks []richToken) []Span {
	var spans []Span
	var formats []Format // one per open matched tag
	current := func() Format {
		var f Format
		for _, x := range formats {
			f |= x
		}
		return f
	}
	emit := func(text string) {
		if text == "" {
			return
		}
		f := current()
		if n := len(spans); n > 0 && spans[n-1].Format == f {
			spans[n-1].Text += text
			return
		}
		spans = append(spans, Span{Text: text, Format: f})
	}
	for _, t := range toks {
		switch {
		case !t.tag || !t.matched:
			emit(t.text)
		case t.open:
			formats = append(formats, t.format)
		default:
			formats = formats[:len(formats)-1]
		}
	}
	return spans
}

// PlainText returns s without its rich-text markup.
func PlainText(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	var b strings.Builder
	for _, sp := range ParseRichText(s) {
		b.WriteString(sp.Text)
	}
	return b.String()
}

type richToken struct {
	text    string
	tag     bool // a recognised opening or closing tag
	open    bool
	matched bool
	format  Format
	close   string // for opening tags, the tag that closes them
}

func tokenizeRich(s string) []richToken {
	var toks []richToken
	text := 0
	for i := 0; i < len(s); {
		if s[i] != '<' {
			i++
			continue
		}
		end := strings.IndexByte(s[i:], '>')
		if end < 0 {
			break
		}
		tag := s[i : i+end+1]
		open, isOpen := richTags[tag]
		isClose := tag == `</i>` || tag == `</b>` || tag == `</sup>` ||
			tag == `</sub>` || tag == `</sc>` || tag == `</span>`
		if !isOpen && !isClose {
			i++
			continue
		}
		if text < i {
			toks = append(toks, richToken{text: s[text:i]})
		}
		tok := richToken{text: tag, tag: true, open: isOpen}
		if isOpen {
			tok.format, tok.close = open.format, open.close
		}
		toks = append(toks, tok)
		i += end + 1
		text = i
	}
	if text < len(s) {
		toks = append(toks, richToken{text: s[text:]})
	}
	return toks
}
