package csl

// LocatorAbbrevs are the abbreviations, without their period, that
// citeproc-js recognises as labels in locators and number variables
// (CSL.LOCATOR_LABELS_MAP, CSL.STATUTE_SUBDIV_STRINGS), with their
// locator terms.
var LocatorAbbrevs = map[string]string{
	"vrs": "verse", "sv": "sub-verbo", "subpara": "subparagraph", "op": "opus",
	"subch": "subchapter", "add": "addendum", "amend": "amendment", "annot": "annotation",
	"app": "appendix", "art": "article-locator", "bibliog": "bibliography", "bk": "book",
	"ch": "chapter", "cl": "clause", "col": "column", "cmt": "comment", "dec": "decision",
	"dept": "department", "ex": "example", "fig": "figure", "fld": "field", "fol": "folio",
	"n": "note", "hypo": "hypothetical", "illus": "illustration", "intro": "introduction",
	"l": "line", "no": "issue", "p": "page", "pp": "page", "para": "paragraph", "pt": "part",
	"pmbl": "preamble", "princ": "principle", "pub": "publication", "r": "rule",
	"rn": "randnummer", "sched": "schedule", "sec": "section", "subdiv": "subdivision",
	"subsec": "subsection", "supp": "supplement", "tbl": "table", "tit": "title-locator",
	"vol": "volume",
}
