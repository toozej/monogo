#!/usr/bin/env bash
# Exercise the publishers against local Git repositories without credentials.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_GLOBAL="$tmp/gitconfig" GIT_CONFIG_NOSYSTEM=1 GIT_ALLOW_PROTOCOL=file
export GIT_AUTHOR_NAME=Tester GIT_AUTHOR_EMAIL=test@example.org
export GIT_COMMITTER_NAME=Tester GIT_COMMITTER_EMAIL=test@example.org
export REAL_GIT RIVAL="$tmp/rival" PUSHES="$tmp/pushes"
REAL_GIT=$(command -v git)
cd "$tmp"
git init -q -b main "$RIVAL"
echo baseline > "$RIVAL/pkg.nix"
git -C "$RIVAL" add pkg.nix
git -C "$RIVAL" commit -qm baseline
git clone -q --bare "$RIVAL" origin.git
git -C "$RIVAL" remote add origin "$tmp/origin.git"

# Insert a real competing push after the publisher commits but before it pushes.
mkdir bin
cat > bin/git <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
if [[ $1 == -C && $3 == push ]]; then
	echo push >> "$PUSHES"
	case "$RACE" in
		unrelated|identical|conflict)
			if [[ $(wc -l < "$PUSHES") -eq 1 ]]; then
				case "$RACE" in
					unrelated) echo other > "$RIVAL/other.nix" ;;
					identical) echo rendered > "$RIVAL/pkg.nix" ;;
					conflict) echo newer > "$RIVAL/pkg.nix" ;;
				esac
				"$REAL_GIT" -C "$RIVAL" add .
				"$REAL_GIT" -C "$RIVAL" commit -qm competing
				"$REAL_GIT" -C "$RIVAL" push -q origin HEAD
			fi
			;;
		locked) echo "remote: cannot lock ref 'refs/heads/main': is at abc123 but expected def456" >&2; exit 1 ;;
		denied) echo 'permission denied' >&2; exit 1 ;;
	esac
fi
exec "$REAL_GIT" "$@"
MOCK
printf '#!/usr/bin/env bash\nexit 0\n' > bin/sleep
chmod +x bin/*
export PATH="$tmp/bin:$PATH"
remote="file://$tmp/origin.git"
export RACE
publish() {
	RACE=$1
	: > "$PUSHES"
	echo "$2" > rendered
	bash "$root/scripts/publish-package-file.sh" "$remote" rendered pkg.nix "Publish $2" Tester test@example.org
}

publish unrelated rendered
test "$(wc -l < "$PUSHES")" -eq 2
test "$(git --git-dir=origin.git show HEAD:other.nix)" = other
test "$(git --git-dir=origin.git show HEAD:pkg.nix)" = rendered
publish unrelated rendered
test ! -s "$PUSHES"

git -C "$RIVAL" pull -q --ff-only origin main
if publish conflict stale; then
	echo "Overwrote a concurrent package update" >&2
	exit 1
fi
test "$(git --git-dir=origin.git show HEAD:pkg.nix)" = newer
test "$(wc -l < "$PUSHES")" -eq 1
publish identical rendered
test "$(wc -l < "$PUSHES")" -eq 1

if publish denied changed; then
	echo "Accepted a permission error" >&2
	exit 1
fi
test "$(wc -l < "$PUSHES")" -eq 1
if publish locked changed; then
	echo "Accepted an exhausted retry budget" >&2
	exit 1
fi
test "$(wc -l < "$PUSHES")" -eq 5
# Run both release scripts with their normal paths and local remotes.
RACE=none
mkdir -p apps/sample dist/sample/{macports,homebrew/Casks}
echo 'binary: Sample' > apps/sample/app.yaml
echo nix > dist/sample/sample.nix
echo port > dist/sample/macports/Portfile
echo cask > dist/sample/homebrew/Casks/sample.rb
printf '#!/usr/bin/env bash\nexit 0\n' > bin/gh
chmod +x bin/gh
for repo in nix-packages macports homebrew-tap; do
	git clone -q --bare origin.git "$repo.git"
done
git config --global "url.file://$tmp/nix-packages.git.insteadOf" https://github.com/toozej/nix-packages.git
git config --global "url.file://$tmp/macports.git.insteadOf" https://github.com/toozej/macports.git
git config --global "url.file://$tmp/homebrew-tap.git.insteadOf" https://x-access-token:fixture@github.com/toozej/homebrew-tap.git
PACKAGES_TOKEN=fixture bash "$root/scripts/publish-packages.sh" sample v1.0.0
TAP_GITHUB_TOKEN=fixture bash "$root/scripts/publish-homebrew-cask.sh" sample dist/sample v1.0.0
test "$(git --git-dir=nix-packages.git show HEAD:sample.nix)" = nix
test "$(git --git-dir=macports.git show HEAD:devel/sample/Portfile)" = port
test "$(git --git-dir=homebrew-tap.git show HEAD:Casks/sample.rb)" = cask
echo 'Package publish tests passed.'
