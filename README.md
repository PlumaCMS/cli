# Pluma CLI

Part of Pluma CMS. The specification, quick start and roadmap are in
[spec](https://github.com/PlumaCMS/spec).

Command line tool for Pluma CMS. It works from the specification and depends on no engine.

## Build

Needs Go and a checkout of the PlumaSpec specification project beside this one, with its full git
history (not a shallow clone). `make` copies the schemas, the starter theme and the theme's history out of
it into the binary, so `go install ...@latest` cannot build this project on its own.

```bash
git clone https://github.com/PlumaCMS/spec.git PlumaSpec
git clone https://github.com/PlumaCMS/cli.git PlumaCLI
cd PlumaCLI
make build                 # copies schemas and starter files, builds ./pluma
make test
make check                 # validates the spec's example site
make build SPEC=/path/to/PlumaSpec
```

## Quick start

```bash
make install                              # puts pluma in your Go bin directory
pluma engine add /path/to/PlumaPHP          # once
pluma create site my-site --name "My Site" --description "What it is."
pluma link my-site http://localhost/my-site/public/
```

## Engines

`pluma` has no engine of its own. `serve <site> [port]`, `link <site> <url>` and
`build <site> <output>` are run by an engine you register, described by its `pluma-engine.json`.
With several registered, pick one: `pluma --lang=php build my-site my-deploy`. `build` validates
first, and `build --static` writes plain files for a static host. Registering an engine lets `pluma` run its commands, so add only engines you trust.

## Create

```bash
pluma create site my-site --name "My Site" --description "What it is." --author "Your Name" --engine php
cd my-site                                # --engine adds composer.json and runs composer install
pluma create engine php                      # the same for a site made without an engine
pluma create page /about/ --title "About" --nav
pluma create post "Hello World" --summary "The excerpt on the blog index"
pluma create post "Git Tips" --tag git --category Engineering --new-terms
pluma create collection docs --layout docs --group-by section
pluma create term "Getting Started" --taxonomy section --description "First steps"
pluma docs sync ../my-guides --split '##'   # docs articles from Markdown
pluma theme update --check          # what an update of the base theme would change
pluma validate
```

New files are never written over existing ones, and a URL that is already in use is refused.
Editing a JSON file keeps its key order and indentation; other spacing is normalized.
A new site's home page has its own hero, `content/heroes/home.html`.
The starter theme comes from the spec's example site. Put your own styles in
`public/assets/theme/custom.css` and scripts in `public/assets/js/custom.js`; no command changes an
existing site's theme.

Secrets go in `.env`, which new sites ignore in Git; `.env.example` lists what a deployment needs.
`site.json` belongs in Git and must hold no secrets. `validate` reports likely ones, a badly formed
`.env`, and `.env` files in `public/` or tracked by Git.

## Sitemap and robots.txt

```bash
pluma generate sitemap [--site my-site]
```

Writes `public/sitemap.xml` from a site that passes validation, using `PLUMA_SITE_URL` from `.env`. Drafts,
future-dated posts, `index: false` and pages with a canonical elsewhere are left out. Run it again
after content changes, including on the day a scheduled post goes public. A sitemap that `pluma`
did not write is kept unless you pass `--force`.

`pluma generate robots` writes `public/robots.txt`, pointing to the sitemap, the same way. The PHP
engine serves both live, so generate them only for static hosting or to override the engine.

## Use

```bash
pluma validate [--json] [directory]
```

Exit status: 0 passed, 1 failed, 2 could not run.

### Migrate a whole site

```bash
pluma migrate ~/www/example.com -o ~/www/example.new --name "Example"
```

Creates a new site and leaves the old one untouched. It expects `public/` and, if present,
`partials/`, and migrates:

- each PHP page under `public/`, with its title and description; content partials are included
- a heading block before `<main>` as the page's hero, and the old footer as a footer widget
- the Blogger blog, if there is one
- the old logo and action link as header fragments, and whether the menu was fixed in place
- the old blog's sidebar (index) and below-post widgets (single post) as widget areas, and its CSS classes mapped to the standard ones
- the classes and id of the old menu and footer, links to page sections, what followed the footer
  (such as a back-to-top button) and the current year
- `public/assets/`, the old layout's stylesheets (including web fonts from other sites) and local
  scripts, and menu links. When there are
  old stylesheets, a colorless `layout.css` replaces `theme.css`, so the site keeps its look

No PHP is run, `config.php` is never opened, and other PHP is removed rather than copied, since it
may hold secrets. The command lists what needs a person; expect forms, dynamic output and styling
to need work.

## Migrate a Blogger blog

```bash
pluma migrate blog --from path/to/public/blog --to path/to/site [--collection blog] [--dry-run]
```

The destination needs a `site.json` that defines the collection. The source is never changed,
PHP is never executed and existing files are never overwritten.

- Converts `articles/index.json` and each `.php` article to the Pluma CMS formats.
- Turns `SITE_URL` and `BASE_URL` at the start of an attribute into root-relative links. This
  assumes both point at the site root. Other PHP is left in place and reported.
- Declares each category and tag in `site.json`, merging ones that differ only in case.
- Copies referenced media to `public/assets/<collection>/YYYY/MM/` and rewrites the links.
- Does not write image `alt` text. Validation fails until you add it.

## What `validate` checks

| Area | Checks |
| ---- | ------ |
| Data | `site.json` and each collection's `index.json` against the schemas |
| One source of truth | Duplicate keys, repeated inherited values, URLs defined twice, unresolved navigation, footer and `related` links |
| Content | Missing, unlisted or doubly listed bodies; layout, script, style, server code, heading, `alt` and `pluma-` rules |
| Assets | `/assets/` references resolve under `public/`, and embedded local media uses them |
| Safety | Body paths and symlinks that leave the site; disallowed URL schemes in bodies |

## Limits

A pass means only that the checks above passed. Unchecked rules are tracked in `ROADMAP.md` in
the PlumaSpec specification project.

## Docs from Markdown

`pluma docs sync <folder>` builds a docs collection from the folder's `.md` files. Edit only the
Markdown and run it again. `--check` reports without writing, and exits 1 if the site is out of date.

| In the Markdown | In the collection |
| --- | --- |
| A file, or with `--split '##'` each heading of that level or higher | An article |
| A top-level folder, or a split file at the top | A section (the collection's `groupBy` term) |
| The first heading | The title |
| The first paragraph | The summary |
| Number prefixes (`01-install.md`); `README.md` comes first | Order |
| Links between `.md` files, and images beside them | Page links, and copies in `public/assets/<collection>/` |

Optional lines at the top of a file set what cannot be worked out: `slug`, `title`, `summary`,
`order` and `draft: true`. Set `slug` to keep an address when a file is renamed.

```
---
slug: install
---
```

Generated bodies start with a comment naming their source. Only articles with that comment are
updated or removed, so hand-written ones are safe. Use one Markdown folder for each collection, and
the same `--split` every time, since it decides the addresses.
