# Citations in Hugo, the Pandoc way

Status: research and recommendation, 2026-11-15. Companion to
[zotero-integration.md](zotero-integration.md), which covers where the
references come from; this document covers how they get into Hugo pages.

## 1. Summary

- **Authors write Pandoc citations** (`[@doe2020, p. 12]`, `@doe2020 says`,
  `[-@doe2020]`) and Pandoc's metadata (`bibliography`, `csl`, `nocite`, …),
  so the same Markdown renders in Hugo, Pandoc and Quarto. Section 2 fixes
  the subset we support.
- **Stock Hugo can't run a citation extension.** It loads only its built-in
  goldmark extensions, and no render hook sees `[@key]` (verified, section
  3). An extension needs either a custom Hugo build or acceptance into Hugo.
- **Hugo's Pandoc route works today** (Hugo ≥ 0.164, `.pdc` files), and is the
  baseline: correct citeproc output, but Pandoc on every build machine, a
  process per page, no render hooks, and its metadata in a second YAML block.
- **References come from a CSL-JSON file** fetched from the Zotero local API
  on the author's machine or from defter in CI (`format=csljson`; the `id` is
  the Citation Key in both).
- **Recommendation:** a goldmark extension on this package, proven in a custom
  Hugo build, then proposed to Hugo with the proof of concept and benchmarks
  (section 5). No stock-Hugo stopgap with non-Pandoc syntax.

## 2. The contract: Pandoc's syntax and metadata

### Citation syntax

From the Pandoc manual, "Citation syntax" (extension `citations`). Supported:

| Form | Meaning |
|---|---|
| `[@doe2020]`, `[@doe2020; @roe1999]` | parenthetical citation, one or more items, `;`-separated |
| `[see @doe2020, pp. 33-35 and *passim*]` | prefix before `@`, locator and suffix after `,`; both may contain inline Markdown |
| `[-@doe2020]` | suppress the author ("Doe says (2020)") |
| `@doe2020` | in-text (narrative) citation: "Doe (2020)" |
| `@doe2020 [p. 33]` | in-text with a locator |
| `@{https://doi.org/10.5555/1}` | a key with characters not otherwise allowed, in braces |

Rules to implement exactly as Pandoc does:

- **Keys** start with a letter, digit or `_`, and may contain internal
  punctuation (`:.#$%&-+?<>~/`). Trailing punctuation is not part of the key
  (`@doe2020.` is `doe2020`), and doubled punctuation ends it
  (`@Foo_bar--baz` is `Foo_bar`).
- **Locators:** a locator term from the CSL locale (`p.`, `pp.`, `chap.`,
  `sec.`, `fig.`, `vol.`, … in full or abbreviated form); a bare number means
  `page`. Braces force or prevent a locator: `[@smith{ii, A, D-Z}, suffix]`,
  `[@smith{}, 99 years later]`.
- **Not citations:**
  - Quarto cross-references: `@fig-…`, `@tbl-…`, `@sec-…`, `@eq-…`, `@lst-…`,
    `@thm-…` and the other typed prefixes. Hugo has no cross-references, so
    these render literally.
  - Email addresses (`me@example.org`): `@` after a word character never
    starts a citation.
  - `[@doe2020](…)` and `[@doe2020][ref]`: these are links.
- **Unknown keys** render as Pandoc does, the key in bold with `?`, and
  produce a build warning ("no item with key doe2020; set its Citation Key in
  Zotero and refresh the bibliography").

Out of scope at first: Pandoc's `citations` in footnotes (note styles), and
`[@doe2020]{.class}` attributes.

### Metadata

Pandoc's metadata keys in front matter, so a Markdown file can also be
converted with Pandoc unchanged. Site-wide defaults go in
`params.citations` (or the extension's configuration), and a page's own
front matter overrides them.

| Key | Meaning | Default |
|---|---|---|
| `bibliography` | CSL-JSON file(s), a path in `assets/` (Hugo modules mount there) | site default |
| `references` | inline CSL items in front matter | none |
| `csl` | style: an embedded style name (`apa`) or a `.csl` file in `assets/` | `apa` (Pandoc's default is Chicago author-date; the site setting decides) |
| `lang` | the locale, BCP 47; otherwise the page's language | site language |
| `nocite` | items to list without citing them; `@*` is all of them | none |
| `link-citations` | link each citation to its bibliography entry | `true` (Pandoc's default is `false`) |
| `link-bibliography` | link DOIs and URLs in the bibliography | `true` |
| `suppress-bibliography` | citations without a bibliography | `false` |
| `reference-section-title` | a heading above the bibliography | none |
| `citeproc` | Quarto's switch; `false` turns processing off for the page | `true` |

**Placement:** the bibliography goes into `<div id="refs"></div>` (or `::: {#refs}
:::`) if the page has one, and at the end of the content otherwise. This
matches Pandoc, which also renders the citations with
`<span class="citation" data-cites="…">` and entries with `id="ref-<key>"`.
We use the same classes and ids, so CSS written for Pandoc output works.

## 3. Routes into Hugo

### Verified facts (2026-11-15, Hugo 0.170.0, Pandoc 3.14)

- **Extensions:** Hugo's goldmark extensions are a fixed list
  (`markup/goldmark/convert.go`); third-party extensions mean a fork.
- **Render hooks** exist for links, images, headings, code blocks,
  blockquotes, tables and passthrough elements. A bare `[@doe2020]` is not a
  link (it has no destination), so the link hook never fires, and in-text
  `@doe2020` has no node at all.
- **Passthrough with `[@`:** configuring the passthrough extension with
  inline delimiters `["[@", "]"]` does **nothing**: goldmark's link parser
  claims `[` first and the text stays literal. The same hook works with
  delimiters that don't start with `[`, e.g. `["{@", "}"]` (`{@doe2020, p. 2}`
  reaches the hook with `.Inner` = `doe2020, p. 2`). That syntax is not
  Pandoc's.
- **Linkify** turns `me@example.org` into a `mailto:` link before any template
  sees it. A citation parser must run before it, and skip `@` that follows a
  word character.
- **Pandoc:** `.pdc` pages render citations with `--citeproc` (Hugo #15062,
  fixed 2026-06-24), when `pandoc` is allowed in `security.exec.allow` and
  `bibliography` is in a second YAML block after the front matter (Hugo
  strips the first one). The path is relative to the project root.

### The options

| | (a) Extension in Hugo | (b) Custom Hugo build | (c) Stock Hugo, hook + templates | (d) Pandoc `.pdc` |
|---|---|---|---|---|
| Pandoc syntax | yes | yes | no (`{@key}` or a shortcode) | yes |
| In-text `@key` | yes | yes | no | yes |
| Disambiguation, year suffixes, numbering | yes (citeproc, per page) | yes | no (templates format each item alone) | yes |
| Runs on stock Hugo / Netlify / GitHub Actions | yes, once accepted | no: ship the binary | yes | needs Pandoc installed |
| Hugo templates can style output | render hooks (to be designed) | same | yes | no |
| Effort | citeproc + extension + Hugo change + review | citeproc + extension + a small fork | templates only | none |
| Risk | Hugo may decline: "use Pandoc" | maintaining a fork | non-portable content | per-page process cost |

(c) is how existing Hugo modules (hugo-cite, hugo-bibliography) work, with
shortcodes. Its content doesn't convert with Pandoc or Quarto, which breaks
the point of following their conventions, so we don't build it.

(d) is what (a) has to beat. The change that added it (#15062) was
deliberately minimal: `--citeproc` and nothing else, no configuration and no
front matter. A goldmark extension would serve the far larger number of sites
that write plain Markdown, without an external process.

## 4. What Hugo would need for (a)

The extension itself is plain goldmark: an inline parser on `[` (ahead of the
link parser) and `@`, `Citation` and `Bibliography` AST nodes, and a renderer
that calls citeproc after the whole document is parsed (two-phase, see
`plan.md` §3). What only Hugo can provide is the bibliography for each page:

1. **Configuration** `markup.goldmark.extensions.citations` with `enable`,
   default `bibliography` and `csl`, mirroring section 2's metadata.
2. **Resources:** Hugo resolves `bibliography` and `csl` through its resource
   system (`assets/`, module mounts), parses the CSL-JSON once per build
   (`citeproc.ParseItems`, shared and immutable), and hands the parsed items,
   the compiled style and the page's metadata to the converter through the
   render context. This is the part that needs Hugo core changes.
3. **Render hooks** `render-citation.html` (`.Items`, `.Mode`, `.Rendered`)
   and `render-bibliography.html` (`.Entries`, `.Meta` for hanging indent),
   so themes can restyle the output, like the other hooks.
4. **Dependencies:** citeproc uses the standard library plus
   `golang.org/x/text` for collation (`plan.md` §2), at the version Hugo
   already requires, so Hugo gains no module.

The proposal should cite Hugo #6101 and #2566 (citations requested) and
#15062 (Pandoc route added), and come with the proof of concept, output
compared with Pandoc's on the same pages, and benchmarks.

## 5. Recommendation and milestones

1. **citeproc renders APA** (spike days 3–6 in `plan.md`), with lookup by
   `citation-key`, then `id`.
2. ~~**`citeproc zotero export`**~~ (done after v0.2.0, except `--cited`)
   in the CLI (not the library): fetches
   `…/items/top?format=csljson` from the Zotero local API, defter or
   zotero.org, follows `Link` pages, unwraps `{"items"}`, and writes the array
   to `assets/bibliography.json`. Options: `--url` (default the local API),
   `--collection`, `--key-file`. Optionally `--cited content/` to keep only the
   keys a site cites. The library stays network-free.
3. **goldmark extension** with Pandoc's syntax (section 2), in its own module
   so goldmark stays out of citeproc's dependencies (answers `plan.md` §7,
   question 2). Tested against Pandoc's output on the same documents.
4. **Custom Hugo build** with the extension and the render-context change
   from section 4, used on one real site.
5. **Proposal to Hugo** with the results of 3 and 4.

**First site:** `homepageable`. It already fetches works from defter at build
time (`layouts/_partials/defter/fetch.html`, with committed fallbacks in
`data/defter/`) and builds APA references by hand in
`layouts/_partials/defter/citation.html`; both would move to a fetched
`assets/bibliography.json` and citeproc.

## 6. Sources

- Pandoc manual, "Citation syntax" and "Citations":
  https://pandoc.org/MANUAL.html#citations
- Quarto, "Citations": https://quarto.org/docs/authoring/citations.html, and
  cross-references: https://quarto.org/docs/authoring/cross-references.html
- Hugo render hooks: https://gohugo.io/render-hooks/introduction/;
  passthrough: https://gohugo.io/render-hooks/passthrough/
- Hugo goldmark configuration: https://gohugo.io/configuration/markup/
- Hugo issues #2566, #6101, #15062; Pandoc converter:
  https://github.com/gohugoio/hugo/blob/master/markup/pandoc/convert.go
- Existing Hugo modules: https://github.com/loup-brun/hugo-cite,
  https://github.com/joksas/hugo-simplecite
