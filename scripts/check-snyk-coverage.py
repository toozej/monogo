"""Match Snyk Open Source reports to the apps in the shared Go module."""

import json
import subprocess
from pathlib import Path


def main() -> None:
    reports = json.loads(Path("snyk.json").read_text())
    if isinstance(reports, dict):
        reports = [reports]
    scanned = set()
    for report in reports:
        if report.get("error") or "vulnerabilities" not in report:
            raise SystemExit("Snyk returned an incomplete project report.")
        target = Path(report.get("displayTargetFile") or report["targetFile"])
        if target.is_absolute():
            target = target.relative_to("/github/workspace")
        scanned.add(target)

    # Snyk resolves the root Go module with go list ./... on Linux.
    packages = subprocess.check_output(
        ["go", "list", "-f", "{{.Dir}}", "./..."], text=True
    )
    package_dirs = {Path(line) for line in packages.splitlines()}
    apps = sorted(path.parent for path in Path("apps").glob("*/app.yaml"))
    if not apps:
        raise SystemExit("No app manifests found.")

    required = {Path("go.mod")}
    for app in apps:
        if app.resolve() not in package_dirs:
            raise SystemExit(f"The root Go scan does not include {app}.")
        if (app / "package.json").exists():
            required.add(app / "package-lock.json")
    if missing := required - scanned:
        raise SystemExit(
            "Missing Snyk reports for " + ", ".join(map(str, sorted(missing)))
        )

    print(f"## Snyk Open Source coverage for {len(apps)} apps\n")
    print("GitHub Code Scanning groups findings by dependency manifest.\n")
    print("| App | Scanned manifests |")
    print("| --- | --- |")
    for app in apps:
        manifests = sorted(
            path for path in scanned if path == Path("go.mod") or app in path.parents
        )
        links = ", ".join(f"`{path}`" for path in manifests)
        print(f"| {app.name} | {links} |")


if __name__ == "__main__":
    main()
