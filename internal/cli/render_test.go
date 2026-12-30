package cli

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/front-matter/citeproc"
)

const items = `[
 {"id": "doe2020", "type": "book", "title": "A book", "publisher": "Acme",
  "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}},
 {"id": "roe1999", "type": "article-journal", "title": "An article", "container-title": "Journal",
  "author": [{"family": "Roe", "given": "Rick"}], "issued": {"date-parts": [[1999]]}, "page": "1-9"}
]`

func TestRender(t *testing.T) {
	tests := []struct {
		name string
		opts RenderOptions
		want string
	}{
		{"bibliography of all items", RenderOptions{Style: "apa", Format: "text"},
			"Doe, J. (2020). A book. Acme.\nRoe, R. (1999). An article. Journal, 1–9.\n"},
		{"citations and cited items", RenderOptions{Style: "apa", Format: "text", Cites: []string{"doe2020, 12", "@doe2020; roe1999"}},
			"(Doe, 2020, p. 12)\n(Doe, 2020; Roe, 1999)\n\nDoe, J. (2020). A book. Acme.\nRoe, R. (1999). An article. Journal, 1–9.\n"},
		{"locator label and suffix", RenderOptions{Style: "apa", Format: "text", Cites: []string{"doe2020, chap. 3, emphasis added"}},
			"(Doe, 2020, Chapter 3, emphasis added)\n\nDoe, J. (2020). A book. Acme.\n"},
		{"locale locator label", RenderOptions{Style: "apa", Format: "text", Locale: "de-DE", Cites: []string{"doe2020, Kap. 3", "doe2020, S. 4"}},
			"(Doe, 2020, Kapitel 3)\n(Doe, 2020, S. 4)\n\nDoe, J. (2020). A book. Acme.\n"},
		{"only cited", RenderOptions{Style: "apa", Format: "text", Cites: []string{"roe1999"}},
			"(Roe, 1999)\n\nRoe, R. (1999). An article. Journal, 1–9.\n"},
		{"cited plus all", RenderOptions{Style: "apa", Format: "text", Cites: []string{"roe1999"}, All: true},
			"(Roe, 1999)\n\nDoe, J. (2020). A book. Acme.\nRoe, R. (1999). An article. Journal, 1–9.\n"},
		{"html", RenderOptions{Style: "apa", Format: "html", Cites: []string{"doe2020"}},
			"(Doe, 2020)\n\n<div class=\"csl-bib-body\"><div class=\"csl-entry\">Doe, J. (2020). <i>A book</i>. Acme.</div></div>\n"},
		{"markdown", RenderOptions{Style: "apa", Format: "markdown", Cites: []string{"doe2020"}},
			"(Doe, 2020)\n\n:::: {.csl-bib-body}\n::: {.csl-entry}\nDoe, J. (2020). *A book*. Acme.\n:::\n::::\n"},
		{"pandoc-html", RenderOptions{Style: "apa", Format: "pandoc-html", Cites: []string{"doe2020"}},
			"(Doe, 2020)\n\n<div class=\"csl-bib-body\"><div class=\"csl-entry\">Doe, J. (2020). <em>A book</em>. Acme.</div></div>\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errs bytes.Buffer
			if err := Render(&out, &errs, strings.NewReader(items), tt.opts); err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.want {
				t.Errorf("output:\n%s\nwant:\n%s", out.String(), tt.want)
			}
			if errs.Len() > 0 {
				t.Errorf("stderr: %s", errs.String())
			}
		})
	}
}

func TestRenderJSON(t *testing.T) {
	var out bytes.Buffer
	opts := RenderOptions{Style: "vancouver", Format: "text", JSON: true, Cites: []string{"roe1999"}}
	if err := Render(&out, &bytes.Buffer{}, strings.NewReader(items), opts); err != nil {
		t.Fatal(err)
	}
	var got Output
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v:\n%s", err, out.String())
	}
	if len(got.Citations) != 1 || got.Citations[0] != "(1)" {
		t.Errorf("citations = %q", got.Citations)
	}
	if got.Bibliography.SecondFieldAlign != "flush" || len(got.Bibliography.Entries) != 1 {
		t.Fatalf("bibliography = %+v", got.Bibliography)
	}
	if e := got.Bibliography.Entries[0]; e.Key != "roe1999" || e.Output != "1. Roe R. An article. Journal. 1999;1–9." {
		t.Errorf("entry = %+v", e)
	}
	if got.Warnings == nil {
		t.Error("warnings should be [] rather than null")
	}
}

func TestRenderStyleFile(t *testing.T) {
	data, err := fs.ReadFile(citeproc.Styles(), "apa.csl")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "my-style.csl")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Render(&out, &bytes.Buffer{}, strings.NewReader(items), RenderOptions{Style: path, Format: "text", Cites: []string{"doe2020"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "(Doe, 2020)\n") {
		t.Errorf("output = %q", out.String())
	}
}

func TestRenderUnknownKey(t *testing.T) {
	var out, errs bytes.Buffer
	opts := RenderOptions{Style: "apa", Format: "text", Cites: []string{"nope; roe1999"}}
	if err := Render(&out, &errs, strings.NewReader(items), opts); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "(Roe, 1999)\n") {
		t.Errorf("output = %q", out.String())
	}
	if want := `warning: citation "nope; roe1999": no item with key "nope"`; !strings.Contains(errs.String(), want) {
		t.Errorf("stderr = %q", errs.String())
	}
}

func TestRenderWarnings(t *testing.T) {
	var out, errs bytes.Buffer
	in := `[{"id": "a", "type": "book", "title": "T"}, {"title": "no id"}]`
	if err := Render(&out, &errs, strings.NewReader(in), RenderOptions{Style: "apa", Format: "text"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(errs.String(), "warning: items: ") {
		t.Errorf("stderr = %q", errs.String())
	}
}

func TestRenderErrors(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		opts  RenderOptions
		usage bool
	}{
		{"bad format", items, RenderOptions{Style: "apa", Format: "pdf"}, true},
		{"unknown style", items, RenderOptions{Style: "chicago"}, true},
		{"empty key", items, RenderOptions{Style: "apa", Cites: []string{"doe2020;"}}, true},
		{"missing style file", items, RenderOptions{Style: filepath.Join(t.TempDir(), "no.csl")}, false},
		{"invalid JSON", `{`, RenderOptions{Style: "apa"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Render(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(tt.in), tt.opts)
			if err == nil {
				t.Fatal("no error")
			}
			if errors.Is(err, ErrUsage) != tt.usage {
				t.Errorf("errors.Is(%v, ErrUsage) = %v, want %v", err, !tt.usage, tt.usage)
			}
		})
	}
}
