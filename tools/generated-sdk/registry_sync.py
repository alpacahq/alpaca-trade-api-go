#!/usr/bin/env python3
"""Check or update the generated conformance command's embedded registry."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import tempfile
from pathlib import Path
from typing import Any

CANONICAL = Path("tools/generated-sdk/inventory/spec-to-generated.json")
EMBEDDED = Path(
    "cmd/alpaca-generated-client-conformance/internal/registry/spec-to-generated.json"
)
REGISTRY_SOURCE = Path(
    "cmd/alpaca-generated-client-conformance/internal/registry/registry.go"
)
GENERATION_MANIFEST = Path("tools/generated-sdk/evidence/generation.json")
SPECS = {
    "trading": Path("tools/generated-sdk/specs/trading.openapi.json"),
    "market_data": Path("tools/generated-sdk/specs/market-data.openapi.json"),
}
GENERATED = {
    "trading": Path("internal/generated/trading"),
    "market_data": Path("internal/generated/marketdata"),
}
PROTOCOL_APIS = {
    "trading": "trading",
    "market_data": "data",
}
HTTP_METHODS = {"delete", "get", "head", "options", "patch", "post", "put", "trace"}
REVIEWED_SSE = {
    ("trading", "subscribeToActivitiesSSE"),
    ("market_data", "SubscribeToCorporateActionsEventsSSE"),
}
BUILDER = re.compile(
    r"func \(a \*(?P<service>[A-Za-z0-9_]+APIService)\) "
    r"(?P<method>[A-Za-z0-9_]+)\(ctx context\.Context"
)
INVENTORY_DIGEST = re.compile(
    rb'(?m)^(\s*InventorySHA256\s*=\s*")[0-9a-f]{64}(")$'
)
REGISTRY_DIGEST = re.compile(
    rb'(?m)^(\s*RegistrySHA256\s*=\s*")[0-9a-f]{64}(")$'
)
TRADING_SPEC_VERSION = re.compile(
    rb'(?m)^(\s*TradingSpecVersion\s*=\s*")[^"]+(")$'
)
MARKET_DATA_SPEC_VERSION = re.compile(
    rb'(?m)^(\s*MarketDataSpecVersion\s*=\s*")[^"]+(")$'
)


def check(repo: Path) -> None:
    canonical = (repo / CANONICAL).read_bytes()
    embedded = (repo / EMBEDDED).read_bytes()
    if not canonical:
        raise ValueError(f"canonical registry is empty: {CANONICAL}")
    spec_versions = validate_registry(repo, canonical)
    if embedded != canonical:
        raise ValueError(
            f"{EMBEDDED} differs from canonical registry {CANONICAL}; "
            "run make generated-sdk-registry-update"
        )
    source = (repo / REGISTRY_SOURCE).read_bytes()
    if not source_has_constant(source, INVENTORY_DIGEST, digest(canonical)):
        raise ValueError(
            f"{REGISTRY_SOURCE} has a stale InventorySHA256; "
            "run make generated-sdk-registry-update"
        )
    if not source_has_constant(source, REGISTRY_DIGEST, registry_digest(canonical)):
        raise ValueError(
            f"{REGISTRY_SOURCE} has a stale RegistrySHA256; "
            "run make generated-sdk-registry-update"
        )
    if not source_has_constant(source, TRADING_SPEC_VERSION, spec_versions["trading"]):
        raise ValueError(
            f"{REGISTRY_SOURCE} has a stale TradingSpecVersion; "
            "run make generated-sdk-registry-update"
        )
    if not source_has_constant(
        source, MARKET_DATA_SPEC_VERSION, spec_versions["market_data"]
    ):
        raise ValueError(
            f"{REGISTRY_SOURCE} has a stale MarketDataSpecVersion; "
            "run make generated-sdk-registry-update"
        )


def validate_registry(repo: Path, raw: bytes) -> dict[str, str]:
    try:
        registry = json.loads(raw)
    except json.JSONDecodeError as error:
        raise ValueError(f"invalid canonical registry JSON: {error}") from error
    if registry.get("schema_version") != 1:
        raise ValueError("canonical registry schema_version must be 1")
    operations = registry.get("operations")
    if not isinstance(operations, list):
        raise ValueError("canonical registry operations must be an array")

    generation = (repo / GENERATION_MANIFEST).read_bytes()
    if registry.get("generation_manifest_sha256") != digest(generation):
        raise ValueError("canonical registry generation manifest digest is stale")

    specification_digests = registry.get("specification_sha256")
    if not isinstance(specification_digests, dict):
        raise ValueError("canonical registry specification_sha256 must be an object")

    inventory_by_key: dict[tuple[str, str], dict[str, Any]] = {}
    for operation in operations:
        if not isinstance(operation, dict):
            raise ValueError("canonical registry operation must be an object")
        key = (operation.get("api"), operation.get("operation_id"))
        if not all(isinstance(value, str) and value for value in key):
            raise ValueError(f"canonical registry operation has invalid identity: {key}")
        if key in inventory_by_key:
            raise ValueError(f"duplicate canonical registry operation: {key}")
        inventory_by_key[key] = operation

    specification_by_key: dict[tuple[str, str], tuple[str, str]] = {}
    spec_versions: dict[str, str] = {}
    sse_operations: set[tuple[str, str]] = set()
    for api, relative in SPECS.items():
        spec_raw = (repo / relative).read_bytes()
        if specification_digests.get(api) != digest(spec_raw):
            raise ValueError(f"{api} specification digest is stale")
        specification = json.loads(spec_raw)
        info = specification.get("info")
        version = info.get("version") if isinstance(info, dict) else None
        if not isinstance(version, str) or not version or any(
            ch in version for ch in ('"', "\\", "\n", "\r")
        ):
            raise ValueError(f"{api} specification info.version is missing or invalid")
        spec_versions[api] = version
        for path, path_item in specification.get("paths", {}).items():
            if not isinstance(path_item, dict):
                continue
            for method, operation in path_item.items():
                if method.lower() not in HTTP_METHODS or not isinstance(operation, dict):
                    continue
                operation_id = operation.get("operationId")
                if not isinstance(operation_id, str) or not operation_id:
                    raise ValueError(f"{api} {method.upper()} {path} has no operationId")
                key = (api, operation_id)
                if key in specification_by_key:
                    raise ValueError(f"duplicate specification operationId: {key}")
                specification_by_key[key] = (method.upper(), path)
                if has_event_stream(operation.get("responses")):
                    sse_operations.add(key)

    if set(inventory_by_key) != set(specification_by_key):
        raise ValueError(
            "canonical registry operation set differs from pinned specifications: "
            f"missing={sorted(set(specification_by_key) - set(inventory_by_key))}, "
            f"extra={sorted(set(inventory_by_key) - set(specification_by_key))}"
        )
    for key, operation in inventory_by_key.items():
        if (operation.get("method"), operation.get("path")) != specification_by_key[key]:
            raise ValueError(f"canonical registry method/path differs for {key}")
    if sse_operations != REVIEWED_SSE:
        raise ValueError(
            f"specification-derived SSE set is {sorted(sse_operations)}, "
            f"want {sorted(REVIEWED_SSE)}"
        )

    inventory_methods = {
        (operation["api"], operation.get("service"), operation.get("builder_method"))
        for operation in operations
    }
    generated_methods: set[tuple[str, str, str]] = set()
    for api, directory in GENERATED.items():
        for source in sorted((repo / directory).glob("api_*.go")):
            for match in BUILDER.finditer(source.read_text(encoding="utf-8")):
                generated_methods.add((api, match.group("service"), match.group("method")))
    if inventory_methods != generated_methods:
        raise ValueError(
            "canonical registry generated builder set differs from generated sources: "
            f"missing={sorted(generated_methods - inventory_methods)}, "
            f"extra={sorted(inventory_methods - generated_methods)}"
        )
    return spec_versions


def has_event_stream(value: Any) -> bool:
    if isinstance(value, dict):
        return "text/event-stream" in value or any(
            has_event_stream(item) for item in value.values()
        )
    if isinstance(value, list):
        return any(has_event_stream(item) for item in value)
    return False


def digest(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def registry_digest(raw: bytes) -> str:
    registry = json.loads(raw)
    operations = []
    for source in registry["operations"]:
        api = PROTOCOL_APIS.get(source["api"])
        if api is None:
            raise ValueError(f'unknown canonical registry api: {source["api"]!r}')
        operation = {
            "api": api,
            "operation_id": source["operation_id"],
            "method": source["method"],
            "path": source["path"],
            "service": source["service"],
            "builder_method": source["builder_method"],
            "execute_method": source["execute_method"],
        }
        parameters = [
            {
                "name": parameter["name"],
                "in": parameter["in"],
                "required": parameter["required"],
                "public_binding": parameter["public_binding"],
                "binding_type": parameter["binding_type"],
            }
            for parameter in (source["parameters"] or [])
        ]
        if parameters:
            operation["parameters"] = parameters
        bodies = source["bodies"] or []
        if len(bodies) > 1:
            raise ValueError(
                f'{source["operation_id"]} has more than one request body'
            )
        if bodies:
            operation["body"] = {
                "required": bodies[0]["required"],
                "public_binding": bodies[0]["public_binding"],
            }
        operation["applicable"] = True
        if (source["api"], source["operation_id"]) in REVIEWED_SSE:
            operation["applicable"] = False
            operation["decision_id"] = "ADR6"
            operation["reason"] = (
                "generated streaming execution is excluded by reviewed ADR6"
            )
        operations.append(operation)
    operations.sort(key=lambda item: (item["api"], item["operation_id"]))
    canonical = json.dumps(
        operations,
        ensure_ascii=False,
        separators=(",", ":"),
    ).encode()
    return digest(canonical)


def source_has_constant(source: bytes, pattern: re.Pattern[bytes], expected: str) -> bool:
    match = pattern.search(source)
    return (
        match is not None
        and match.group(0) == match.group(1) + expected.encode() + match.group(2)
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


def update(repo: Path) -> None:
    canonical = repo / CANONICAL
    embedded = repo / EMBEDDED
    raw = canonical.read_bytes()
    if not raw:
        raise ValueError(f"canonical registry is empty: {CANONICAL}")
    spec_versions = validate_registry(repo, raw)
    source_path = repo / REGISTRY_SOURCE
    source = source_path.read_bytes()
    updated_source = replace_source_constant(
        source, INVENTORY_DIGEST, digest(raw), "InventorySHA256"
    )
    updated_source = replace_source_constant(
        updated_source, REGISTRY_DIGEST, registry_digest(raw), "RegistrySHA256"
    )
    updated_source = replace_source_constant(
        updated_source,
        TRADING_SPEC_VERSION,
        spec_versions["trading"],
        "TradingSpecVersion",
    )
    updated_source = replace_source_constant(
        updated_source,
        MARKET_DATA_SPEC_VERSION,
        spec_versions["market_data"],
        "MarketDataSpecVersion",
    )
    atomic_write_bytes(embedded, raw)
    atomic_write_bytes(source_path, updated_source)


def replace_source_constant(
    source: bytes,
    pattern: re.Pattern[bytes],
    expected: str,
    name: str,
) -> bytes:
    def _replace(match: re.Match[bytes]) -> bytes:
        return match.group(1) + expected.encode() + match.group(2)

    updated, replacements = pattern.subn(_replace, source)
    if replacements != 1:
        raise ValueError(f"{REGISTRY_SOURCE} must contain exactly one {name} constant")
    return updated


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--update", action="store_true")
    parser.add_argument("--repo-root", type=Path, default=Path.cwd())
    args = parser.parse_args()
    repo = args.repo_root.resolve()
    try:
        if args.update:
            update(repo)
            print(f"updated {EMBEDDED} from {CANONICAL}")
        else:
            check(repo)
            print(f"{EMBEDDED} matches canonical registry {CANONICAL}")
    except (OSError, ValueError) as error:
        print(error)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
