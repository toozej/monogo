#!/usr/bin/env python3
"""Install the latest stable GitHub release of each selected app."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import tarfile
import tempfile
import zipfile
from contextlib import contextmanager
from pathlib import Path

REPO = "toozej/monogo"
# The release workflow builds Linux packages for amd64, including CGO builds.
IMAGES = {
    "debian": ("debian:stable-slim", "_amd64.deb"),
    "fedora": ("fedora:latest", ".x86_64.rpm"),
    "ubuntu": ("ubuntu:latest", "_amd64.deb"),
    "alma": ("almalinux:9", ".x86_64.rpm"),
    "rocky": ("rockylinux/rockylinux:9", ".x86_64.rpm"),
    "arch": ("archlinux:latest", "_Linux_x86_64.tar.gz"),
    "alpine": ("alpine:latest", "_x86_64.apk"),
    "nix": ("nixos/nix:latest", "_Linux_x86_64.tar.gz"),
    "bazzite": ("ghcr.io/ublue-os/bazzite:stable", ".x86_64.rpm"),
}
NATIVE = {"macos": "_Darwin_all.tar.gz", "windows": "_Windows_x86_64.zip"}


def latest_releases():
    tags = subprocess.check_output(
        [
            "gh",
            "api",
            "--paginate",
            f"repos/{REPO}/releases?per_page=100",
            "--jq",
            ".[] | select(.draft == false and .prerelease == false) | .tag_name",
        ],
        text=True,
    )
    releases = {}
    for tag in tags.splitlines():
        match = re.fullmatch(r"apps/([\w.-]+)/v(\d+)\.(\d+)\.(\d+)", tag)
        if match:
            app = match[1]
            version = tuple(map(int, match.groups()[1:]))
            if app not in releases or version > releases[app][0]:
                releases[app] = (version, tag)
    return releases


def verified_asset(directory, tag, suffix):
    def download(name):
        url = f"https://github.com/{REPO}/releases/download/{tag}/{name}"
        subprocess.run(
            ["curl", "-fsSL", "--retry", "3", "-o", name, url],
            cwd=directory,
            check=True,
        )

    download("checksums.txt")
    download("checksums.txt.sigstore.json")
    subprocess.run(
        [
            "cosign",
            "verify-blob",
            "--bundle",
            "checksums.txt.sigstore.json",
            "--certificate-identity",
            f"https://github.com/{REPO}/.github/workflows/release.yaml@refs/tags/{tag}",
            "--certificate-oidc-issuer",
            "https://token.actions.githubusercontent.com",
            "checksums.txt",
        ],
        cwd=directory,
        check=True,
    )

    matches = []
    for line in (directory / "checksums.txt").read_text().splitlines():
        digest, name = line.split(maxsplit=1)
        if name.endswith(suffix):
            matches.append((digest, name))
    if len(matches) != 1 or not re.fullmatch(r"[\w.-]+", matches[0][1]):
        raise ValueError(f"Expected one file with the suffix {suffix} in checksums.txt")
    digest, name = matches[0]
    download(name)
    asset = directory / name
    if hashlib.sha256(asset.read_bytes()).hexdigest() != digest:
        raise ValueError(f"The SHA-256 digest does not match for {name}")
    return asset


def install_native(asset, binary, app):
    # Install only the executable from the verified archive.
    bindir = asset.parent / "bin"
    bindir.mkdir()
    if asset.suffix == ".zip":
        binary += ".exe"
        with zipfile.ZipFile(asset) as archive:
            data = archive.read(binary)
    else:
        with tarfile.open(asset) as archive:
            # GoReleaser can name the universal macOS executable after the project.
            name = binary if binary in archive.getnames() else app
            member = archive.getmember(name)
            if not member.isfile():
                raise ValueError(f"Expected a regular file for {name} in {asset.name}")
            data = archive.extractfile(member).read()
    path = bindir / binary
    path.write_bytes(data)
    path.chmod(0o755)
    return str(path)


@contextmanager
def docker_image(target):
    if target in NATIVE:
        yield None
        return

    image = IMAGES[target][0]
    if target != "bazzite":
        yield image
        return

    # Bazzite has 256 layers. Docker overlay2 accepts only 128 lower layers.
    # Merge the filesystem once. Omit kernel and desktop assets to save runner space.
    pipeline = """
        docker run --rm --platform linux/amd64 gcr.io/go-containerregistry/crane:v0.20.3 \
            export --platform linux/amd64 "$1" - |
        docker run --rm -i --platform linux/amd64 --tmpfs /rootfs:size=5g archlinux:latest sh -ec '
            cd /rootfs
            bsdtar -xf - --include bin --include lib --include lib64 --include etc --include var \
                --include usr/bin --include usr/lib64 --exclude "usr/lib64/*/*" \
                --include usr/lib/rpm --include usr/lib/sysimage --include usr/lib/os-release \
                --include usr/share/rpm --include usr/share/crypto-policies --include usr/share/pki \
                --include usr/share/dnf5 --include tmp
            bsdtar -cf - .
        ' |
        gzip -1 | docker import --platform linux/amd64 -
    """
    imported = subprocess.run(
        ["bash", "-o", "pipefail", "-c", pipeline, "bazzite", image],
        check=False,
        stdout=subprocess.PIPE,
        text=True,
    )
    image_id = imported.stdout.strip()
    try:
        imported.check_returncode()
        yield image_id
    finally:
        # Docker can import a partial filesystem if the exporter stops early.
        if image_id:
            subprocess.run(["docker", "image", "rm", image_id], check=True)


def test_release(target, app, tag, directory, image):
    config = Path("apps", app, "app.yaml").read_text()
    match = re.search(r'^binary:\s*"?([\w.-]+)"?', config, re.MULTILINE)
    if not match:
        raise ValueError(f"Check the binary field in apps/{app}/app.yaml")
    binary = match[1]
    if target in NATIVE:
        asset = verified_asset(directory, tag, NATIVE[target])
        executable = install_native(asset, binary, app)
        env = os.environ.copy()
        env.pop("GH_TOKEN", None)
        env.pop("GITHUB_TOKEN", None)
        version = subprocess.check_output(
            [executable, "version"], text=True, env=env, timeout=30
        )
        help_text = subprocess.check_output(
            [executable, "--help"], text=True, env=env, timeout=30
        )
    else:
        asset = verified_asset(directory, tag, IMAGES[target][1])
        command = [
            "docker",
            "run",
            "--rm",
            "-i",
            "--platform",
            "linux/amd64",
            "--entrypoint",
            "/bin/sh",
            "-v",
            f"{directory}:/release:ro",
            image,
            "-s",
            "--",
            target,
            asset.name,
            binary,
            tag.split("/")[-1][1:],
        ]
        with open("scripts/install-package.sh", "rb") as script:
            result = subprocess.run(
                command, check=False, stdin=script, stdout=subprocess.PIPE, text=True
            )
        if result.returncode:
            print(result.stdout.replace("\0", "\n"), file=sys.stderr)
            result.check_returncode()
        version, help_text = result.stdout.split("\0")
    check_output(binary, tag, version, help_text)


def check_output(binary, tag, version, help_text):
    print(version, help_text, sep="\n")
    info = json.loads(version)
    if not isinstance(info, dict) or info.get("Version") != tag.split("/")[-1]:
        raise ValueError(f"{binary} reported the wrong version")
    if not re.search(
        rf"Usage:\s+{re.escape(binary)}(?:\s|$)", help_text
    ) or not re.search(r"^\s+version\s+", help_text, re.MULTILINE):
        raise ValueError(f"{binary} returned incomplete help text")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--os", choices=[*IMAGES, *NATIVE])
    configured = sorted(p.parent.name for p in Path("apps").glob("*/app.yaml"))
    parser.add_argument("--app", choices=configured)
    args = parser.parse_args()
    releases = latest_releases()
    apps = [args.app] if args.app else [app for app in configured if app in releases]
    if not apps or (args.app and args.app not in releases):
        sys.exit("GitHub returned no stable releases for the selected apps.")
    failed = []
    for target in [args.os] if args.os else IMAGES:
        with docker_image(target) as image:
            for app in apps:
                tag = releases[app][1]
                print(f"Testing {tag} on {target}", flush=True)
                try:
                    with tempfile.TemporaryDirectory() as tmp:
                        test_release(target, app, tag, Path(tmp), image)
                except (
                    KeyError,
                    OSError,
                    ValueError,
                    subprocess.SubprocessError,
                ) as error:
                    print(f"{target} {tag} failed. {error}", file=sys.stderr)
                    failed.append(f"{target}/{app}")
    if failed:
        sys.exit("Failed tests: " + ", ".join(failed))


if __name__ == "__main__":
    main()
