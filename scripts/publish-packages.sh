#!/usr/bin/env bash
set -euo pipefail

app=${1:?Specify an app}
tag=${2:?Specify a version tag}
binary=$(awk '$1 == "binary:" {print $2}' "apps/$app/app.yaml")
name=${binary,,}
dist=dist/$app

if [[ ${3:-} == macports ]]; then
	archive="${app}_Darwin_all.tar.gz"
	if [[ ! -f "$dist/$archive" ]]; then
		echo "This build has no universal Mac archive."
		exit 0
	fi
	description=$(awk '/^description:/ {sub(/^description: */, ""); print}' "apps/$app/app.yaml")
	mkdir -p "$dist/macports"
	cat > "$dist/macports/Portfile" <<PORT
PortSystem 1.0
name $name
version ${tag#v}
categories devel
license GPL-3
maintainers nomaintainer
description {$description}
long_description \$description
homepage https://github.com/toozej/monogo
master_sites https://github.com/toozej/monogo/releases/download/apps/$app/$tag/
dist_subdir \$name/\$version
distname ${app}_Darwin_all
checksums sha256 $(sha256sum "$dist/$archive" | cut -d' ' -f1) size $(wc -c < "$dist/$archive")
extract.mkdir yes
use_configure no
build {}
destroot {
    xinstall -m 755 \$worksrcpath/$binary \$destroot\$prefix/bin/$binary
}
PORT
	exit 0
fi

publish() {
	bash "$(dirname "$0")/publish-package-file.sh" "$1" "$2" "$3" \
		"Update $app to $tag" toozej toozej@users.noreply.github.com
}

if [[ -n ${PACKAGES_TOKEN:-} ]]; then
	export GH_TOKEN=$PACKAGES_TOKEN
	gh auth setup-git
	publish https://github.com/toozej/nix-packages.git "$(find "$dist" -name '*.nix' -print -quit)" "$name.nix"
	if [[ -f "$dist/macports/Portfile" ]]; then
		publish https://github.com/toozej/macports.git "$dist/macports/Portfile" "devel/$name/Portfile"
	fi
fi
