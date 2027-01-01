package citeproc

import (
	"errors"
	"io/fs"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/front-matter/citeproc/internal/csl"
	"github.com/front-matter/citeproc/internal/locale"
)

func TestLoadStyle(t *testing.T) {
	for _, name := range []string{"apa", "chicago-author-date", "chicago-notes-bibliography", "harvard-cite-them-right", "ieee", "modern-language-association", "nlm-citation-sequence", "vancouver", "vancouver-nlm"} {
		s, err := LoadStyle(Styles(), name)
		if err != nil {
			t.Fatalf("LoadStyle(%q): %v", name, err)
		}
		if s.Title() == "" || s.ID() == "" || len(s.Warnings()) != 0 {
			t.Errorf("%s: title %q, id %q, %d warnings", name, s.Title(), s.ID(), len(s.Warnings()))
		}
	}
	s, err := LoadStyle(Styles(), "apa.csl")
	if err != nil || s.Title() != "American Psychological Association 7th edition" {
		t.Errorf("LoadStyle(apa.csl) = %v, %v", s, err)
	}
}

func TestStyleIsNote(t *testing.T) {
	for name, want := range map[string]bool{
		"apa": false, "chicago-notes-bibliography": true,
		"modern-language-association": false, "vancouver": false, "vancouver-nlm": false,
	} {
		s, err := LoadStyle(Styles(), name)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.IsNote(); got != want {
			t.Errorf("%s: IsNote() = %v, want %v", name, got, want)
		}
	}
}

func TestLoadStyleDependent(t *testing.T) {
	dependent := &fstest.MapFile{Data: []byte(`<style xmlns="http://purl.org/net/xbiblio/csl" version="1.0" default-locale="de-DE">
<info><title>Dependent</title><id>dep</id><link href="http://www.zotero.org/styles/parent" rel="independent-parent"/></info></style>`)}
	apa, err := fs.ReadFile(Styles(), "apa.csl")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		fsys      fs.FS
		dependent bool
	}{
		{"with its parent", fstest.MapFS{"dep.csl": dependent, "parent.csl": {Data: apa}}, false},
		{"without its parent", fstest.MapFS{"dep.csl": dependent}, true},
		{"parent is dependent", fstest.MapFS{"dep.csl": dependent, "parent.csl": dependent}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := LoadStyle(tt.fsys, "dep")
			if err != nil {
				t.Fatal(err)
			}
			if s.Title() != "Dependent" || s.ID() != "dep" || s.ast.DefaultLocale != "de-DE" {
				t.Errorf("title %q, id %q, locale %q", s.Title(), s.ID(), s.ast.DefaultLocale)
			}
			_, err = NewProcessor(s, nil, Options{})
			if got := errors.Is(err, ErrDependentStyle); got != tt.dependent || (!got && err != nil) {
				t.Errorf("NewProcessor: err = %v, want ErrDependentStyle: %v", err, tt.dependent)
			}
			if again, _ := LoadStyle(tt.fsys, "dep"); again != s {
				t.Error("the style is not cached")
			}
		})
	}
	s, err := LoadStyle(fstest.MapFS{"parent.csl": {Data: apa}}, "parent")
	if err != nil || s.Title() == "Dependent" {
		t.Errorf("the parent style changed: %v, %v", s, err)
	}
}

func TestLoadStyleUnknown(t *testing.T) {
	_, err := LoadStyle(Styles(), "nonexistent")
	if !errors.Is(err, ErrUnknownStyle) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want ErrUnknownStyle wrapping fs.ErrNotExist", err)
	}
}

func TestLoadStyleParseError(t *testing.T) {
	fsys := fstest.MapFS{"bad.csl": {Data: []byte(`<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
<citation><layout><text macro="missing"/></layout></citation></style>`)}}
	_, err := LoadStyle(fsys, "bad")
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Line != 2 || pe.Col != 19 {
		t.Fatalf("err = %v, want a *ParseError at 2:19", err)
	}
}

// The cache is keyed by content: the same bytes in a different (and
// non-comparable) file system give the same *Style, concurrently.
func TestLoadStyleCache(t *testing.T) {
	data, err := fs.ReadFile(Styles(), "apa.csl")
	if err != nil {
		t.Fatal(err)
	}
	want, err := LoadStyle(Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"copy.csl": {Data: data}}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := LoadStyle(fsys, "copy"); err != nil || got != want {
				t.Errorf("LoadStyle(copy) = %p, %v; want cached %p", got, err, want)
			}
		}()
	}
	wg.Wait()
	if fresh, _ := ParseStyle(data); fresh == want {
		t.Error("ParseStyle returned the cached value")
	}
}

func TestLocaleLoader(t *testing.T) {
	style, err := LoadStyle(Styles(), "apa")
	if err != nil {
		t.Fatal(err)
	}
	c, err := locale.New(style.ast, "en-US", localeLoader(Locales()))
	if err != nil {
		t.Fatal(err)
	}
	// APA's inline locale overrides the en-US file.
	if got, _ := c.Term("bc", csl.FormLong, false); got != " B.C.E." {
		t.Errorf("Term(bc) = %q", got)
	}
	if got, _ := c.Term("et-al", csl.FormLong, false); got != "et al." {
		t.Errorf("Term(et-al) = %q", got)
	}
}

func BenchmarkLoadStyle(b *testing.B) {
	data, err := fs.ReadFile(Styles(), "apa.csl")
	if err != nil {
		b.Fatal(err)
	}
	b.Run("apa/cold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := ParseStyle(data); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("apa/cached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := LoadStyle(Styles(), "apa"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkLoadLocale(b *testing.B) {
	data, err := fs.ReadFile(Locales(), "locales-en-US.xml")
	if err != nil {
		b.Fatal(err)
	}
	b.Run("en-US/cold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := csl.ParseLocale(data); err != nil {
				b.Fatal(err)
			}
		}
	})
	load := localeLoader(Locales())
	b.Run("en-US/cached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := load("en-US"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
