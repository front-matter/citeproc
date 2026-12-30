package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/front-matter/citeproc/internal/zotero"
)

// zoteroServer serves body as the library's items, checking the API key
// if want is set.
func zoteroServer(t *testing.T, body, wantKey string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wantKey != "" && r.Header.Get("Zotero-API-Key") != wantKey {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/users/1/items/top" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body) //nolint:errcheck // test server; the client sees a short body
	}))
	t.Cleanup(srv.Close)
	return srv
}

const zoteroItems = `{"items": [
 {"id": "doe2020", "type": "book", "title": "A book", "author": [{"family": "Doe", "given": "Jane"}], "issued": {"date-parts": [[2020]]}},
 {"id": "http://zotero.org/users/1/items/ABCD1234", "type": "webpage", "title": "No key"}
]}`

func TestZoteroExport(t *testing.T) {
	srv := zoteroServer(t, zoteroItems, "")
	out := filepath.Join(t.TempDir(), "bibliography.json")
	var stdout, stderr bytes.Buffer
	err := ZoteroExport(context.Background(), &stdout, &stderr, ZoteroExportOptions{URL: srv.URL + "/users/1", Out: out})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "[\n  {\n    \"id\": \"doe2020\",") {
		t.Errorf("file starts %q", data[:min(len(data), 40)])
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing with -o", stdout.String())
	}
	for _, want := range []string{"wrote 2 items to " + out, "1 items have no citation key", "ABCD1234"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}
	}

	// The written file renders.
	var rendered bytes.Buffer
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // read-only file
	if err := Render(&rendered, &bytes.Buffer{}, f, RenderOptions{Style: "apa", Format: "text", Cites: []string{"doe2020"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rendered.String(), "(Doe, 2020)\n") {
		t.Errorf("render = %q", rendered.String())
	}
}

func TestZoteroExportLeavesOutFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") == "json" {
			fmt.Fprint(w, `[{"key": "ABCD1234", "data": {"itemType": "attachment"}}]`) //nolint:errcheck // test server; the client sees a short body
			return
		}
		fmt.Fprint(w, zoteroItems) //nolint:errcheck // as above
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if err := ZoteroExport(context.Background(), &stdout, &stderr, ZoteroExportOptions{URL: srv.URL + "/users/1"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout.String(), "ABCD1234") || !strings.Contains(stdout.String(), "doe2020") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if want := "wrote 1 items to stdout\nleft out 1 files or notes without a parent item\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestZoteroExportStdout(t *testing.T) {
	srv := zoteroServer(t, `[{"id": "a", "type": "book"}]`, "")
	var stdout, stderr bytes.Buffer
	if err := ZoteroExport(context.Background(), &stdout, &stderr, ZoteroExportOptions{URL: srv.URL + "/users/1", Out: "-"}); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), "[\n  {\n    \"id\": \"a\",\n    \"type\": \"book\"\n  }\n]\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if !strings.Contains(stderr.String(), "wrote 1 items to stdout") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestZoteroExportAPIKey(t *testing.T) {
	srv := zoteroServer(t, `[]`, "s3cret")
	lib := srv.URL + "/users/1"
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		env     string
		keyFile string
		wantErr string
		usage   bool
	}{
		{"key file", "", keyFile, "", false},
		{"environment", "s3cret", "", "", false},
		{"key file wins", "wrong", keyFile, "", false},
		{"wrong key", "wrong", "", "check the API key", false},
		{"missing key file", "", filepath.Join(dir, "nope"), "reading API key", false},
		{"empty key file", "", empty, "is empty", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(APIKeyEnv, tt.env)
			var stderr bytes.Buffer
			err := ZoteroExport(context.Background(), &bytes.Buffer{}, &stderr, ZoteroExportOptions{URL: lib, KeyFile: tt.keyFile})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if errors.Is(err, ErrUsage) != tt.usage {
				t.Errorf("usage error = %v, want %v", !tt.usage, tt.usage)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error contains the key: %v", err)
			}
		})
	}
}

// A failed export leaves the existing file as it was.
func TestZoteroExportKeepsFileOnError(t *testing.T) {
	srv := zoteroServer(t, `<html>`, "")
	out := filepath.Join(t.TempDir(), "bibliography.json")
	if err := os.WriteFile(out, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := ZoteroExport(context.Background(), &bytes.Buffer{}, &bytes.Buffer{}, ZoteroExportOptions{URL: srv.URL + "/users/1", Out: out})
	if err == nil {
		t.Fatal("want an error")
	}
	if data, _ := os.ReadFile(out); string(data) != "old" { //nolint:errcheck // compared below
		t.Errorf("file = %q, want it unchanged", data)
	}
	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want no temporary file left", len(entries))
	}
}

func TestURIID(t *testing.T) {
	for id, want := range map[string]bool{
		"http://zotero.org/users/13755/items/AJ4PT6IT": true,
		"https://zotero.org/groups/12/items/AJ4PT6IT":  true,
		"24267/XMT4Q4FT": true,
		"doe2020":        false,
		"http://zotero.org/users/13755/items/AJ4PT6IT/": false,
	} {
		if got := zotero.HasURIID(id); got != want {
			t.Errorf("uriID(%q) = %v, want %v", id, got, want)
		}
	}
}
