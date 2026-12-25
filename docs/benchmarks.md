# Benchmarks

Numbers for spike question 2 (`plan.md` §1): is parsing CSL XML at runtime,
instead of hayagriva's precompiled CBOR, fast enough for Hugo-scale sites?

## Parsing (day 2)

Apple M1 Pro, Go 1.24.13, darwin/arm64. Median of 3 runs of
`go test -run '^$' -bench . -benchmem ./...`.

| Benchmark | Input | Time | Memory | Allocations |
|---|---|---:|---:|---:|
| Parse APA, cold (`ParseStyle`) | 85 KB | **1.9 ms** | 0.96 MB | 22,424 |
| ↳ of which XML tokenizing (`encoding/xml`) | | 1.5 ms | 0.68 MB | 17,612 |
| Load APA, cached (`LoadStyle`) | | 47 µs | 90 KB | 7 |
| Parse MLA, cold | 12 KB | 0.29 ms | 0.17 MB | 4,013 |
| Parse Vancouver, cold | 13 KB | 0.32 ms | 0.19 MB | 4,320 |
| Parse `locales-en-US.xml`, cold | 26 KB | 0.61 ms | 0.37 MB | 9,099 |
| Load `locales-en-US.xml`, cached | | 15 µs | 27 KB | 7 |
| Build locale chain (APA, en-US, files cached) | | 24 µs | 24 KB | 15 |
| Term lookup through the chain | | 28 ns | 0 | 0 |

**Result:** a cold parse of APA takes 1.9 ms, well under the 5 ms target, so
the CBOR step hayagriva uses isn't needed. A first `LoadStyle(Styles(), "apa")`
plus the en-US locale costs about 2.5 ms once per process; after that,
styles and locales come from the content-keyed cache.

About 80% of the cold parse is `encoding/xml` itself. The cached path is
dominated by reading the embedded file and hashing it (SHA-256 over 85 KB);
if that ever matters, a name-keyed cache in front of it would remove it.

## Decoding CSL-JSON items (day 3a)

Apple M1 Pro, Go 1.27.5, darwin/arm64. Median of 3 runs.

`BenchmarkParseItems` (committed) decodes 2,000 items built from
`testdata/items/zotero-builtin.json`: **15 ms, 54 MB/s**. On a real Zotero
built-in export of 2,344 items (3.4 MB, not committed):

| Decoder | Go | Time | Memory | Allocations |
|---|---|---:|---:|---:|
| `encoding/json` v1 API, `RawMessage` per field (first version) | 1.24.13 | 164 ms | 72 MB | 607k |
| same code | 1.27.5 (v1 backed by v2) | 99 ms | 50 MB | 376k |
| `encoding/json/jsontext`, one streaming pass (current) | 1.27.5 | **32 ms** | 20 MB | 209k |
| lower bound: bare `jsontext` token walk | 1.27.5 | 10 ms | 2.5 MB | 13k |

The switch to `jsontext` is why `go.mod` requires Go 1.27 (plan.md §7,
question 8). A site parses its bibliography once per build, so even the
first version would have been fast enough; the gains that matter more are
streaming from the reader, line numbers in errors and warnings, and
explicit handling of duplicate fields and invalid UTF-8.

## Processing a document (day 5)

Apple M1 Pro, Go 1.27.5, darwin/arm64. One run each, with a scratch
harness that isn't committed (day 6 adds committed benchmarks).

Citing every item of a real Zotero library (2,344 items, not committed)
once, then rendering all citations and the bibliography as HTML:

| Style | Time |
|---|---:|
| `vancouver` | 64 ms |
| `apa` | 339 ms |
| `modern-language-association` | 983 ms |

The worst case for disambiguation is many items that render alike: 100
books by the same eight authors in the same year take 68 ms with APA and
183 ms with MLA, which adds titles. A Hugo page cites far fewer items, so
neither is a concern for the spike.

## Rendering (day 6)

Apple M1 Pro, Go 1.27.5, darwin/arm64. Median of 5 runs of
`go test -run '^$' -bench 'Citation$|Bibliography200' -benchmem .`
(`processor_test.go`). `BenchmarkCitation` is a document with one
citation; `BenchmarkBibliography200` cites 200 synthetic items once each
and renders all citations and the bibliography as HTML. Each run includes
`NewProcessor`.

| Benchmark | Before | After | Memory after | Allocations after |
|---|---:|---:|---:|---:|
| One citation, APA | 241 µs | **117 µs** | 71 KB | 835 |
| One citation, Vancouver | 94 µs | 66 µs | 52 KB | 437 |
| One citation, MLA | 99 µs | 69 µs | 50 KB | 436 |
| 200 entries, APA | 26 ms | **18 ms** | 9.9 MB | 200k |
| 200 entries, Vancouver | 8.2 ms | 6.9 ms | 4.9 MB | 76k |
| 200 entries, MLA | 52 ms | **30 ms** | 21 MB | 350k |

The profile found three hot spots, now fixed:

- A `strings.Replacer` built for every rendered name (typographic
  apostrophes): 74% of MLA's allocations. It is now `strings.ReplaceAll`.
- Global given-name disambiguation rendered every cite three times and
  built a 64-entry map for each try. It now renders the expanded forms only
  for cites whose names clash, and `ItemState.GivenAll` replaces the map.
- Checking which sort keys render a date re-walked APA's macros on every
  `Process`; it is now memoized. Embedded locales are cached by name, so a
  new `Processor` no longer re-reads and hashes `locales-en-US.xml`.

What remains is spread over rendering itself (building and tidying the
output tree). For Hugo, a page with a handful of citations costs well under
a millisecond, and a 200-entry bibliography page 7–30 ms.

## Fuzzing (day 6)

One run each, two workers per target, on the same machine; no failures.

| Target | Package | Duration | Inputs |
|---|---|---:|---:|
| `FuzzParseStyle` | `internal/csl` | 10 min | 3.5M |
| `FuzzParseItems` | `citeproc` | 5 min | 4.1M |
| `FuzzProcessor` | `citeproc` | 5 min | 2.1M |
| `FuzzNormalize` (names) | `internal/value` | 5 min | 16.4M |
| `FuzzParseRawDate` | `internal/value` | 5 min | 21.5M |
