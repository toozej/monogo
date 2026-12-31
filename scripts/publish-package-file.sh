#!/usr/bin/env bash
# Publish one rendered file to the default branch of a package repository.
set -euo pipefail

remote=${1:?Specify a remote}
source_file=${2:?Specify the rendered file}
target=${3:?Specify a repository-relative path}
message=${4:?Specify a commit message}
author=${5:?Specify a commit author}
email=${6:?Specify a commit email}

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
max_attempts=5

for ((attempt = 1; attempt <= max_attempts; attempt++)); do
	# A fresh shallow clone includes the other releases that won the last push.
	repo="$scratch/$attempt"
	git clone --depth 1 "$remote" "$repo"
	current=$(git -C "$repo" ls-tree HEAD -- "$target")
	install -D -m644 "$source_file" "$repo/$target"
	git -C "$repo" add -- "$target"
	if git -C "$repo" diff --cached --quiet -- "$target"; then
		echo "$target is already up to date."
		exit 0
	fi
	if (( attempt == 1 )); then
		original=$current
	elif [[ "$current" != "$original" ]]; then
		echo "Another release changed $target. Check its version before publishing." >&2
		exit 1
	fi

	git -C "$repo" -c user.name="$author" -c user.email="$email" commit -m "$message"
	if LC_ALL=C git -C "$repo" push --porcelain origin HEAD >"$scratch/push.log" 2>&1; then
		echo "Published $target."
		exit 0
	fi
	cat "$scratch/push.log" >&2
	# A concurrent push can advance the branch before Git advertises it
	# or while the server updates the ref. Retry only these stale-tip errors.
	if (( attempt == max_attempts )) || ! grep -Eq '\[rejected\] \((fetch first|non-fast-forward)\)|cannot lock ref .*is at [[:xdigit:]]+ but expected [[:xdigit:]]+' "$scratch/push.log"; then
		exit 1
	fi
	echo "Remote branch advanced. Retry $((attempt + 1)) of $max_attempts for $target." >&2
	sleep "$((RANDOM % (1 << attempt))).$((RANDOM % 1000))"
done
