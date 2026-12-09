#!/usr/bin/env python3
"""Synchronize or verify (--check) version parity across u60-pro-companion surfaces."""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys

SEMVER_RE = re.compile(r"^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$")


def compute_content_digest(connector_root: Path, paths: list[str]) -> str:
    digest = hashlib.sha256()
    for relative in paths:
        body = (connector_root / relative).read_bytes()
        encoded = relative.encode("utf-8")
        digest.update(len(encoded).to_bytes(8, "big"))
        digest.update(encoded)
        digest.update(len(body).to_bytes(8, "big"))
        digest.update(body)
    return f"sha256:{digest.hexdigest()}"


def _sync_json_version(path: Path, version: str, check_only: bool, drifts: list[str], label: str) -> None:
    orig_text = path.read_text(encoding="utf-8")
    data = json.loads(orig_text)
    changed = False
    if data.get("version") != version:
        data["version"] = version
        changed = True
    rendered = json.dumps(data, indent=2, ensure_ascii=False) + "\n"
    if changed or rendered != orig_text:
        if check_only and changed:
            drifts.append(f"{label}: version drifted from {version}")
        elif not check_only:
            path.write_text(rendered, encoding="utf-8")


def sync_or_check(root: Path, check_only: bool = False) -> list[str]:
    drifts: list[str] = []
    pv_path = root / "product-version.json"
    pv = json.loads(pv_path.read_text(encoding="utf-8"))
    version = str(pv.get("version", "")).strip()
    if not SEMVER_RE.fullmatch(version):
        drifts.append(f"product-version.json: invalid version={version!r}")
        return drifts

    cargo_toml_path = root / "esim-agent" / "Cargo.toml"
    cargo_orig = cargo_toml_path.read_text(encoding="utf-8")
    cargo_updated, count = re.subn(
        r'(?m)^(version\s*=\s*")([^"]+)(")\s*$',
        rf"\g<1>{version}\3",
        cargo_orig,
        count=1,
    )
    if count != 1:
        drifts.append('esim-agent/Cargo.toml: missing version = "..." line')
    elif cargo_updated != cargo_orig:
        if check_only:
            drifts.append(f"esim-agent/Cargo.toml: version drifted from {version}")
        else:
            cargo_toml_path.write_text(cargo_updated, encoding="utf-8")

    cargo_lock_path = root / "esim-agent" / "Cargo.lock"
    if cargo_lock_path.is_file():
        lock_orig = cargo_lock_path.read_text(encoding="utf-8")
        lock_updated, lock_count = re.subn(
            r'(name\s*=\s*"u60-esim"\r?\nversion\s*=\s*")([^"]+)(")',
            rf"\g<1>{version}\3",
            lock_orig,
            count=1,
        )
        if lock_count != 1:
            drifts.append("esim-agent/Cargo.lock: missing u60-esim package entry")
        elif lock_updated != lock_orig:
            if check_only:
                drifts.append(f"esim-agent/Cargo.lock: u60-esim version drifted from {version}")
            else:
                cargo_lock_path.write_text(lock_updated, encoding="utf-8")

    connector_root = root / "integrations" / "opl-u60-connector"
    plugin_json = connector_root / "plugin.json"
    codex_plugin_json = connector_root / ".codex-plugin" / "plugin.json"
    _sync_json_version(
        plugin_json, version, check_only, drifts, "integrations/opl-u60-connector/plugin.json"
    )
    _sync_json_version(
        codex_plugin_json,
        version,
        check_only,
        drifts,
        "integrations/opl-u60-connector/.codex-plugin/plugin.json",
    )

    opl_pkg_path = connector_root / "opl-package.json"
    opl_orig_text = opl_pkg_path.read_text(encoding="utf-8")
    opl_data = json.loads(opl_orig_text)
    lock_obj = opl_data.get("content_lock")
    if not isinstance(lock_obj, dict) or not isinstance(lock_obj.get("paths"), list):
        drifts.append("integrations/opl-u60-connector/opl-package.json: missing content_lock.paths")
        return drifts

    # When checking, compute expected digest against simulated updated plugin files if check_only,
    # or actual disk files so content_lock drift is caught independently too.
    actual_digest = compute_content_digest(connector_root, list(lock_obj["paths"]))
    pkg_version_mismatch = opl_data.get("version") != version
    digest_mismatch = lock_obj.get("digest") != actual_digest

    if check_only:
        if pkg_version_mismatch:
            drifts.append(
                f"integrations/opl-u60-connector/opl-package.json: version drifted from {version}"
            )
        if digest_mismatch:
            drifts.append(
                "integrations/opl-u60-connector/opl-package.json: content_lock.digest mismatch"
            )
    else:
        if pkg_version_mismatch or digest_mismatch:
            opl_data["version"] = version
            lock_obj["digest"] = actual_digest
            opl_pkg_path.write_text(
                json.dumps(opl_data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
            )

    return drifts


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--check", action="store_true", help="Verify version parity without writing"
    )
    parser.add_argument(
        "--root", type=Path, default=Path(__file__).resolve().parents[1]
    )
    args = parser.parse_args(argv)
    drifts = sync_or_check(args.root.resolve(), check_only=args.check)
    if drifts:
        for item in drifts:
            print(f"[version-drift] {item}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
