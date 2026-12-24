package citeproc

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func parseItemsString(t *testing.T, s string) *Items {
	t.Helper()
	items, err := ParseItems(strings.NewReader(s))
	if err != nil {
		t.Fatalf("ParseItems: %v", err)
	}
	return items
}

func parseItemsFile(t *testing.T, path string) *Items {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }() // read-only; a close error can't lose data
	items, err := ParseItems(f)
	if err != nil {
		t.Fatalf("ParseItems(%s): %v", path, err)
	}
	return items
}

func mustLookup(t *testing.T, items *Items, key string) *Item {
	t.Helper()
	it, err := items.Lookup(key)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func TestParseItemsExamples(t *testing.T) {
	items := parseItemsFile(t, filepath.Join("examples", "examples.json"))
	if items.Len() != 5 {
		t.Fatalf("Len() = %d, want 5", items.Len())
	}
	if w := items.Warnings(); len(w) != 0 {
		t.Errorf("Warnings() = %v, want none", w)
	}
	tests := []struct {
		key  string
		date Date
	}{
		{"ITEM-1", Date{Start: DatePart{Year: 1987, Month: 8, Day: 3}, End: DatePart{Year: 2003, Month: 10, Day: 23}, Range: true}},
		{"ITEM-2", Date{Start: DatePart{Year: 2006}}},
		{"ITEM-3", Date{Start: DatePart{Year: 1965, Month: 6, Day: 1}}}, // date-parts given as strings
	}
	for _, tt := range tests {
		it := mustLookup(t, items, tt.key)
		if got, ok := it.Date("issued"); !ok || got != tt.date {
			t.Errorf("%s issued = %+v, %v; want %+v", tt.key, got, ok, tt.date)
		}
	}
	it := mustLookup(t, items, "ITEM-2")
	if got := it.Var("page-first"); got != "1" {
		t.Errorf("ITEM-2 page-first = %q, want %q", got, "1")
	}
	it = mustLookup(t, items, "ITEM-5")
	want := []Name{{Family: "D'Arcus", Given: "Bruce", ParseNames: true}}
	if got := it.Names("author"); !reflect.DeepEqual(got, want) {
		t.Errorf("ITEM-5 author = %+v, want %+v", got, want)
	}
}

func TestParseItemsTolerant(t *testing.T) {
	items := parseItemsString(t, `{"items": [
		{"id": 7, "type": "book", "volume": 3, "edition": "2", "number-of-pages": 300.0,
		 "issued": "2001-02", "accessed": {"raw": "June 2001"},
		 "submitted": {"date-parts": [["2000", "", ""]], "season": "2", "circa": "true"},
		 "event-date": {"literal": "forthcoming"},
		 "author": ["Plato", {"family": "", "given": ""}, {"family": "King", "given": "Martin Luther, Jr."}],
		 "editor": [{"family": "van Gogh", "given": "Vincent", "parse-names": false}],
		 "custom": {"x": 1}, "categories": ["a", "b"], "page": "12\\-15"}
	]}`)
	it := mustLookup(t, items, "7")
	vars := map[string]string{
		"volume": "3", "edition": "2", "number-of-pages": "300.0", "page-first": `12\-15`,
	}
	for k, want := range vars {
		if got := it.Var(k); got != want {
			t.Errorf("Var(%q) = %q, want %q", k, got, want)
		}
	}
	if it.Has("custom") || it.Has("categories") {
		t.Error("non-scalar non-CSL fields should be ignored")
	}
	dates := map[string]Date{
		"issued":     {Start: DatePart{Year: 2001, Month: 2, Day: 0}},
		"accessed":   {Literal: "June 2001"},
		"submitted":  {Start: DatePart{Year: 2000}, Season: 2, Circa: true},
		"event-date": {Literal: "forthcoming"},
	}
	for k, want := range dates {
		if got, ok := it.Date(k); !ok || got != want {
			t.Errorf("Date(%q) = %+v, %v; want %+v", k, got, ok, want)
		}
	}
	wantAuthors := []Name{
		{Literal: "Plato"},
		{Family: "King", Given: "Martin Luther", Suffix: "Jr.", ParseNames: true},
	}
	if got := it.Names("author"); !reflect.DeepEqual(got, wantAuthors) {
		t.Errorf("author = %+v, want %+v", got, wantAuthors)
	}
	wantEditors := []Name{{Family: "van Gogh", Given: "Vincent"}}
	if got := it.Names("editor"); !reflect.DeepEqual(got, wantEditors) {
		t.Errorf("editor = %+v, want %+v", got, wantEditors)
	}
}

// Adapted from hayagriva types/mod.rs test_issue_227: a page given as a
// JSON number.
func TestNumericPage(t *testing.T) {
	it := mustLookup(t, parseItemsString(t, `[{"id": "a", "type": "book", "page": 100}]`), "a")
	if it.Var("page") != "100" || it.Var("page-first") != "100" {
		t.Errorf("page = %q, page-first = %q, want 100", it.Var("page"), it.Var("page-first"))
	}
}

func TestParseItemsErrors(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"not JSON", `nope`, "decoding items: line 1:"},
		{"empty", ``, "decoding items: unexpected EOF"},
		{"syntax error with line", "[\n{\"id\": \"a\",\n \"type\" \"book\"}]", "decoding items: line 3:"},
		{"truncated", `[{"id": "a", "type": "book"}`, "decoding items: line 1: jsontext: unexpected EOF"},
		{"trailing data", `[] []`, "unexpected data after the items"},
		{"not an array", `{"foo": 1}`, `expected an array`},
		{"a string", `"items"`, `expected an array`},
		{"item not an object", `[1]`, "line 1: item 0: not a JSON object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseItems(strings.NewReader(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ParseItems(%s) error = %v, want it to contain %q", tt.in, err, tt.want)
			}
		})
	}
}

func TestParseItemsWarnings(t *testing.T) {
	items := parseItemsString(t, `[
		{"id": "a", "type": "billet", "issued": {"date-parts": [[2000, 17]]}},
		{"id": "b", "type": "book", "issued": {"date-parts": [["x"]]}, "author": 5,
		 "title": "First", "title": "Second"},
		{"id": "a", "type": "book"},
		{"type": "book", "accessed": [[2000]],
		 "id": "c"},
		{"type": "book", "title": "No id"},
		{"id": "d"}
	]`)
	var got []string
	for _, w := range items.Warnings() {
		got = append(got, w.Error())
	}
	want := []string{
		`line 2: item 0 ("a"): issued: invalid date-parts [[2000, 17]]`,
		`line 2: item 0 ("a"): type: unknown item type "billet"`,
		`line 3: item 1 ("b"): issued: invalid number "x" in date-parts`,
		`line 4: item 1 ("b"): title: field appears more than once; the first is used`,
		`line 5: item 2 ("a"): duplicate key "a"; the first item with it is used`,
		// The id comes after the field, on a later line.
		`line 6: item 3 ("c"): accessed: expected a date object`,
		`line 8: item 4: missing id; the item is skipped`,
		`line 9: item 5 ("d"): type: missing type`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Warnings()\n got %q\nwant %q", got, want)
	}
	if items.Len() != 4 {
		t.Errorf("Len() = %d, want 4", items.Len())
	}
	if got := mustLookup(t, items, "d").Type(); got != "" {
		t.Errorf("Type() = %q, want empty", got)
	}
	if _, ok := mustLookup(t, items, "a").Date("issued"); ok {
		t.Error("an invalid date should not be set")
	}
	b := mustLookup(t, items, "b")
	if got := b.Var("title"); got != "First" {
		t.Errorf("title = %q, want the first value", got)
	}
	// "author": 5 is a scalar, so it becomes a literal name.
	if got := b.Names("author"); len(got) != 1 || got[0].Literal != "5" {
		t.Errorf("author = %+v", got)
	}
}

func TestParseItemsInput(t *testing.T) {
	tests := []struct {
		name string
		in   string
		keys []string
	}{
		{"wrapper with other members", `{"total": 2, "meta": {"a": [1]}, "items": [{"id": "a", "type": "book"}], "next": null}`, []string{"a"}},
		{"empty array", `[]`, nil},
		{"whitespace", "\n\t[ {\"id\": \"a\", \"type\": \"book\"} ]\n", []string{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := parseItemsString(t, tt.in)
			var keys []string
			for it := range items.All() {
				keys = append(keys, it.Key())
			}
			if !reflect.DeepEqual(keys, tt.keys) {
				t.Errorf("keys = %q, want %q", keys, tt.keys)
			}
		})
	}

	// A byte-order mark is ignored.
	mustLookup(t, parseItemsString(t, "\xef\xbb\xbf[{\"id\": \"a\", \"type\": \"book\"}]"), "a")

	// Invalid UTF-8 becomes U+FFFD instead of failing the input.
	items := parseItemsString(t, "[{\"id\": \"a\", \"type\": \"book\", \"title\": \"caf\xe9\"}]")
	if got := mustLookup(t, items, "a").Var("title"); got != "caf\uFFFD" {
		t.Errorf("title = %q, want %q", got, "caf\uFFFD")
	}
}

func TestLookup(t *testing.T) {
	items := parseItemsFile(t, filepath.Join("testdata", "items", "zotero-builtin.json"))
	if it := mustLookup(t, items, "doeOriginSpecies2020"); it.Key() != "doeOriginSpecies2020" {
		t.Errorf("Key() = %q", it.Key())
	}
	// Items without a citation key are found by id.
	mustLookup(t, items, "http://zotero.org/users/0/items/ABCD2345")

	_, err := items.Lookup("typo2020")
	if !errors.Is(err, ErrUnknownItem) {
		t.Fatalf("Lookup(typo2020) error = %v, want ErrUnknownItem", err)
	}
	for _, want := range []string{`"typo2020"`, "1 items have no citation key", "set Citation Key in Zotero"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should contain %q", err, want)
		}
	}

	// An item's id still finds it when its citation key differs.
	items = parseItemsString(t, `[{"id": "ITEM-1", "citation-key": "doe2020", "type": "book"}]`)
	if mustLookup(t, items, "ITEM-1") != mustLookup(t, items, "doe2020") {
		t.Error("id and citation-key should find the same item")
	}
	if _, err := items.Lookup("nope"); err == nil || strings.Contains(err.Error(), "Citation Key") {
		t.Errorf("no hint expected when every item has a key, got %v", err)
	}
}

func TestNoteFields(t *testing.T) {
	tests := []struct {
		name  string
		note  string
		check func(t *testing.T, it *Item)
	}{
		{
			"variables, dates and names",
			"original-date: 1859\nPMID: 123\nauthor: Smith || John\nauthor: Doe || Jane\neditor: ACME",
			func(t *testing.T, it *Item) {
				if d, _ := it.Date("original-date"); d.Start.Year != 1859 {
					t.Errorf("original-date = %+v", d)
				}
				if it.Var("PMID") != "123" {
					t.Errorf("PMID = %q", it.Var("PMID"))
				}
				want := []Name{{Family: "Smith", Given: "John", ParseNames: true}, {Family: "Doe", Given: "Jane", ParseNames: true}}
				if got := it.Names("author"); !reflect.DeepEqual(got, want) {
					t.Errorf("author = %+v", got)
				}
				if got := it.Names("editor"); len(got) != 1 || got[0].Literal != "ACME" {
					t.Errorf("editor = %+v", got)
				}
				if it.Has("note") {
					t.Errorf("note = %q, want it removed", it.Var("note"))
				}
			},
		},
		{
			"first line may be text, parsing stops at the next",
			"A comment\nissue: 4\nMore text\nvolume: 9",
			func(t *testing.T, it *Item) {
				if it.Var("issue") != "4" || it.Has("volume") {
					t.Errorf("issue = %q, volume = %q", it.Var("issue"), it.Var("volume"))
				}
				if got := it.Var("note"); got != "A comment\n\nMore text\nvolume: 9" {
					t.Errorf("note = %q", got)
				}
			},
		},
		{
			"existing variables win, dates are overridden",
			"title: Other\nissued: 1999",
			func(t *testing.T, it *Item) {
				if it.Var("title") != "Title" {
					t.Errorf("title = %q", it.Var("title"))
				}
				if d, _ := it.Date("issued"); d.Start.Year != 1999 {
					t.Errorf("issued = %+v", d)
				}
				if got := it.Var("note"); got != "title: Other" {
					t.Errorf("note = %q", got)
				}
			},
		},
		{
			"type",
			"type: report\ngenre: Working paper",
			func(t *testing.T, it *Item) {
				if it.Type() != "report" || it.Var("genre") != "Working paper" {
					t.Errorf("type = %q, genre = %q", it.Type(), it.Var("genre"))
				}
			},
		},
		{
			"invalid type stays in the note",
			"type: Billet",
			func(t *testing.T, it *Item) {
				if it.Type() != "book" || it.Var("note") != "type: Billet" {
					t.Errorf("type = %q, note = %q", it.Type(), it.Var("note"))
				}
			},
		},
		{
			"inline fields",
			"See {:volume: 5} and {:issue: 2}",
			func(t *testing.T, it *Item) {
				// Text before the first inline field on line 0 is allowed.
				if it.Var("volume") != "5" {
					t.Errorf("volume = %q", it.Var("volume"))
				}
			},
		},
		{
			"keys must be lower case or all upper case",
			"Citation Key: abc\nwebsiteType: blog",
			func(t *testing.T, it *Item) {
				if it.Has("Citation Key") || it.Has("websiteType") {
					t.Error("invalid keys must not become variables")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := parseItemsString(t, `[{"id": "a", "type": "book", "title": "Title",
				"issued": {"date-parts": [[2020]]}, "note": `+jsonString(tt.note)+`}]`)
			tt.check(t, mustLookup(t, items, "a"))
		})
	}
}

func jsonString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}

// snapshot returns every variable of an item, for comparing items decoded
// from different exports.
func snapshot(it *Item) map[string]any {
	m := map[string]any{"type": it.typ}
	for k, v := range it.vars {
		m["var:"+k] = v
	}
	for k, v := range it.names {
		m["names:"+k] = v
	}
	for k, v := range it.dates {
		m["date:"+k] = v
	}
	return m
}

// The day-3a exit criterion: Zotero's built-in export and a Better BibTeX
// export of the same library decode to the same items. The fixtures are
// synthetic but follow the shapes of real exports (docs/zotero-integration.md
// §4).
func TestZoteroBuiltinMatchesBBT(t *testing.T) {
	builtin := parseItemsFile(t, filepath.Join("testdata", "items", "zotero-builtin.json"))
	bbt := parseItemsFile(t, filepath.Join("testdata", "items", "zotero-bbt.json"))
	for _, items := range []*Items{builtin, bbt} {
		if w := items.Warnings(); len(w) != 0 {
			t.Errorf("Warnings() = %v", w)
		}
	}
	matched := 0
	for b := range bbt.All() {
		a, err := builtin.Lookup(b.Key())
		if err != nil {
			t.Errorf("%s: %v", b.Key(), err)
			continue
		}
		matched++
		if got, want := snapshot(a), snapshot(b); !reflect.DeepEqual(got, want) {
			t.Errorf("%s differs:\nbuilt-in %v\n     BBT %v", b.Key(), got, want)
		}
	}
	if matched != bbt.Len() || builtin.Len() != bbt.Len()+1 {
		t.Errorf("matched %d of %d BBT items; built-in has %d (BBT skips the attachment)", matched, bbt.Len(), builtin.Len())
	}
}

// TestZoteroExports compares real exports of one library. It is skipped
// unless both paths are given:
//
//	CITEPROC_ZOTERO_EXPORT=builtin.json CITEPROC_BBT_EXPORT=bbt.json \
//	go test -run TestZoteroExports -v
//
// Get the exports from a running Zotero with
// http://localhost:23119/api/users/0/items/top?format=csljson&limit=10000
// and, with Better BibTeX installed,
// http://localhost:23119/better-bibtex/export/library?/1/library.json.
//
// Differences that come from the exporters themselves are logged, not
// failed: BBT abbreviates journals, normalises languages, page dashes and
// ISBNs, writes access dates in UTC, and strips notes. Types and the dates
// lifted from notes must match.
func TestZoteroExports(t *testing.T) {
	builtinPath, bbtPath := os.Getenv("CITEPROC_ZOTERO_EXPORT"), os.Getenv("CITEPROC_BBT_EXPORT")
	if builtinPath == "" || bbtPath == "" {
		t.Skip("set CITEPROC_ZOTERO_EXPORT and CITEPROC_BBT_EXPORT to compare real exports")
	}
	builtin, bbt := parseItemsFile(t, builtinPath), parseItemsFile(t, bbtPath)
	logged := map[string]int{}
	matched := 0
	for a := range builtin.All() {
		b, err := bbt.Lookup(a.Key())
		if err != nil {
			continue // attachments and items without a key
		}
		matched++
		sa, sb := snapshot(a), snapshot(b)
		for _, k := range unionKeys(sa, sb) {
			if reflect.DeepEqual(sa[k], sb[k]) {
				continue
			}
			strict := k == "type" || (strings.HasPrefix(k, "date:") && k != "date:accessed")
			if strict {
				t.Errorf("%s: %s: built-in %v, BBT %v", a.Key(), k, sa[k], sb[k])
			} else {
				logged[k]++
			}
		}
	}
	t.Logf("built-in %d items, BBT %d, matched %d", builtin.Len(), bbt.Len(), matched)
	for _, k := range sortedKeys(logged) {
		t.Logf("exporter difference %-28s %d items", k, logged[k])
	}
}

func unionKeys(a, b map[string]any) []string {
	m := map[string]int{}
	for k := range a {
		m[k] = 0
	}
	for k := range b {
		m[k] = 0
	}
	return sortedKeys(m)
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func FuzzParseItems(f *testing.F) {
	for _, p := range []string{
		filepath.Join("examples", "examples.json"),
		filepath.Join("testdata", "items", "zotero-builtin.json"),
		filepath.Join("testdata", "items", "zotero-bbt.json"),
	} {
		data, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`[{"id":1,"type":"book","note":"{:author: a || b}\nissued: 2020-21/"}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		items, err := ParseItems(strings.NewReader(string(data)))
		if err != nil {
			return
		}
		for it := range items.All() {
			if _, err := items.Lookup(it.Key()); err != nil {
				t.Fatalf("Lookup(%q) of a parsed item: %v", it.Key(), err)
			}
		}
	})
}

// BenchmarkParseItems decodes 2,000 items built from the Zotero fixture,
// about the size of a personal library.
func BenchmarkParseItems(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("testdata", "items", "zotero-builtin.json"))
	if err != nil {
		b.Fatal(err)
	}
	one := strings.TrimSpace(string(data))
	one = strings.TrimSuffix(strings.TrimPrefix(one, "["), "]")
	var sb strings.Builder
	sb.WriteString("[")
	for i := range 2000 / 3 {
		if i > 0 {
			sb.WriteString(",")
		}
		// Make ids and keys unique per copy.
		r := strings.NewReplacer(`"id": "`, `"id": "`+strconv.Itoa(i)+`-`,
			`"citation-key": "`, `"citation-key": "`+strconv.Itoa(i)+`-`)
		sb.WriteString(r.Replace(one))
	}
	sb.WriteString("]")
	input := []byte(sb.String())
	b.SetBytes(int64(len(input)))
	b.ReportAllocs()
	for b.Loop() {
		items, err := ParseItems(bytes.NewReader(input))
		if err != nil {
			b.Fatal(err)
		}
		if items.Len() != 2000/3*3 {
			b.Fatalf("Len() = %d", items.Len())
		}
	}
}
