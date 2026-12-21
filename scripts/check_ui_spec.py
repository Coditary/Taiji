#!/usr/bin/env python3
"""Validate ui-spec/*.yaml structure, target paths, component links, and TUI test_ids."""

from __future__ import annotations

import pathlib
import re
import sys
import yaml

REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent
SPEC_DIR = REPO_ROOT / "ui-spec"
TUI_TEST_IDS = REPO_ROOT / "taiji-tui" / "src" / "ui_test_ids.hpp"


def extract_tui_test_ids() -> set[str]:
    if not TUI_TEST_IDS.exists():
        return set()
    text = TUI_TEST_IDS.read_text(encoding="utf-8")
    return set(re.findall(r'k[A-Za-z0-9_]+\s*=\s*"([^"]+)"', text))


def collect_component_refs(node, refs: list[str]) -> None:
    if isinstance(node, dict):
        comp = node.get("component")
        if isinstance(comp, str):
            refs.append(comp.split("#", 1)[0])
        for v in node.values():
            collect_component_refs(v, refs)
    elif isinstance(node, list):
        for item in node:
            collect_component_refs(item, refs)


def collect_test_ids(node, out: set[str]) -> None:
    if isinstance(node, dict):
        tid = node.get("test_id")
        if isinstance(tid, str) and tid.strip():
            out.add(tid.strip())
        for v in node.values():
            collect_test_ids(v, out)
    elif isinstance(node, list):
        for item in node:
            collect_test_ids(item, out)


def validate_targets(spec_path: pathlib.Path, data: dict, errors: list[str]) -> None:
    targets = data.get("targets")
    if not isinstance(targets, dict):
        return
    for kind in ("tui", "web"):
        val = targets.get(kind)
        paths = [val] if isinstance(val, str) else val if isinstance(val, list) else []
        for rel in paths:
            if not (REPO_ROOT / rel).exists():
                errors.append(f"{spec_path.relative_to(REPO_ROOT)}: missing {kind} target {rel}")


def main() -> int:
    if not SPEC_DIR.exists():
        print("ERROR: ui-spec/ directory not found", file=sys.stderr)
        return 1

    yaml_files = sorted(SPEC_DIR.rglob("*.yaml"))
    if not yaml_files:
        print("ERROR: no YAML files found in ui-spec/", file=sys.stderr)
        return 1

    errors: list[str] = []
    spec_test_ids: set[str] = set()

    for yf in yaml_files:
        try:
            data = yaml.safe_load(yf.read_text(encoding="utf-8"))
        except Exception as exc:
            errors.append(f"{yf.relative_to(REPO_ROOT)}: YAML parse error: {exc}")
            continue
        if not isinstance(data, dict):
            errors.append(f"{yf.relative_to(REPO_ROOT)}: root must be a YAML mapping")
            continue
        if "version" not in data or "id" not in data:
            errors.append(f"{yf.relative_to(REPO_ROOT)}: missing required 'version' or 'id'")

        validate_targets(yf, data, errors)

        refs: list[str] = []
        collect_component_refs(data, refs)
        for ref in refs:
            if not (SPEC_DIR / ref).exists():
                errors.append(f"{yf.relative_to(REPO_ROOT)}: broken component ref '{ref}'")

        collect_test_ids(data, spec_test_ids)

    tui_ids = extract_tui_test_ids()
    # Report TUI test_ids covered vs any spec-only web IDs (informational, not fatal)
    matched = sorted(spec_test_ids & tui_ids)

    if errors:
        for err in errors:
            print(f"ERROR: {err}", file=sys.stderr)
        return 1

    print(
        f"ui-spec OK: {len(yaml_files)} files valid, "
        f"{len(spec_test_ids)} test_ids declared ({len(matched)} matched in ui_test_ids.hpp)."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
