#!/bin/sh
# Lists the hash of every version of the base theme files in the spec's history, so that
# `pluma theme update` can tell an old, untouched file from an edited one. Trailing blank
# lines are ignored. A migrated site's tokens.css has no dark values, so that form counts too.
cd "$1" || exit 1
for name in theme.css tokens.css menu.js scheme.js; do
	file="examples/basic/public/assets/theme/$name"
	for commit in $(git log --format=%H -- "$file" 2>/dev/null); do
		text="$(git show "$commit:$file" 2>/dev/null)" || continue
		printf '%s %s\n' "$(printf '%s' "$text" | shasum -a 256 | cut -d' ' -f1)" "$name"
		if [ "$name" = tokens.css ]; then
			light="$(printf '%s\n' "$text" | sed '/^\/\* Dark values\./,$d')"
			printf '%s %s\n' "$(printf '%s' "$light" | shasum -a 256 | cut -d' ' -f1)" "$name"
		fi
	done
done
