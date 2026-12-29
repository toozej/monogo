#!/bin/sh
# Docker runs this script as root in a disposable container.
set -eu
target=$1
asset=/release/$2
binary=$3
version=$4

install_package() {
	case "$target" in
	debian|ubuntu)
		export DEBIAN_FRONTEND=noninteractive
		apt-get update
		apt-get install -y --no-install-recommends "$asset"
		dpkg-query -S "/usr/bin/$binary"
		;;
	fedora|alma|rocky)
		dnf install -y --setopt=install_weak_deps=False "$asset"
		rpm -qf "/usr/bin/$binary"
		;;
	bazzite)
		# The reduced Bazzite image omits DNF5 plugins, including systemd-inhibit.
		dnf5 --no-plugins install -y --setopt=install_weak_deps=False "$asset"
		rpm -qf "/usr/bin/$binary"
		;;
	alpine)
		# Cosign authenticates the local APK through the release checksum.
		apk add --no-cache git
		apk add --no-network --allow-untrusted "$asset"
		apk info --who-owns "/usr/bin/$binary"
		;;
	arch)
		# AUR publication is disabled. Package the verified executable for pacman.
		mkdir -p /tmp/pkg/usr/bin
		cd /tmp/pkg
		tar -xzf "$asset" -C usr/bin "$binary"
		cat > .PKGINFO <<EOF
pkgname = ${binary}-bin
pkgver = ${version}-1
arch = x86_64
EOF
		bsdtar -czf /tmp/app.pkg.tar.gz .PKGINFO usr
		pacman -U --noconfirm /tmp/app.pkg.tar.gz
		pacman -Qo "/usr/bin/$binary"
		;;
	nix)
		mkdir -p /tmp/package/bin
		tar -xzf "$asset" -C /tmp/package/bin "$binary"
		store=$(nix-store --add /tmp/package)
		nix-env -i "$store"
		export PATH="$HOME/.nix-profile/bin:$PATH"
		test "$(readlink -f "$(command -v "$binary")")" = "$store/bin/$binary"
		;;
	*) exit 1 ;;
	esac
}

# Keep package manager logs separate from the two CLI responses.
install_package >&2
"$binary" version
printf '\000'
"$binary" --help
