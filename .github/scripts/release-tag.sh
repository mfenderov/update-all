#!/usr/bin/env bash
set -euo pipefail

stable_tag='^v(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$'

stable_tags() {
  git tag --list --sort=-version:refname "$@" | awk -v pattern="$stable_tag" '$0 ~ pattern'
}

exact=$(stable_tags --points-at HEAD | sed -n '1p')
if [[ -n $exact ]]; then
  printf '%s\n' "$exact"
  exit 0
fi

latest=$(stable_tags | sed -n '1p')
if [[ -z $latest ]] || git merge-base --is-ancestor "$latest" HEAD; then
  next=$(cog bump --auto --dry-run 2>/dev/null || true)
  if ! [[ $next =~ $stable_tag ]]; then
    next=$(cog bump --patch --dry-run)
  fi
else
  patch=${latest##*.}
  next="${latest%.*}.$((patch + 1))"
fi

if ! [[ $next =~ $stable_tag ]]; then
  printf 'Cocogitto did not return a stable release version: %s\n' "$next" >&2
  exit 1
fi

if [[ -n $latest ]]; then
  latest_major=${latest#v}; latest_major=${latest_major%%.*}
  next_major=${next#v}; next_major=${next_major%%.*}
  if [[ $next_major != "$latest_major" ]]; then
    printf 'major release %s requires a manual tag and Go module path update (latest is %s)\n' "$next" "$latest" >&2
    exit 1
  fi
fi

git tag "$next" HEAD
printf '%s\n' "$next"
