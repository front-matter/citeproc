package render

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// superscripts are the superscript characters citeproc-js writes as
// <sup>…</sup> in HTML output ("1ᵉʳ" becomes "1<sup>e</sup><sup>r</sup>").
// Each maps to its Unicode compatibility decomposition ("℠" to "SM"),
// except four modifier letters that have none.
var superscripts = func() map[rune]string {
	const chars = "℠™ª²³¹ºʰʱʲʳʴʵʶʷʸˠˡˢˣˤᴬᴭᴮᴰᴱᴲᴳᴴᴵᴶᴷᴸᴹᴺᴼᴽᴾᴿᵀᵁᵂᵃᵄᵅᵆᵇᵈᵉᵊᵋᵌᵍᵏᵐᵑᵒᵓᵔᵕᵖᵗᵘᵙᵚᵛᵜᵝᵞᵟᵠᵡ⁰ⁱ⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ⁿ㆒㆓㆔㆕㆖㆗㆘㆙㆚㆛㆜㆝㆞㆟"
	m := make(map[rune]string, len(chars)+4)
	for _, r := range chars {
		m[r] = norm.NFKD.String(string(r))
	}
	m['ˀ'], m['ˁ'], m['ۥ'], m['ۦ'] = "ʔ", "ʕ", "و", "ي"
	return m
}()

// writeSuperscripts writes s, which is already escaped, with superscript
// characters as <sup> elements.
func writeSuperscripts(b *strings.Builder, s string) {
	start := 0
	for i, r := range s {
		sup, ok := superscripts[r]
		if !ok {
			continue
		}
		b.WriteString(s[start:i])
		b.WriteString("<sup>" + sup + "</sup>")
		start = i + len(string(r))
	}
	b.WriteString(s[start:])
}
