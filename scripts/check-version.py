#!/usr/bin/env python3
"""Check that release artifacts agree with the canonical VERSION file."""

import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
VERSION = (ROOT / "VERSION").read_text(encoding="utf-8").strip()
errors = []


def fail(message):
    errors.append(message)


def check_json(relative):
    path = ROOT / relative
    try:
        document = json.loads(path.read_text(encoding="utf-8"))
        actual = document["info"]["version"]
    except (OSError, ValueError, KeyError, TypeError) as error:
        fail(f"{relative}: cannot read info.version: {error}")
        return
    if actual != VERSION:
        fail(f"{relative}: info.version is {actual!r}, want {VERSION!r}")


def check_chart():
    relative = "deploy/helm/nsfw-sherlock/Chart.yaml"
    text = (ROOT / relative).read_text(encoding="utf-8")
    match = re.search(r"(?m)^appVersion:\s*[\"']?([^\"'\r\n]+)", text)
    if not match:
        fail(f"{relative}: appVersion is missing")
    elif match.group(1).strip() != VERSION:
        fail(f"{relative}: appVersion is {match.group(1).strip()!r}, want {VERSION!r}")


def check_example(relative):
    text = (ROOT / relative).read_text(encoding="utf-8")
    if f"v{VERSION}" not in text:
        fail(f"{relative}: no example or command references v{VERSION}")


if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", VERSION):
    fail(f"VERSION: expected X.Y.Z, got {VERSION!r}")

check_json("web/openapi.json")
check_json("postman/nsfw-sherlock.postman_collection.json")
check_chart()
for name in (
    "Readme.md",
    "DOCKERHUB.md",
    "RELEASING.md",
    "deploy/helm/nsfw-sherlock/values.yaml",
):
    check_example(name)

if errors:
    for error in errors:
        print(f"version check: {error}", file=sys.stderr)
    sys.exit(1)
print(f"version metadata OK: {VERSION}")
