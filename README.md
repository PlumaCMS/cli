# LW CLI

Command line tool for LW CMS. It works from the specification and depends on no engine.

## Build

Needs Go and a checkout of the LWCMS specification project beside this one.

```bash
make build                 # copies the schemas, builds ./lw
make test
make check                 # validates the spec's example site
make build SPEC=/path/to/LWCMS
```

## Use

```bash
lw validate [--json] [directory]
```

Exit status: 0 passed, 1 failed, 2 could not run.

## What `validate` checks

| Area | Checks |
| ---- | ------ |
| Data | `site.json` and each collection's `index.json` against the schemas |
| One source of truth | Duplicate keys, repeated inherited values, URLs defined twice, unresolved navigation, footer and `related` links |
| Content | Missing, unlisted or doubly listed bodies; layout, script, style, server code, heading, `alt` and `lw-` rules |
| Safety | Body paths and symlinks that leave the site; disallowed URL schemes in bodies |

## Not yet checked

Markdown bodies, links inside bodies, referenced asset files, themes, rendered output,
HTTP behavior, secrets under `extensions`, and `specVersion` compatibility.
A pass means only that the checks above passed.
