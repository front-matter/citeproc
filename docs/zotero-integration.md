# Exploration: Hugo + citeproc + a local Zotero

Status: exploration, not a decision. Written while the spike is at day 2;
updated 2026-11-15 with remote sources and the verified Pandoc route. The
Hugo route is in [hugo-citations.md](hugo-citations.md).

Question: how could a Hugo goldmark extension built on this package get its
references from a Zotero instance running on the author's machine, for
example through a Zotero plugin?

## 1. Summary

- **The interchange format is CSL-JSON, exported from Zotero.** It is
  citeproc's only input (`plan.md` §2), so no format conversion happens
  between Zotero and the renderer. BibTeX and BibLaTeX exports are not used
  anywhere in this design.
- **The initial version depends on stock Zotero only.** It uses Zotero's
  built-in "CSL JSON" export (File → Export, or the local API's
  `format=csljson`) and Zotero's native Citation Key field. The Better BibTeX
  plugin (BBT; the name is historical, it also exports CSL-JSON) is optional:
  it adds generated keys and auto-export, but nothing in citeproc or the
  extension may require it.
- **Hugo can't load third-party goldmark extensions.** The extension list is
  hard-coded in `newMarkdown` (`markup/goldmark/convert.go` in Hugo master),
  and render hooks exist only for blockquotes, code blocks, headings, images,
  links, passthrough and tables. A citation extension must either be accepted
  into Hugo (the path `passthrough` and `extras` took, through
  `gohugoio/hugo-goldmark-extensions`) or ship in a custom Hugo build. This
  affects `plan.md`'s goal of "a future goldmark extension that Hugo
  consumes" more than Zotero does.
- **Zotero should feed Hugo through a file, not a live connection.** Hugo
  builds also run in CI, where no Zotero is running, and a markup extension
  that makes HTTP calls would be unwelcome in Hugo. The author refreshes a
  committed CSL-JSON file: by exporting a collection, or by one request to the
  Zotero local API (section 3A). CI can refresh the same file from defter,
  which serves the library with the same `id`s (section 2, "Remote
  sources"). Live access stays useful for authoring tools around the build.
- **The cost of not using BBT:** stock Zotero doesn't generate citation keys
  or keep an export file up to date. Authors must fill in Citation Key for
  the items they cite, and re-export (or re-run the fetch) after edits. For
  items without a key, Zotero's export uses the item URI as `id`.
- **No Zotero plugin is needed**, neither BBT nor a custom one (section 6).
- **The real export validates the day-3 plans for `Item`.** This machine's
  library (2,020 items) contains `date-parts` given as strings, literal names
  and dates, name particles, and HTML-like markup in strings (section 4). These
  counts come from Zotero's built-in export through the local API. Without
  BBT, the export also carries CSL variables as `key: value` lines in `note`
  (Zotero's Extra field), which citeproc must parse.

## 2. What Zotero exposes locally

Zotero listens on `127.0.0.1:23119`. Three interfaces are relevant:

| Interface | Needs | Read access | CSL-JSON | Citation keys | Renders citations |
|---|---|---|---|---|---|
| Zotero local API, `/api/…` (mirror of web API v3) | Local API preference on (`httpServer.localAPI.enabled`) | No auth for GET | `?format=csljson` | Native `citationKey` field (schema v45, mapped to CSL `citation-key`) | Yes: `format=bib`, `include=bib,citation`, `style=`, `locale=` via Zotero's citeproc-js |
| BBT pull export, `/better-bibtex/export/…` | BBT installed | No auth | `.json` / `.csljson` suffix | `id` is the BBT citation key | No |
| BBT JSON-RPC, `/better-bibtex/json-rpc` | BBT installed | No auth | `item.export(citekeys, "Better CSL JSON")` | Yes | `item.bibliography(citekeys, {id: style})` |
| BBT auto-export | BBT installed | n/a (writes a file) | Any BBT translator | Yes | No |

Facts from the source and docs:

- The local API is "a reasonably complete local implementation" of the web
  API (header comment of `server_localAPI.js`). Reads need no key; writes need
  a local key obtained through a user prompt. Results are not paginated by
  default, and saved searches can be executed
  (`/users/0/searches/:key/items`), which the web API can't do.
- `format=bib` and `include=citation` call Zotero's bundled citeproc-js and
  can download missing styles from zotero.org.
- BBT's JSON-RPC methods include `item.export`, `item.bibliography`,
  `item.search`, `autoexport.add(collection, translator, path)` and
  `collection.scanAUX` (BBT docs, "JSON-RPC").

### Which CSL-JSON producer?

Both produce CSL-JSON; they differ in what ends up in `id`, which is what a
`[@key]` in Markdown must match:

| | Zotero built-in "CSL JSON" | BBT "Better CSL JSON" |
|---|---|---|
| Where | File → Export, and the local API's `format=csljson` (same translator, ID `bc03b4fe-…`) | Export menu, pull export, JSON-RPC, auto-export |
| `id` | The item's citation key if set (native `citationKey` field, or `Citation Key:` in Extra); **otherwise the item URI**, e.g. `http://zotero.org/users/96641/items/BDQRTS3T` | Always the BBT citation key (verified: 2,020 of 2,020 items) |
| Citation keys | Entered by hand; Zotero doesn't generate them | Generated from a pattern (here `auth.lower + shorttitle(3, 3) + year`) |
| Keep a file up to date | No (manual export, or a script against the local API) | Yes (auto-export on change) |

Source: `doExport` in `CSL JSON.js` (zotero/translators) and
`exportFormats` in `server_localAPI.js`.

The initial version targets the built-in producer. It works when every
cited item has a citation key; Zotero 10.0.6 on this machine has the field
(labelled "Citation Key", `itemFields.citationKey` in its localization). BBT
is a drop-in alternative for users who have it, because its output is also
standard CSL-JSON with the key in `id`. citeproc reads only standard CSL-JSON
fields and treats `id` as the cite key, so it can't tell the producers apart.

Probed on this machine (Zotero 10.0.6, BBT 9.0.71):

- `/connector/ping`: Zotero is running.
- `/api/`: "Nothing to see here." after enabling Settings → Advanced →
  Miscellaneous → "Allow other applications on this computer to communicate
  with Zotero" (preference `extensions.zotero.httpServer.localAPI.enabled`).
  Before that it returned 403 "Local API is not enabled".
- Local API, whole library as CSL-JSON: 2,031 items in 0.65 s.
- BBT `api.ready`: works.
- BBT pull export of the whole library: 2.3 MB of CSL-JSON in 1.7 s.
- BBT `item.search("")` fails with `Unexpected Zotero Item type
  "annotation"`, a BBT bug with annotation items; `item.export` by key would
  avoid it.

### Remote sources: defter and zotero.org

The local API is a mirror of the Zotero Web API v3, so the same request works
against two servers that are always on, with a read-only key in
`Zotero-API-Key`:

| Source | Request | Response | `id` |
|---|---|---|---|
| Zotero local API | `http://127.0.0.1:23119/api/users/0/…/items/top?format=csljson` | a bare JSON array, `Content-Type: text/plain`; unpaged unless `limit` is given, then `Total-Results` and `Link` | Citation Key, else item URI |
| defter (≥ 0.8.9) | `https://<defter>/api/users/<id>/…/items/top?format=csljson` | `{"items": […]}`, `application/vnd.citationstyles.csl+json`, pages of ≤ 100 with `Link` | Citation Key (field, or `Citation Key:` in Extra), else item URI |
| zotero.org | `https://api.zotero.org/users/<id>/…/items/top?format=csljson` | `{"items": […]}`, `application/vnd.citationstyles.csl+json`, pages of ≤ 100 | `<internal library ID>/<item key>`, e.g. `24267/XMT4Q4FT` |

Probed 2026-11-15: the local API (Zotero 10.0.9) and public zotero.org group
libraries. zotero.org's `id` is not the citation key even for items that have
one (it doesn't use the CSL JSON translator); *unverified* whether it then
carries `citation-key`. A reader that matches `[@key]` should therefore look at
`citation-key` first and `id` second, which works for all three.

**defter is the source for CI.** Zotero runs only on the author's machine and
zotero.org's ids aren't citation keys, but defter holds the same library as the
desktop (Zotero syncs to it), is always on, and maps items to CSL-JSON with the
same `id` rule as the local API. Compared with Zotero's own export of a
2,325-item library, every `id` matched; the differences are deliberate
(Journal Abbr. as CSL's `container-title-short`, Extra passed through as
written, Accessed as a UTC date) or come from malformed names. A site's CI
fetches `assets/bibliography.json` from defter; the author's machine can fetch
the same file from the local API.

**Citation keys:** Zotero 8 added a native Citation Key field (schema field
`citationKey`, CSL `citation-key`), and Better BibTeX moved its keys into it,
so with BBT installed every item has one. No API can *search* by citation key:
`q=` doesn't cover the field, so tools fetch a collection (or the library) and
look keys up themselves.

## 3. Integration options

```mermaid
flowchart TD
    Z[Zotero, stock] -->|File - Export Collection - CSL JSON| F[CSL-JSON file in the site repo]
    Z -.->|local API format=csljson, only while Zotero runs| T[curl, make target, or later the citeproc CLI]
    T -.->|writes| F
    F --> H[Hugo build: local server and CI]
    H --> E[citation extension using citeproc]
    E --> O[HTML with in-text citations and bibliography]
```

### A. File-based (recommended)

1. In Zotero, create a collection for the site (or use the whole library),
   and give every item you cite a Citation Key, e.g. `doe2020`.
2. Produce `assets/bibliography.json` with Zotero's built-in CSL JSON export,
   either way:
   - **Manually:** right-click the collection → Export Collection… → "CSL
     JSON".
   - **Scripted**, with the local API switched on (Settings → Advanced →
     "Allow other applications on this computer to communicate with Zotero"):

     ```sh
     curl -fsS 'http://127.0.0.1:23119/api/users/0/collections/<KEY>/items/top?format=csljson' \
       -o assets/bibliography.json
     ```

     `/top` returns only top-level items, so child notes and attachments are
     left out. Reads need no API key, and this runs the same translator as
     the manual export (0.65 s for the whole 2,031-item library here).

     Don't add `itemType=-attachment` or `itemType=-note`: in Zotero 10.0.6
     these filters **widen** the result. Each one is applied with
     `setScope(parent, true)`, which pulls parents and children back in
     (`buildSearchFromSearchSyntax` in `server_localAPI.js`). Measured:
     2,031 items without filters, 2,348 with `-attachment`, 2,861 with both.
     Standalone attachments (11 here) are exported as `type: "document"`
     with a URI `id`; they are never cited, so they do no harm.
3. Commit the file. CI builds use it; Zotero is not needed there.
4. Authors write Pandoc-style citations, `[@doe2020, p. 12]`.
5. The citation extension reads the file once per build, and renders
   citations and a bibliography per page with citeproc.

The live loop is "edit in Zotero, re-run the export, `hugo server`
reloads". With BBT installed, its auto-export can write the same file on
every change instead; that is an optional upgrade, not a requirement.

The cost: one large file (2.3 MB for 2,020 items) is parsed once per build.
That matters for the API (section 5).

### B. Hugo fetches from Zotero at build time

`resources.GetRemote` can GET the local API's `format=csljson` URL from
section 3A and `transform.Unmarshal` the result. It works
today, and Hugo caches the response on disk.

Drawbacks: builds fail or go stale when Zotero isn't running, CI can't build
at all, and the result still has to reach the extension somehow. Useful only
as a developer convenience in templates. Pointed at defter instead of the
local API, CI can fetch too (section 2, "Remote sources"), but the build then
depends on the network and a key in CI; fetching into a file before the build
is simpler.

### C. Let Zotero render (baseline, no citeproc)

The local API's `format=bib&style=apa` returns finished HTML from
Zotero's bundled citeproc-js, and a shortcode plus `resources.GetRemote`
could insert it. This needs no code at all, but each request is rendered in
isolation: no document-wide year-suffix or name disambiguation, no
per-document citation numbering, and Zotero must run for every build. It is
the right baseline to compare our output against, not a design.

### D. Pandoc, which Hugo already supports

Hugo 0.164+ runs `pandoc --citeproc` for `.pdc` content. With the CSL-JSON
export from 3A as the bibliography, this works today without any of our code.
Verified with Hugo 0.170.0 and Pandoc 3.14 on this machine:

- Hugo strips the front matter before calling Pandoc, so `bibliography:` in
  front matter does nothing. It must go in a *second* YAML block, a Pandoc
  metadata block, after the front matter.
- The path is relative to the project root, and must be a local file.
- `pandoc` must be allowed: `[security.exec] allow = ['^pandoc$']`.
- Output is Pandoc's: `<span class="citation" data-cites="…">` with links to
  `#ref-<key>` when `link-citations: true`, and the bibliography in
  `<div id="refs">`. An unknown key renders as **key?** with a build warning.

It needs Pandoc on every build machine, is an external process per page,
gives no render hooks, and the metadata block is not visible to Hugo's
templates; it is what our extension has to beat.

## 4. What the real export says about the `Item` model

From Zotero's built-in CSL-JSON export of this machine's whole library
(`/api/users/0/items/top?format=csljson`, Zotero 10.0.6), compared with a
BBT export of the same library:

| Observation | Built-in export | Day-3 consequence |
|---|---:|---|
| Items | 2,031 (2,020 regular, 11 standalone attachments) | BBT exports only the 2,020 regular items |
| `id` equals the citation key | 2,020; the 11 attachments have URI ids | Cite keys in Markdown match `Item.ID` |
| Regular items without a Citation Key | **0** | Every regular item here already has a native Citation Key. *Inference:* BBT filled the native field; on a library without BBT these would be empty until set by hand |
| `date-parts` elements that are strings | 3,793 (vs 5,941 ints) | Tolerant date decoding is required, as planned |
| Literal (institutional) names | 81 | `literal` names must be supported |
| Names with `non-dropping-particle`/`dropping-particle` | 69 | Use the explicit fields (port-map §9 #15) |
| Strings with `<i>`, `<b>`, `<sup>`, `<sub>`, `<sc>` or `nocase` | 17 | Rich-text strings must parse; hayagriva's harness skips them |
| `note` with `key: value` lines (Zotero's Extra field) | **122** | See below: must be parsed, not skipped |
| `original-date` | 0 as a field; 5 items carry it as an `original-date:` line in `note` | BBT moves these to `original-date`; the built-in export doesn't |
| Short journal title | `journalAbbreviation` (125 items) | BBT writes `container-title-short` (286 items). Map `journalAbbreviation` → `container-title-short` |
| Date ranges | 0 | Still in scope, but rare here |
| Types | `article-journal` 1,175, `post-weblog` 356, `webpage` 173, `report` 83, `book` 65, `software` 42, `chapter` 35, `article` 25, `dataset` 14, `document` 14 | Good candidates for the APA goldens; add `post-weblog`, `software` and `dataset` |

**The Extra field is the main difference.** Zotero stores CSL variables it
has no field for as `key: value` lines in Extra (for example
`original-date: 1859`), and its built-in export passes Extra through as
`note` unchanged. citeproc-js reads these lines, and BBT converts them before
exporting. hayagriva's test harness skips every fixture with a `note`
(`may_have_hack`, port-map §9). Without BBT, citeproc must parse them
itself, so this moves from "skip" to "required".

## 5. Implications for the citeproc API

These are suggestions for days 3–7, not changes made now.

1. **Separate the item store from the processor.** With a whole-library
   export, re-adding 2,000 items to every page's `Processor` is wasteful.
   Parse once into an immutable, concurrency-safe set
   (`citeproc.ParseItems(r) (*Items, error)`), and let each per-page
   `Processor` reference it and register only the keys it cites. This
   replaces `proc.AddItems(items...)` in the plan's API sketch.
2. **Look up by citation key**, taken from `citation-key` if present and
   `id` otherwise (zotero.org's `id` is never the key), and report unknown keys with
   `ErrUnknownItem` so an extension can warn ("[@typo2020] not in
   bibliography") and keep rendering, as the plan already requires.
3. **Keep network code out of the core package.** If the `curl` line in 3A
   grows into a command, it belongs in the CLI (`citeproc zotero export
   --collection …`, calling the local API with `net/http`) or a separate
   package that Hugo never imports. It talks to stock Zotero, not BBT.
4. **Normalise the built-in export on input.** When decoding CSL-JSON, lift
   `key: value` lines in `note` into CSL variables (names, dates and
   ordinary variables, as citeproc-js does), and treat `journalAbbreviation`
   and `shortTitle` as aliases of `container-title-short` and `title-short`.
   This is standard CSL-JSON practice, not Zotero-specific code.
5. **Make missing keys visible.** With the built-in export, an item without
   a Citation Key has a URI as `id`, so `[@doe2020]` won't find it. The
   `ErrUnknownItem` warning should say so, e.g. "no item with key doe2020; set
   Citation Key in Zotero and re-export".
6. **A citation syntax parser is part of the extension, not the core.** The
   core API takes `Citation{Items: []CitationItem{…}}`; turning
   `[@a; @b, p. 12]` into that belongs to the goldmark layer, which the
   day-7 proof of concept will build.

## 6. Would a Zotero plugin add anything?

Zotero 7+ plugins are JavaScript and can register HTTP endpoints the same way
BBT does (`Zotero.Server.Endpoints[...]`). Ideas, none needed for the initial
version:

- **Auto-export:** rewrite the site's CSL-JSON file when the collection
  changes, which is the main thing stock Zotero lacks. BBT does this already.
- **Reverse lookup:** scan a Hugo site's content for `[@key]` citations and
  maintain a "cited on the website" collection, like BBT's
  `collection.scanAUX` does for LaTeX. The CLI could do this over the local
  API instead (writes need a local API key, granted through a Zotero prompt).
- **Insert citation from Zotero:** a "copy as Pandoc citation" action.

The initial version needs no plugin: stock Zotero plus a manual or scripted
export.

## 7. Open questions

1. ~~**Hugo route:**~~ answered in [hugo-citations.md](hugo-citations.md):
   a custom build for the proof of concept, then a proposal to Hugo.
2. **How does the extension find the bibliography?** A site-wide file
   (`assets/bibliography.json`), per-page front matter (`bibliography:` like
   Pandoc), or both. Hugo would have to pass the parsed items to the
   converter, which needs a change in Hugo regardless.
3. **Items without a Citation Key:** with stock Zotero their `id` is the
   item URI. Require keys for the initial version and report the rest with
   `ErrUnknownItem` (section 5, point 4)? Or also accept the 8-character
   Zotero item key, taken from the end of the URI (`[@BDQRTS3T]`)? Requiring
   keys keeps the Markdown readable and the core simple; I'd start there.
4. ~~**Extra-field rules:**~~ Answered on day 3a: citeproc's
   `ParseItems` follows citeproc-js's `parseNoteFieldHacks` (see
   `item_note.go`), except that a `type:` line is only used if its value is
   a CSL type (as BBT does). Checked against a real library: the built-in
   and BBT exports of 2,337 items decode to the same types and dates; the
   remaining differences come from the exporters (BBT abbreviates journals,
   normalises languages and page dashes, writes access dates in UTC).
   Original question: which `key: value` forms to accept in `note`.
   citeproc-js's behaviour (variable names, `{:original-date: 1859}`
   brackets, name variables as `family || given`) is the reference; the
   exact rules need a short look at its source before day 3.
