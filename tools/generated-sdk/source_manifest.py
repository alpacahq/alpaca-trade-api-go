#!/usr/bin/env python3
"""Build or verify the generated conformance command source manifest."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import tempfile
from pathlib import Path

MANIFEST = Path("tools/generated-sdk/source-manifest.json")
ROOTS = (
    Path("cmd/alpaca-generated-client-conformance"),
    Path("internal/generated/trading"),
    Path("internal/generated/marketdata"),
)
FILES = (
    Path("cmd/alpaca-generated-client-conformance/internal/registry/spec-to-generated.json"),
    Path("tools/generated-sdk/inventory/spec-to-generated.json"),
    Path("tools/generated-sdk/specs/provenance.json"),
    Path("tools/generated-sdk/specs/trading.openapi.json"),
    Path("tools/generated-sdk/specs/market-data.openapi.json"),
)


def atomic_write_bytes(path: Path, data: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(
        dir=path.parent,
        prefix=f".{path.name}.",
        suffix=".tmp",
    )
    tmp_path = Path(tmp_name)
    try:
        with os.fdopen(fd, "wb") as handle:
            handle.write(data)
            handle.flush()
            os.fsync(handle.fileno())
        os.chmod(tmp_path, 0o644)
        os.replace(tmp_path, path)
    except BaseException:
        try:
            tmp_path.unlink(missing_ok=True)
        except OSError:
            pass
        raise


def build(repo: Path) -> bytes:
    paths = set(FILES)
    for root in ROOTS:
        absolute_root = repo / root
        if not absolute_root.is_dir() or absolute_root.is_symlink():
            raise ValueError(f"required source root is missing or invalid: {root}")
        for path in absolute_root.rglob("*"):
            if path.is_symlink():
                raise ValueError(f"source manifest does not allow symlinks: {path.relative_to(repo)}")
            if path.is_file():
                paths.add(path.relative_to(repo))
    for path in paths:
        absolute = repo / path
        if not absolute.is_file() or absolute.is_symlink():
            raise ValueError(f"required source file is missing or invalid: {path}")
    paths.discard(MANIFEST)
    records = []
    tree = hashlib.sha256()
    for path in sorted(paths, key=lambda item: item.as_posix()):
        raw = (repo / path).read_bytes()
        digest = hashlib.sha256(raw).hexdigest()
        name = path.as_posix()
        records.append({"path": name, "size": len(raw), "sha256": digest})
        tree.update(name.encode())
        tree.update(b"\0")
        tree.update(digest.encode())
        tree.update(b"\n")
    payload = {
        "schema_version": 1,
        "status": "current",
        "policy": "exact generated conformance command build inputs",
        "tree_sha256": tree.hexdigest(),
        "files": records,
    }
    return (json.dumps(payload, indent=2, sort_keys=True) + "\n").encode()


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--update", action="store_true")
    parser.add_argument("--repo-root", type=Path, default=Path.cwd())
    args = parser.parse_args()
    repo = args.repo_root.resolve()
    try:
        expected = build(repo)
    except (OSError, ValueError) as error:
        print(error)
        return 1
    path = repo / MANIFEST
    if args.update:
        try:
            atomic_write_bytes(path, expected)
        except OSError as error:
            print(error)
            return 1
        print(f"updated {MANIFEST}")
        return 0
    if not path.is_file() or path.read_bytes() != expected:
        print(f"{MANIFEST} is stale; run 'make generated-sdk-source-manifest-update'")
        return 1
    print(f"{MANIFEST} is current")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
