#!/usr/bin/env python3
"""Check the required extensions, tasks, and features for the dev container."""

import json
import re
import sys
from collections.abc import Collection
from pathlib import Path

CONFIG_PATH = Path(".devcontainer/devcontainer.json")
REQUIRED_EXTENSIONS = (
    "golang.go",
    "ms-azuretools.vscode-docker",
    "github.vscode-github-actions",
    "redhat.vscode-yaml",
    "ms-vscode.makefile-tools",
)
REQUIRED_TASKS = ("build", "test", "run")
REQUIRED_FEATURES = (
    "ghcr.io/devcontainers/features/docker-in-docker:4",
    "ghcr.io/devcontainers/features/node:2",
    "ghcr.io/devcontainers/features/python:1",
)

# Match strings before comments to preserve comment markers in strings.
JSONC_TOKEN = re.compile(r'("(?:\\.|[^"\\])*")|//[^\r\n]*|/\*[\s\S]*?\*/')


def object_field(config: dict, key: str) -> dict:
    value = config.get(key, {})
    if not isinstance(value, dict):
        raise TypeError(f"Use a JSON object for '{key}'.")
    return value


def check_required(
    label: str, required: tuple[str, ...], configured: Collection[str]
) -> None:
    missing = [name for name in required if name not in configured]
    if missing:
        raise ValueError(f"The configuration lacks {label} ({', '.join(missing)}).")


def validate(config: object) -> None:
    if not isinstance(config, dict):
        raise TypeError("Use a JSON object for the dev container configuration.")

    vscode = object_field(object_field(config, "customizations"), "vscode")
    extensions = vscode.get("extensions", [])
    if not isinstance(extensions, list) or not all(
        isinstance(extension, str) for extension in extensions
    ):
        raise TypeError("Use a list of strings for VS Code extensions.")
    check_required(
        "required extensions", REQUIRED_EXTENSIONS, {ext.lower() for ext in extensions}
    )

    tasks = object_field(config, "tasks")
    if not all(isinstance(command, str) for command in tasks.values()):
        raise TypeError("Use strings for dev container task commands.")
    check_required(
        "required tasks",
        REQUIRED_TASKS,
        {name for name, command in tasks.items() if command},
    )

    features = object_field(config, "features")
    if any(
        options is not None and not isinstance(options, (dict, list))
        for options in features.values()
    ):
        raise TypeError("Use objects for dev container feature options.")
    check_required("required features", REQUIRED_FEATURES, features)


def invalid_constant(value: str) -> None:
    raise ValueError(f"JSON does not support the value {value}.")


def main() -> int:
    path = Path(__file__).resolve().parents[1] / CONFIG_PATH
    try:
        content = path.read_text(encoding="utf-8")
        # Keep line and column numbers for JSON parser errors.
        content = JSONC_TOKEN.sub(
            lambda match: match[1] or re.sub(r"[^\r\n]", " ", match[0]), content
        )
        validate(json.loads(content, parse_constant=invalid_constant))
    except (OSError, TypeError, ValueError) as error:
        print(f"{CONFIG_PATH}: {error}", file=sys.stderr)
        return 1

    print(f"{CONFIG_PATH} contains all required extensions, tasks, and features.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
