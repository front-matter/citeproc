package testsuite

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var updatePass = flag.Bool("update-pass", false, "add newly passing fixtures to testdata/pass.txt")

// passFile is the ratchet: fixtures listed in it must keep passing.
// Fixtures from testdata/hayagriva are listed as "hayagriva/<name>".
var passFile = filepath.Join("..", "..", "testdata", "pass.txt")

// TestSuite runs the CSL test suite. It is skipped unless
// CITEPROC_TEST_SUITE points to processor-tests/humans in a checkout of the
// pinned commit (testdata/README.md):
//
//	CITEPROC_TEST_SUITE=/path/to/test-suite/processor-tests/humans \
//	go test ./internal/testsuite -run TestSuite -v
//
// A fixture in testdata/pass.txt that does not pass fails the test. Other
// fixtures that do not pass are skipped with their reason; run one with
// -run 'TestSuite/<name>' -v to see its output. -update-pass adds newly
// passing fixtures to the list.
func TestSuite(t *testing.T) {
	dir := os.Getenv("CITEPROC_TEST_SUITE")
	if dir == "" {
		t.Skip("set CITEPROC_TEST_SUITE to run the CSL test suite")
	}
	if os.Getenv("CITEPROC_CSL_LOCALES") == "" {
		// pass.txt lists fixtures in languages the embedded locales lack.
		t.Fatal("set CITEPROC_CSL_LOCALES to a checkout of the CSL locales too (see testdata/README.md)")
	}
	runDir(t, dir, "")
}

// TestLocal runs the fixtures ported from hayagriva's tests/local.
func TestLocal(t *testing.T) {
	runDir(t, filepath.Join("..", "..", "testdata", "hayagriva"), "hayagriva/")
}

// TestAPA runs our APA 7 goldens (testdata/apa), which name the embedded
// apa style instead of including it.
func TestAPA(t *testing.T) {
	runDir(t, filepath.Join("..", "..", "testdata", "apa"), "apa/")
}

func runDir(t *testing.T, dir, prefix string) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no fixtures in %s", dir)
	}
	sort.Strings(paths)
	listed := readPassList(t)
	var sum summary
	seen := map[string]bool{}
	var newlyPassing []string
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".txt")
		key := prefix + name
		seen[key] = true
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(name, data)
		if err != nil {
			t.Errorf("parsing fixture: %v", err) // a runner bug, not a processor failure
			continue
		}
		// hayagriva links URLs and DOIs; citeproc-js does not.
		f.LinkURLs = prefix == "hayagriva/"
		res := Run(f)
		sum.add(res)
		if res.Outcome == Pass && !listed[key] {
			newlyPassing = append(newlyPassing, key)
		}
		t.Run(name, func(t *testing.T) {
			switch {
			case res.Outcome == Pass:
			case listed[key]:
				t.Errorf("listed in pass.txt but %s", describe(f, res))
			default:
				t.Skip(describe(f, res))
			}
		})
	}
	for key := range listed {
		if strings.HasPrefix(key, prefix) && (prefix != "" || !strings.Contains(key, "/")) && !seen[key] {
			t.Errorf("%s is listed in pass.txt but was not found in %s", key, dir)
		}
	}
	t.Logf("summary: %s", sum.String())
	if len(newlyPassing) > 0 {
		if *updatePass {
			addToPassList(t, newlyPassing)
			t.Logf("added %d fixtures to %s", len(newlyPassing), passFile)
		} else {
			t.Logf("%d fixtures pass but are not in pass.txt; run with -update-pass to add them", len(newlyPassing))
		}
	}
}

func describe(f *Fixture, res Result) string {
	switch res.Outcome {
	case Skipped:
		return "skipped: " + res.Reason
	case Error:
		return "error: " + res.Err.Error()
	case Fail:
		return fmt.Sprintf("wrong output:\nexpected: %s\n     got: %s", f.Expected(), res.Got)
	}
	return string(res.Outcome)
}

// summary counts outcomes, skip reasons and error messages.
type summary struct {
	total   int
	counts  map[Outcome]int
	skips   map[string]int
	errText map[string]int
}

func (s *summary) add(r Result) {
	if s.counts == nil {
		s.counts, s.skips, s.errText = map[Outcome]int{}, map[string]int{}, map[string]int{}
	}
	s.total++
	s.counts[r.Outcome]++
	switch r.Outcome {
	case Skipped:
		s.skips[r.Reason]++
	case Error:
		msg := r.Err.Error()
		if i := strings.Index(msg, ":"); i > 0 {
			msg = msg[:i] // "style", "input", "citation items"
		}
		s.errText[msg]++
	}
}

func (s *summary) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d fixtures: %d pass, %d fail, %d error, %d skip",
		s.total, s.counts[Pass], s.counts[Fail], s.counts[Error], s.counts[Skipped])
	for _, part := range []struct {
		title string
		m     map[string]int
	}{{"errors", s.errText}, {"skipped", s.skips}} {
		keys := make([]string, 0, len(part.m))
		for k := range part.m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\n  %s: %-48s %d", part.title, k, part.m[k])
		}
	}
	return b.String()
}

func readPassList(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(passFile)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" && !strings.HasPrefix(line, "#") {
			listed[line] = true
		}
	}
	return listed
}

// addToPassList adds names to pass.txt, keeping its comment header and
// sorting the names.
func addToPassList(t *testing.T, names []string) {
	t.Helper()
	data, err := os.ReadFile(passFile)
	if err != nil {
		t.Fatal(err)
	}
	var header, entries []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "#"):
			header = append(header, line)
		case strings.TrimSpace(line) != "":
			entries = append(entries, strings.TrimSpace(line))
		}
	}
	entries = append(entries, names...)
	sort.Strings(entries)
	out := strings.Join(header, "\n") + "\n" + strings.Join(entries, "\n") + "\n"
	if err := os.WriteFile(passFile, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAddToPassList(t *testing.T) {
	old := passFile
	t.Cleanup(func() { passFile = old })
	passFile = filepath.Join(t.TempDir(), "pass.txt")
	if err := os.WriteFile(passFile, []byte("# header\n# more\nb_Two\nhayagriva/z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	addToPassList(t, []string{"a_One", "c_Three"})
	data, err := os.ReadFile(passFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "# header\n# more\na_One\nb_Two\nc_Three\nhayagriva/z\n"
	if string(data) != want {
		t.Errorf("pass.txt =\n%s\nwant\n%s", data, want)
	}
	if got := readPassList(t); len(got) != 4 || !got["a_One"] || !got["hayagriva/z"] {
		t.Errorf("readPassList() = %v", got)
	}
}
