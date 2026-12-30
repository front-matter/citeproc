package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/front-matter/citeproc"
	"github.com/front-matter/citeproc/internal/zotero"
)

// APIKeyEnv is the environment variable read for a Zotero API key when no
// key file is given.
const APIKeyEnv = "ZOTERO_API_KEY"

// ZoteroExportOptions configure ZoteroExport.
type ZoteroExportOptions struct {
	// URL is the library URL; empty means the Zotero app's local API.
	URL string
	// Collection is a collection key or name; empty means the library.
	Collection string
	// KeyFile is a file holding the API key; empty means $ZOTERO_API_KEY.
	KeyFile string
	// Out is the output file; empty or "-" means stdout.
	Out string
	// Timeout bounds each HTTP request; 0 means one minute.
	Timeout time.Duration
}

// ZoteroExport fetches the top-level items of a Zotero library or
// collection as CSL-JSON and writes them as one array, without files and
// notes that have no parent item. A summary, and
// warnings about the items, go to stderr.
func ZoteroExport(ctx context.Context, stdout, stderr io.Writer, opts ZoteroExportOptions) error {
	key, err := apiKey(opts.KeyFile)
	if err != nil {
		return err
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = time.Minute
	}
	lib := opts.URL
	if lib == "" {
		lib = zotero.LocalURL
	}
	c := &zotero.Client{HTTP: &http.Client{Timeout: timeout}, Library: lib, APIKey: key}
	all, err := c.Export(ctx, opts.Collection)
	if err != nil {
		return err
	}
	items, err := c.DropFiles(ctx, all)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := zotero.Write(&buf, items); err != nil {
		return fmt.Errorf("writing items: %w", err)
	}
	// Check the export the way the render command will read it.
	parsed, err := citeproc.ParseItems(bytes.NewReader(buf.Bytes()))
	if err != nil {
		return fmt.Errorf("the export is not usable CSL-JSON: %w", err)
	}
	if err := writeOut(stdout, opts.Out, buf.Bytes()); err != nil {
		return err
	}

	var noKey []string
	for it := range parsed.All() {
		if !it.Has("citation-key") && zotero.HasURIID(it.ID()) {
			noKey = append(noKey, it.ID())
		}
	}
	dest := opts.Out
	if dest == "" || dest == "-" {
		dest = "stdout"
	}
	fmt.Fprintf(stderr, "wrote %d items to %s\n", parsed.Len(), dest) //nolint:errcheck // nothing to do if stderr fails
	if n := len(all) - len(items); n > 0 {
		fmt.Fprintf(stderr, "left out %d files or notes without a parent item\n", n) //nolint:errcheck // as above
	}
	if n := len(parsed.Warnings()); n > 0 {
		fmt.Fprintf(stderr, "warning: %d items have problems; citeproc render lists them\n", n) //nolint:errcheck // as above
	}
	if len(noKey) > 0 {
		fmt.Fprintf(stderr, "warning: %d items have no citation key and can only be cited by their id, such as %s; set Citation Key in Zotero\n", len(noKey), noKey[0]) //nolint:errcheck // as above
	}
	return nil
}

// apiKey reads the API key from file, else from $ZOTERO_API_KEY.
func apiKey(file string) (string, error) {
	if file == "" {
		return strings.TrimSpace(os.Getenv(APIKeyEnv)), nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("reading API key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", fmt.Errorf("%w: key file %s is empty", ErrUsage, file)
	}
	return key, nil
}

// writeOut writes data to stdout, or atomically to the file out: a failed
// export leaves an existing file as it was.
func writeOut(stdout io.Writer, out string, data []byte) error {
	if out == "" || out == "-" {
		_, err := stdout.Write(data)
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), "."+filepath.Base(out)+".*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", out, err)
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // gone after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close() //nolint:errcheck // the write error is the one to report
		return fmt.Errorf("writing %s: %w", out, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close() //nolint:errcheck // as above
		return fmt.Errorf("writing %s: %w", out, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", out, err)
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		return fmt.Errorf("writing %s: %w", out, err)
	}
	return nil
}
