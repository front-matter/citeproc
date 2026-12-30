package citeproc_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/front-matter/citeproc"
)

func TestMergeItems(t *testing.T) {
	parse := func(s string) *citeproc.Items {
		t.Helper()
		items, err := citeproc.ParseItems(strings.NewReader(s))
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	a := parse(`[{"id":"x","type":"book","title":"A x"},{"id":"y","type":"book","title":"A y"},{"id":"y","type":"book"}]`)
	b := parse(`[{"id":"z","type":"book","title":"B z"},{"id":"x","type":"book","title":"B x"}]`)
	m := citeproc.MergeItems(a, nil, b)
	var got []string
	for it := range m.All() {
		got = append(got, it.Var("title"))
	}
	if want := []string{"A y", "B z", "B x"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if it, err := m.Lookup("x"); err != nil || it.Var("title") != "B x" {
		t.Errorf("x = %v, %v", it, err)
	}
	if len(m.Warnings()) != 1 { // the duplicate within a
		t.Errorf("warnings %v", m.Warnings())
	}
	if a.Len() != 2 || b.Len() != 2 {
		t.Error("a set was changed")
	}
	if citeproc.MergeItems().Len() != 0 {
		t.Error("no sets: not empty")
	}
}
