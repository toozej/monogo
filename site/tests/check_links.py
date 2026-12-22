#!/usr/bin/env python3
"""Check the static Pages artifact at its production URL prefix."""

import sys
from collections import Counter
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import unquote, urljoin, urlsplit

ORIGIN = "https://toozej.github.io"
PREFIX = "/monogo/"
REPO = Path(__file__).resolve().parents[2]


class Document(HTMLParser):
    def __init__(self, filename):
        super().__init__()
        self.ids = Counter()
        self.links = []
        self.feed(filename.read_text(encoding="utf-8"))

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if "id" in attrs:
            self.ids[attrs["id"]] += 1
        for attribute in ("href", "src"):
            if attrs.get(attribute):
                self.links.append(attrs[attribute])


def check(root):
    documents = {file: Document(file) for file in root.rglob("*.html")}
    errors = []
    count = 0
    for filename, document in documents.items():
        relative = filename.relative_to(root).as_posix()
        url = ORIGIN + PREFIX + relative.removesuffix("index.html")
        for anchor, occurrences in document.ids.items():
            if occurrences > 1:
                errors.append(f"{relative}: duplicate id {anchor}")
        for link in document.links:
            count += 1
            target = urlsplit(urljoin(url, link))
            if target.netloc == "github.com":
                # Check generated source links against the checkout. This also
                # verifies links to source that a pull request adds or moves.
                for kind in ("tree", "blob"):
                    prefix = f"/toozej/monogo/{kind}/main/"
                    if target.path.startswith(prefix):
                        source = REPO / unquote(target.path.removeprefix(prefix))
                        if not (
                            source.is_dir() if kind == "tree" else source.is_file()
                        ):
                            errors.append(
                                f"{relative}: missing repository source {link}"
                            )
                continue
            if target.netloc != urlsplit(ORIGIN).netloc:
                continue  # Third-party URLs in Go comments are external references.
            if not target.path.startswith(PREFIX):
                errors.append(f"{relative}: link escapes project prefix {link}")
                continue
            dest = root / unquote(target.path.removeprefix(PREFIX))
            if dest.is_dir():
                dest /= "index.html"
            if not dest.is_file():
                errors.append(f"{relative}: missing target {link}")
            elif (
                target.fragment
                and dest in documents
                and unquote(target.fragment) not in documents[dest].ids
            ):
                errors.append(f"{relative}: missing fragment {link}")

    # Check coverage against the source tree as well as link integrity.
    apps = sorted(REPO.glob("apps/*/app.yaml"))
    for config in apps:
        app = config.parent.relative_to(REPO)
        for filename in (
            root / "docs" / app / "index.html",
            root / "assets" / "avatars" / f"{app.name}.png",
        ):
            if not filename.is_file():
                errors.append(f"Missing app asset or documentation: {filename}")
    for source_root in [config.parent for config in apps] + [REPO / "pkg"]:
        for file in source_root.rglob("*.go"):
            folder = file.parent.relative_to(REPO)
            if any(
                part.startswith((".", "_")) or part in ("vendor", "testdata")
                for part in folder.parts
            ):
                continue
            if file.name.endswith("_test.go") or file.name.startswith((".", "_")):
                continue
            if not (root / "docs" / folder / "index.html").is_file():
                errors.append(f"Missing package documentation: {folder}")
    if (
        root / "index.html" not in documents
        or root / "docs/index.html" not in documents
    ):
        errors.append("Missing home or documentation index")
    print(f"Checked {len(documents)} HTML pages and {count} link and asset references.")
    if errors:
        print("\n".join(sorted(set(errors))), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(check(Path(sys.argv[1]).resolve()))
