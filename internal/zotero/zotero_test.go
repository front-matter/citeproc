package zotero

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeZotero serves a library of n items in pages, as the local API
// (wrapped false: a bare array) or zotero.org (wrapped true) does.
type fakeZotero struct {
	n           int
	wrapped     bool
	collections map[string]string // key → name
	collItems   map[string]int    // key → number of items
	apiKey      string            // required key, if set
	requests    []string
}

func (f *fakeZotero) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r.URL.RequestURI())
	if r.Header.Get("Zotero-API-Version") != "3" {
		http.Error(w, "missing API version", http.StatusBadRequest)
		return
	}
	if f.apiKey != "" && r.Header.Get("Zotero-API-Key") != f.apiKey {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/users/0")
	switch {
	case path == "/items/top":
		f.page(w, r, "items", f.n)
	case path == "/collections":
		var cols []string
		for k, name := range f.collections {
			cols = append(cols, fmt.Sprintf(`{"key": %q, "data": {"name": %q}}`, k, name))
		}
		fmt.Fprint(w, "["+strings.Join(cols, ",")+"]") //nolint:errcheck // test server; the client sees a short body
	case strings.HasPrefix(path, "/collections/"):
		rest := strings.TrimPrefix(path, "/collections/")
		key, sub, _ := strings.Cut(rest, "/")
		if _, ok := f.collections[key]; !ok {
			if sub != "" {
				// The local API answers an unknown collection's items with
				// the whole library.
				f.page(w, r, "items", f.n)
				return
			}
			http.Error(w, "Collection not found", http.StatusNotFound)
			return
		}
		if sub == "" {
			fmt.Fprintf(w, `{"key": %q}`, key) //nolint:errcheck // test server; the client sees a short body
			return
		}
		f.page(w, r, key, f.collItems[key])
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeZotero) page(w http.ResponseWriter, r *http.Request, prefix string, n int) {
	q := r.URL.Query()
	if q.Get("format") != "csljson" || q.Get("sort") != "dateAdded" || q.Get("direction") != "asc" {
		http.Error(w, "unexpected query "+r.URL.RawQuery, http.StatusBadRequest)
		return
	}
	start, _ := strconv.Atoi(q.Get("start")) //nolint:errcheck // missing means 0
	limit, _ := strconv.Atoi(q.Get("limit")) //nolint:errcheck // missing means all
	if limit == 0 {
		limit = n
	}
	end := min(start+limit, n)
	var items []string
	for i := start; i < end; i++ {
		items = append(items, fmt.Sprintf(`{"id": "%s%d", "type": "book", "title": "T%d"}`, prefix, i, i))
	}
	w.Header().Set("Total-Results", strconv.Itoa(n))
	if end < n {
		q.Set("start", strconv.Itoa(end))
		next := "http://" + r.Host + r.URL.Path + "?" + q.Encode()
		w.Header().Set("Link", `<`+next+`>; rel="next", <https://www.zotero.org/users/1/items/top>; rel="alternate"`)
	}
	body := "[" + strings.Join(items, ",") + "]"
	if f.wrapped {
		body = `{"items": ` + body + `}`
	}
	fmt.Fprint(w, body) //nolint:errcheck // test server; the client sees a short body
}

func ids(t *testing.T, items []jsontext.Value) []string {
	t.Helper()
	var out []string
	for _, it := range items {
		var v struct {
			ID string `json:"id"`
		}
		if err := jsonUnmarshal(it, &v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v.ID)
	}
	return out
}

func TestExport(t *testing.T) {
	tests := []struct {
		name       string
		fake       *fakeZotero
		collection string
		apiKey     string
		wantN      int
		wantFirst  string
		wantLast   string
		wantPages  int
	}{
		{"local API, one page", &fakeZotero{n: 3}, "", "", 3, "items0", "items2", 1},
		{"local API, pages", &fakeZotero{n: 250}, "", "", 250, "items0", "items249", 3},
		{"wrapped, pages", &fakeZotero{n: 201, wrapped: true}, "", "", 201, "items0", "items200", 3},
		{"empty library", &fakeZotero{n: 0}, "", "", 0, "", "", 1},
		{"collection by key", &fakeZotero{n: 50, collections: map[string]string{"ABCD1234": "Site"}, collItems: map[string]int{"ABCD1234": 120}},
			"ABCD1234", "", 120, "ABCD12340", "ABCD1234119", 3},
		{"collection by name", &fakeZotero{n: 50, collections: map[string]string{"ABCD1234": "My site"}, collItems: map[string]int{"ABCD1234": 2}},
			"My site", "", 2, "ABCD12340", "ABCD12341", 3},
		{"API key", &fakeZotero{n: 2, wrapped: true, apiKey: "secret"}, "", "secret", 2, "items0", "items1", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.fake)
			defer srv.Close()
			c := &Client{HTTP: srv.Client(), Library: srv.URL + "/api/users/0", APIKey: tt.apiKey}
			items, err := c.Export(context.Background(), tt.collection)
			if err != nil {
				t.Fatal(err)
			}
			got := ids(t, items)
			if len(got) != tt.wantN {
				t.Fatalf("got %d items, want %d", len(got), tt.wantN)
			}
			if tt.wantN > 0 && (got[0] != tt.wantFirst || got[len(got)-1] != tt.wantLast) {
				t.Errorf("first, last = %s, %s; want %s, %s", got[0], got[len(got)-1], tt.wantFirst, tt.wantLast)
			}
			if len(tt.fake.requests) != tt.wantPages {
				t.Errorf("%d requests, want %d: %v", len(tt.fake.requests), tt.wantPages, tt.fake.requests)
			}
		})
	}
}

func TestDropFiles(t *testing.T) {
	const (
		cited   = `{"id": "doe2020", "citation-key": "doe2020"}`
		file    = `{"id": "http://zotero.org/users/1/items/AAAA1111", "type": "document"}`
		note    = `{"id": "1/BBBB2222", "type": "document"}`
		webpage = `{"id": "http://zotero.org/groups/1/items/CCCC3333", "type": "webpage"}`
		numeric = `{"id": 7, "type": "book"}`
	)
	types := map[string]string{"AAAA1111": "attachment", "BBBB2222": "note", "CCCC3333": "webpage"}
	tests := []struct {
		name         string
		items        []string
		status       int
		want         []string
		wantRequests int
		wantErr      bool
	}{
		{"files and notes", []string{cited, file, webpage, note, numeric}, 200, []string{cited, webpage, numeric}, 1, false},
		{"all have keys", []string{cited}, 200, []string{cited}, 0, false},
		{"none", nil, 200, nil, 0, false},
		{"not supported", []string{cited, file}, 404, []string{cited, file}, 1, false},
		{"forbidden", []string{file}, 403, nil, 1, true},
		{"more than one request", slices.Repeat([]string{file, webpage}, 30), 200, slices.Repeat([]string{webpage}, 30), 2, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if tt.status != http.StatusOK {
					http.Error(w, "error", tt.status)
					return
				}
				keys := strings.Split(r.URL.Query().Get("itemKey"), ",")
				if r.URL.Path != "/items" || len(keys) > 50 {
					http.Error(w, "unexpected request "+r.URL.RequestURI(), http.StatusTeapot)
					return
				}
				var out []string
				for _, k := range keys {
					out = append(out, fmt.Sprintf(`{"key": %q, "data": {"itemType": %q}}`, k, types[k]))
				}
				fmt.Fprint(w, "["+strings.Join(out, ",")+"]") //nolint:errcheck // test server; the client sees a short body
			}))
			defer srv.Close()
			var items []jsontext.Value
			for _, it := range tt.items {
				items = append(items, jsontext.Value(it))
			}
			c := &Client{HTTP: srv.Client(), Library: srv.URL}
			kept, err := c.DropFiles(context.Background(), items)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error: %v", err, tt.wantErr)
			}
			var got []string
			for _, it := range kept {
				got = append(got, string(it))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("kept %v, want %v", got, tt.want)
			}
			if requests != tt.wantRequests {
				t.Errorf("%d requests, want %d", requests, tt.wantRequests)
			}
		})
	}
}

func TestExportErrors(t *testing.T) {
	notEnabled := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Local API is not enabled", http.StatusForbidden)
	})
	notJSON := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<html>") //nolint:errcheck // test server; the client sees a short body
	})
	wrongShape := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data": []}`) //nolint:errcheck // test server; the client sees a short body
	})
	loop := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", `<http://`+r.Host+r.URL.RequestURI()+`>; rel="next"`)
		fmt.Fprint(w, `[]`) //nolint:errcheck // test server; the client sees a short body
	})
	tests := []struct {
		name       string
		handler    http.Handler
		collection string
		apiKey     string
		want       string
		notFound   bool
	}{
		{"local API off", notEnabled, "", "", "Allow other applications", false},
		{"wrong key", &fakeZotero{apiKey: "secret"}, "", "nope", "check the API key", false},
		{"not JSON", notJSON, "", "", "not JSON", false},
		{"not CSL-JSON", wrongShape, "", "", `want a CSL-JSON array`, false},
		{"paging loop", loop, "", "", "paging did not end", false},
		{"unknown collection", &fakeZotero{n: 5, collections: map[string]string{"ABCD1234": "Site"}}, "Nope", "", `collection "Nope"`, true},
		{"ambiguous collection", &fakeZotero{collections: map[string]string{"AAAA1111": "Site", "BBBB2222": "Site"}}, "Site", "", "2 collections are named", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			c := &Client{HTTP: srv.Client(), Library: srv.URL + "/api/users/0", APIKey: tt.apiKey}
			_, err := c.Export(context.Background(), tt.collection)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
			if errors.Is(err, ErrNotFound) != tt.notFound {
				t.Errorf("errors.Is(err, ErrNotFound) = %v, want %v", !tt.notFound, tt.notFound)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Errorf("error contains the API key: %v", err)
			}
		})
	}
}

func TestLibraryURL(t *testing.T) {
	for _, lib := range []string{"ftp://example.org/users/1", "://bad"} {
		c := &Client{Library: lib}
		if _, err := c.Export(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "library URL") {
			t.Errorf("%s: err = %v", lib, err)
		}
	}
}

func TestNextLink(t *testing.T) {
	tests := []struct {
		name  string
		links []string
		want  string
	}{
		{"none", nil, ""},
		{"next among others", []string{`<https://a/last>; rel="last", <https://a/next>; rel="next", <https://z/>; rel="alternate"`}, "https://a/next"},
		{"two headers", []string{`<https://a/first>; rel="first"`, `<https://a/n>; rel=next`}, "https://a/n"},
		{"several rels", []string{`<https://a/n>; rel="prev next"`}, "https://a/n"},
		{"no next", []string{`<https://a/last>; rel="last"`}, ""},
		{"malformed", []string{`https://a/n; rel="next"`}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextLink(tt.links); got != tt.want {
				t.Errorf("nextLink = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDecodeItems(t *testing.T) {
	tests := []struct {
		name, body string
		wantN      int
		wantErr    bool
	}{
		{"array", `[{"id": "a"}, {"id": "b"}]`, 2, false},
		{"wrapped", `{"items": [{"id": "a"}]}`, 1, false},
		{"BOM", "\xef\xbb\xbf[{\"id\": \"a\"}]", 1, false},
		{"empty", `[]`, 0, false},
		{"not an object", `[1]`, 0, true},
		{"no items key", `{"data": []}`, 0, true},
		{"scalar", `"x"`, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items, err := decodeItems([]byte(tt.body))
			if (err != nil) != tt.wantErr || len(items) != tt.wantN {
				t.Errorf("got %d items, err %v", len(items), err)
			}
		})
	}
}

func TestWrite(t *testing.T) {
	items, err := decodeItems([]byte(`[{"id":"a","author":[{"family":"Doe"}]},{"id":"b"}]`))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Write(&buf, items); err != nil {
		t.Fatal(err)
	}
	want := `[
  {
    "id": "a",
    "author": [
      {
        "family": "Doe"
      }
    ]
  },
  {
    "id": "b"
  }
]
`
	if buf.String() != want {
		t.Errorf("Write:\n%s\nwant:\n%s", buf.String(), want)
	}
	buf.Reset()
	if err := Write(&buf, nil); err != nil || buf.String() != "[\n]\n" {
		t.Errorf("Write(nil) = %q, %v", buf.String(), err)
	}
}

func TestRedact(t *testing.T) {
	if got := redact("https://api.zotero.org/users/1/items?key=secret&format=csljson"); strings.Contains(got, "secret") {
		t.Errorf("redact = %q", got)
	}
}

func jsonUnmarshal(v jsontext.Value, out any) error { return json.Unmarshal(v, out) }
