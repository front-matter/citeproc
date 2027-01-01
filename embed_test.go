package citeproc

import (
	"io/fs"
	"testing"
)

func TestEmbeddedFiles(t *testing.T) {
	tests := []struct {
		name  string
		fsys  fs.FS
		files []string
	}{
		{"Styles", Styles(), []string{"apa.csl", "chicago-author-date.csl", "chicago-notes-bibliography.csl", "harvard-cite-them-right.csl", "ieee.csl", "modern-language-association.csl", "nlm-citation-sequence.csl", "vancouver.csl", "vancouver-nlm.csl"}},
		{"Locales", Locales(), []string{"locales-en-US.xml", "locales-de-DE.xml", "locales-es-ES.xml", "locales-en-GB.xml", "locales-fr-FR.xml"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range tt.files {
				data, err := fs.ReadFile(tt.fsys, name)
				if err != nil {
					t.Errorf("ReadFile(%q): %v", name, err)
					continue
				}
				if len(data) == 0 {
					t.Errorf("ReadFile(%q): empty file", name)
				}
			}
		})
	}
}
