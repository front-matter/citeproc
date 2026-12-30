// Package zotero fetches CSL-JSON items from the Zotero Web API v3 or a
// server that implements it: the Zotero desktop app's local API, defter, or
// zotero.org. It is used by the citeproc command only; the citeproc library
// itself does no network I/O.
package zotero

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// LocalURL is the library URL of the Zotero desktop app's local API.
const LocalURL = "http://127.0.0.1:23119/api/users/0"

// pageSize is the largest page the Web API returns.
const pageSize = 100

// maxPages bounds how many pages Export follows (a million items).
const maxPages = 10000

// ErrNotFound is returned (wrapped) when a collection does not exist.
var ErrNotFound = errors.New("not found")

// Client fetches items from one library.
type Client struct {
	// HTTP is the client used for requests; nil means http.DefaultClient.
	HTTP *http.Client
	// Library is the library URL, such as LocalURL,
	// "https://api.zotero.org/users/123" or "https://api.zotero.org/groups/456".
	Library string
	// APIKey is sent as Zotero-API-Key if set. The local API needs none.
	APIKey string
}

// Export returns the top-level items of the library, or of one collection,
// as CSL-JSON values in the order they were added to Zotero (oldest first),
// so that a saved export changes little between runs. collection is a
// collection key or name; empty means the whole library.
func (c *Client) Export(ctx context.Context, collection string) ([]jsontext.Value, error) {
	path := "/items/top"
	if collection != "" {
		key, err := c.resolveCollection(ctx, collection)
		if err != nil {
			return nil, err
		}
		path = "/collections/" + url.PathEscape(key) + "/items/top"
	}
	next, err := c.url(path, url.Values{
		"format":    {"csljson"},
		"limit":     {fmt.Sprint(pageSize)},
		"sort":      {"dateAdded"},
		"direction": {"asc"},
	})
	if err != nil {
		return nil, err
	}
	var items []jsontext.Value
	seen := map[string]bool{}
	for page := 0; next != ""; page++ {
		if page == maxPages || seen[next] {
			return nil, fmt.Errorf("zotero: paging did not end after %d pages", page)
		}
		seen[next] = true
		body, header, err := c.get(ctx, next)
		if err != nil {
			return nil, err
		}
		batch, err := decodeItems(body)
		if err != nil {
			return nil, fmt.Errorf("zotero: %s: %w", redact(next), err)
		}
		items = append(items, batch...)
		next = nextLink(header.Values("Link"))
	}
	return items, nil
}

// uriID matches the ids Zotero gives items without a citation key: an item
// URI (local API, defter) or "<library>/<key>" (zotero.org). The last group
// is the item key.
var uriID = regexp.MustCompile(`^(?:https?://zotero\.org/(?:users|groups)/\d+/items/|\d+/)([A-Z0-9]{8})$`)

// HasURIID reports whether id is one that Zotero gives items without a
// citation key.
func HasURIID(id string) bool { return uriID.MatchString(id) }

// maxItemKeys is the largest number of keys the Web API accepts in itemKey.
const maxItemKeys = 50

// DropFiles returns items without those that are not bibliographic: files,
// web snapshots and notes that have no parent item. Zotero exports them as
// documents with little more than a title, and they cannot have a citation
// key. CSL-JSON does not tell them apart, so DropFiles asks the server for
// the types of the items without a citation key. It keeps the items if the
// server does not support that request.
func (c *Client) DropFiles(ctx context.Context, items []jsontext.Value) ([]jsontext.Value, error) {
	itemKeys := make([]string, len(items)) // "" for items with a citation key
	var ask []string
	for i, it := range items {
		var v struct {
			ID          jsontext.Value `json:"id"`
			CitationKey jsontext.Value `json:"citation-key"`
		}
		if err := json.Unmarshal(it, &v); err != nil {
			return nil, fmt.Errorf("zotero: item %d: %w", i, err)
		}
		if v.CitationKey != nil || v.ID.Kind() != '"' {
			continue
		}
		var id string
		if err := json.Unmarshal(v.ID, &id); err != nil {
			return nil, fmt.Errorf("zotero: item %d: id: %w", i, err)
		}
		if m := uriID.FindStringSubmatch(id); m != nil {
			itemKeys[i] = m[1]
			ask = append(ask, m[1])
		}
	}
	drop := map[string]bool{}
	for keys := range slices.Chunk(ask, maxItemKeys) {
		// Not /items/top: with itemKey, the local API leaves out some items.
		u, err := c.url("/items", url.Values{
			"format":  {"json"},
			"itemKey": {strings.Join(keys, ",")},
			"limit":   {fmt.Sprint(maxItemKeys)},
		})
		if err != nil {
			return nil, err
		}
		body, _, err := c.get(ctx, u)
		var se *StatusError
		if errors.As(err, &se) && (se.Code == http.StatusBadRequest || se.Code == http.StatusNotFound || se.Code == http.StatusNotImplemented) {
			return items, nil
		}
		if err != nil {
			return nil, err
		}
		var found []struct {
			Key  string `json:"key"`
			Data struct {
				ItemType string `json:"itemType"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &found); err != nil {
			return nil, fmt.Errorf("zotero: item types: %w", err)
		}
		for _, f := range found {
			switch f.Data.ItemType {
			case "attachment", "note", "annotation":
				drop[f.Key] = true
			}
		}
	}
	kept := make([]jsontext.Value, 0, len(items))
	for i, it := range items {
		if !drop[itemKeys[i]] {
			kept = append(kept, it)
		}
	}
	return kept, nil
}

// resolveCollection returns the key of the collection with key or name s.
// It checks the key first, because the local API answers an unknown
// collection key with the whole library.
func (c *Client) resolveCollection(ctx context.Context, s string) (string, error) {
	u, err := c.url("/collections/"+url.PathEscape(s), nil)
	if err != nil {
		return "", err
	}
	_, _, err = c.get(ctx, u)
	var se *StatusError
	switch {
	case err == nil:
		return s, nil
	case !errors.As(err, &se) || se.Code != http.StatusNotFound:
		return "", err
	}
	// Not a key: look the name up among all collections.
	next, err := c.url("/collections", url.Values{"limit": {fmt.Sprint(pageSize)}})
	if err != nil {
		return "", err
	}
	var keys []string
	for page := 0; next != "" && page < maxPages; page++ {
		body, header, err := c.get(ctx, next)
		if err != nil {
			return "", err
		}
		var cols []struct {
			Key  string `json:"key"`
			Data struct {
				Name string `json:"name"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &cols); err != nil {
			return "", fmt.Errorf("zotero: collections: %w", err)
		}
		for _, col := range cols {
			if col.Data.Name == s {
				keys = append(keys, col.Key)
			}
		}
		next = nextLink(header.Values("Link"))
	}
	switch len(keys) {
	case 0:
		return "", fmt.Errorf("zotero: collection %q: %w (it is neither a collection key nor a name)", s, ErrNotFound)
	case 1:
		return keys[0], nil
	}
	return "", fmt.Errorf("zotero: %d collections are named %q; pass a key instead: %s", len(keys), s, strings.Join(keys, ", "))
}

// url joins the library URL, path and query.
func (c *Client) url(path string, q url.Values) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(c.Library, "/") + path)
	if err != nil {
		return "", fmt.Errorf("zotero: library URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("zotero: library URL %q: want http or https", c.Library)
	}
	if q != nil {
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// StatusError is a response other than 200 OK.
type StatusError struct {
	URL     string
	Code    int
	Message string // the start of the response body
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("zotero: %s: %d %s", e.URL, e.Code, http.StatusText(e.Code))
	if e.Message != "" {
		msg += ": " + e.Message
	}
	switch {
	case strings.Contains(e.Message, "Local API is not enabled"):
		msg += ` (turn on Zotero → Settings → Advanced → "Allow other applications on this computer to communicate with Zotero")`
	case e.Code == http.StatusForbidden:
		msg += " (check the API key and its access to this library)"
	}
	return msg
}

// get fetches u and returns the body of a 200 response.
func (c *Client) get(ctx context.Context, u string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("zotero: %w", err)
	}
	req.Header.Set("Zotero-API-Version", "3")
	if c.APIKey != "" {
		req.Header.Set("Zotero-API-Key", c.APIKey)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) && strings.HasPrefix(u, "http://127.0.0.1:23119/") {
			return nil, nil, fmt.Errorf("zotero: cannot reach the Zotero app at 127.0.0.1:23119; is Zotero running? %w", err)
		}
		return nil, nil, fmt.Errorf("zotero: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("zotero: %s: reading response: %w", redact(u), err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return nil, nil, &StatusError{URL: redact(u), Code: resp.StatusCode, Message: msg}
	}
	return body, resp.Header, nil
}

// decodeItems returns the items of a CSL-JSON response: a bare array (the
// local API) or {"items": [...]} (zotero.org and defter).
func decodeItems(body []byte) ([]jsontext.Value, error) {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	var v jsontext.Value
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}
	var items []jsontext.Value
	switch v.Kind() {
	case '[':
		if err := json.Unmarshal(v, &items); err != nil {
			return nil, err
		}
	case '{':
		var wrapped struct {
			Items *[]jsontext.Value `json:"items"`
		}
		if err := json.Unmarshal(v, &wrapped); err != nil {
			return nil, err
		}
		if wrapped.Items == nil {
			return nil, errors.New(`want a CSL-JSON array or {"items": [...]}`)
		}
		items = *wrapped.Items
	default:
		return nil, errors.New(`want a CSL-JSON array or {"items": [...]}`)
	}
	for i, it := range items {
		if it.Kind() != '{' {
			return nil, fmt.Errorf("item %d is not an object", i)
		}
	}
	return items, nil
}

// nextLink returns the rel="next" URL of Link headers, or "".
func nextLink(links []string) string {
	for _, h := range links {
		for part := range strings.SplitSeq(h, ",") {
			target, params, ok := strings.Cut(strings.TrimSpace(part), ";")
			if !ok || !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
				continue
			}
			for p := range strings.SplitSeq(params, ";") {
				k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
				if strings.EqualFold(k, "rel") && slices.Contains(strings.Fields(strings.Trim(v, `"`)), "next") {
					return target[1 : len(target)-1]
				}
			}
		}
	}
	return ""
}

// Write writes items as one JSON array, an item per block indented by two
// spaces, so that diffs of a committed export stay readable.
func Write(w io.Writer, items []jsontext.Value) error {
	var buf bytes.Buffer
	buf.WriteString("[")
	for i, it := range items {
		v := it.Clone()
		if err := v.Indent(jsontext.WithIndentPrefix("  "), jsontext.WithIndent("  ")); err != nil {
			return fmt.Errorf("item %d: %w", i, err)
		}
		if i > 0 {
			buf.WriteString(",")
		}
		buf.WriteString("\n  ")
		buf.Write(v)
	}
	buf.WriteString("\n]\n")
	_, err := w.Write(buf.Bytes())
	return err
}

// redact removes a key=… query parameter, in case a caller put the API key
// into the library URL.
func redact(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	q := p.Query()
	if q.Has("key") {
		q.Set("key", "REDACTED")
		p.RawQuery = q.Encode()
	}
	return p.String()
}
