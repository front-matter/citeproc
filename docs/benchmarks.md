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
the CBOR step hayagriva uses isn't needed. A first `LoadStyle(Styles, "apa")`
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
