#!/usr/bin/env python3
"""Build deterministic companion/engine slot archives and Ed25519-signed channel manifests.

Never writes archives directly into dist/*.tar.gz (reserved for release.yml's single
public installer archive); all channel outputs live under dist/channel/ by default.
"""
import argparse
import datetime
import gzip
import hashlib
import io
import json
import os
import pathlib
import re
import shutil
import subprocess
import tarfile
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[1]
COMPANION_BINS = [
    'u60-panel',
    'panel-control',
    'panel-ubus',
    'panel-wifi-crypto',
    'panel-relay',
    'panel-standby',
    'panel-web',
    'panel-web-control',
    'u60-esim',
]
RULE_META = {
    'cn-domain': ('cn-domain.mrs', 'cn-domain'),
    'foreign-domain': ('foreign-domain.mrs', 'foreign-domain'),
    'cn-ip': ('cn-ip.mrs', 'cn-ip'),
}


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    with path.open('rb') as f:
        while True:
            chunk = f.read(131072)
            if not chunk:
                break
            h.update(chunk)
    return h.hexdigest()


def run_manifest_tool(subargs: list[str], go_bin: str) -> str:
    env = os.environ.copy()
    cmd = [go_bin, 'run', '.', '--manifest-tool'] + subargs
    proc = subprocess.run(
        cmd,
        cwd=ROOT / 'web' / 'controller',
        env=env,
        text=True,
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        raise RuntimeError(f'manifest-tool failed ({proc.returncode}): {proc.stderr.strip() or proc.stdout.strip()}')
    return proc.stdout.strip()


def deterministic_tar_gz(src_dir: pathlib.Path, out_archive: pathlib.Path) -> tuple[int, str]:
    out_archive.parent.mkdir(parents=True, exist_ok=True)
    with out_archive.open('wb') as raw:
        with gzip.GzipFile(fileobj=raw, filename='', mode='wb', mtime=0) as gz:
            with tarfile.open(fileobj=gz, mode='w') as tar:
                for p in sorted(src_dir.rglob('*')):
                    if p.is_symlink():
                        raise ValueError(f'Refusing symlink in slot archive: {p}')
                    if not p.is_file():
                        continue
                    rel = p.relative_to(src_dir).as_posix()
                    info = tar.gettarinfo(str(p), arcname=rel)
                    info.uid = info.gid = 0
                    info.uname = info.gname = ''
                    info.mtime = 0
                    info.mode = 0o700 if (p.stat().st_mode & 0o111) else 0o644
                    with p.open('rb') as stream:
                        tar.addfile(info, stream)
    return out_archive.stat().st_size, sha256_file(out_archive)


def build_companion_slot_archive(
    build_dir: pathlib.Path,
    version: str,
    out_archive: pathlib.Path,
    trust_roots_path: pathlib.Path | None = None,
) -> tuple[int, str]:
    with tempfile.TemporaryDirectory(prefix='u60-comp-slot-') as td:
        stage = pathlib.Path(td)
        for sub in ('bin', 'scripts', 'web-extension', 'clash-ui'):
            (stage / sub).mkdir(parents=True, exist_ok=True)

        for name in COMPANION_BINS:
            src = build_dir / name
            if not src.is_file():
                raise FileNotFoundError(f'Missing compiled companion binary: {src}')
            dst = stage / 'bin' / name
            shutil.copyfile(src, dst)
            dst.chmod(0o700)

        for sh in sorted((ROOT / 'panel').glob('*.sh')):
            if sh.name.endswith('-init.sh'):
                continue
            dst = stage / 'scripts' / sh.name
            shutil.copyfile(sh, dst)
            dst.chmod(0o700)

        for sh_name in ('setup-clash.sh', 'setup-tailscale.sh'):
            dst = stage / 'scripts' / sh_name
            shutil.copyfile(ROOT / 'scripts' / 'portable' / sh_name, dst)
            dst.chmod(0o700)

        mount_dst = stage / 'scripts' / 'web-mount.sh'
        shutil.copyfile(ROOT / 'web' / 'factory' / 'mount.sh', mount_dst)
        mount_dst.chmod(0o700)

        web_ext = stage / 'web-extension'
        for local, remote in [
            ('u60-web-advanced.js', 'js/u60-web-advanced.js'),
            ('u60-web-esim.js', 'js/u60-web-esim.js'),
            ('u60-enhanced.js', 'js/auth/u60-enhanced.js'),
            ('u60-web-model.js', 'js/u60-web-model.js'),
            ('u60-enhanced.html', 'tmpl/auth/u60-enhanced.html'),
        ]:
            dst = web_ext / remote
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / 'web' / 'factory' / local, dst)
            dst.chmod(0o644)

        for vendor_file in ('jsQR.js', 'jsQR-LICENSE.txt'):
            dst = web_ext / 'js' / vendor_file
            shutil.copyfile(ROOT / 'web' / 'vendor' / vendor_file, dst)
            dst.chmod(0o644)

        for meta_file in ('update-trust-roots.json', 'factory-web.sha256', 'factory-web-B31.sha256'):
            dst = stage / 'meta' / meta_file
            dst.parent.mkdir(parents=True, exist_ok=True)
            src_meta = (
                trust_roots_path
                if (meta_file == 'update-trust-roots.json' and trust_roots_path and trust_roots_path.is_file())
                else (ROOT / 'packaging' / meta_file)
            )
            shutil.copyfile(src_meta, dst)
            dst.chmod(0o644)

        shutil.copytree(ROOT / 'ui', stage / 'clash-ui' / 'ui')
        shutil.copyfile(
            ROOT / 'scripts' / 'portable' / 'config.example.yaml',
            stage / 'clash-ui' / 'config.example.yaml',
        )

        manifest_lines = []
        for f in sorted(stage.rglob('*')):
            if f.is_file() and f.name != 'SHA256SUMS':
                manifest_lines.append(f'{sha256_file(f)}  {f.relative_to(stage).as_posix()}\n')
        (stage / 'SHA256SUMS').write_text(''.join(manifest_lines), encoding='utf-8')
        return deterministic_tar_gz(stage, out_archive)


def build_lpac_slot_archive(lpac_bin: pathlib.Path, out_archive: pathlib.Path) -> tuple[int, str]:
    with tempfile.TemporaryDirectory(prefix='u60-lpac-slot-') as td:
        stage = pathlib.Path(td)
        (stage / 'bin').mkdir(parents=True, exist_ok=True)
        dst = stage / 'bin' / 'lpac'
        shutil.copyfile(lpac_bin, dst)
        dst.chmod(0o700)
        (stage / 'SHA256SUMS').write_text(f'{sha256_file(dst)}  bin/lpac\n', encoding='utf-8')
        return deterministic_tar_gz(stage, out_archive)


def parse_version_from_url(key: str, url: str) -> str:
    if key == 'mihomo':
        m = re.search(r'/(v[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9._-]*)/', url)
        return m.group(1).lstrip('v') if m else '1.19.31'
    if key == 'tailscale':
        m = re.search(r'tailscale_([0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9._-]*)_arm64', url)
        return m.group(1) if m else '1.102.4'
    m = re.search(r'/([0-9a-f]{40})/', url)
    return m.group(1)[:12] if m else '20261012'


def git_rev(arg: str) -> str:
    proc = subprocess.run(
        ['git', 'rev-parse', arg],
        cwd=ROOT,
        text=True,
        capture_output=True,
        check=False,
    )
    val = proc.stdout.strip()
    return val if proc.returncode == 0 and re.fullmatch(r'[0-9a-f]{40}', val) else ''


def git_clean() -> bool:
    proc = subprocess.run(
        ['git', 'status', '--porcelain'],
        cwd=ROOT,
        text=True,
        capture_output=True,
        check=False,
    )
    return proc.returncode == 0 and proc.stdout.strip() == ''


def main() -> int:
    go_default = shutil.which('go') or '/opt/homebrew/bin/go'
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--go-bin', default=go_default, help='Go compiler binary path')
    p.add_argument('--init-key', nargs='?', const=True, default=False, help='Generate Ed25519 keypair and update trust roots')
    p.add_argument('--key-id', default='u60-release-root-2026-v1', help='Ed25519 signing key identifier')
    p.add_argument('--private-key', '--signing-key', dest='private_key', type=pathlib.Path, default=os.environ.get('U60_UPDATE_SIGNING_KEY_FILE') or None)
    p.add_argument('--trust-roots', type=pathlib.Path, default=ROOT / 'packaging' / 'update-trust-roots.json')
    p.add_argument('--promote-from', type=pathlib.Path, help='Promote a verified canary manifest to stable')
    p.add_argument('--channel', choices=('stable', 'canary'), default='canary')
    p.add_argument('--version', help='Companion semantic version (defaults to product-version.json)')
    p.add_argument('--release-tag', help='Release tag (defaults to v<version>)')
    p.add_argument('--notes', default='', help='Release notes summary for UI')
    p.add_argument('--build-dir', type=pathlib.Path, default=ROOT / 'build')
    p.add_argument('--lpac-bin', type=pathlib.Path, default=ROOT / 'build' / 'lpac' / 'lpac')
    p.add_argument('--deps-cache-dir', type=pathlib.Path, help='Directory containing pre-fetched dependency files for exact size calculation')
    p.add_argument('--artifact-sizes-json', type=pathlib.Path, default=ROOT / 'packaging' / 'artifact-sizes.json', help='Optional JSON map of dependency key -> size_bytes')
    p.add_argument('--public-archive', type=pathlib.Path, help='Public u60-pro-enhanced-*.tar.gz to record archive_sha256')
    p.add_argument('--fallback-release-url', default='', help='Optional HTTPS base URL for companion/lpac release assets')
    p.add_argument('--include-dirty-git-identity', action='store_true', help='Include HEAD commit/tree even when git working tree is dirty (tests only)')
    p.add_argument('--out-dir', '--output-dir', dest='out_dir', type=pathlib.Path, default=ROOT / 'dist' / 'channel')
    args = p.parse_args()

    out_dir = args.out_dir.resolve()
    if args.private_key:
        args.private_key = args.private_key.resolve()
    if args.trust_roots:
        args.trust_roots = args.trust_roots.resolve()
    if args.promote_from:
        args.promote_from = args.promote_from.resolve()
    if args.public_archive:
        args.public_archive = args.public_archive.resolve()
    if out_dir == (ROOT / 'dist').resolve():
        p.error('--out-dir must be a subdirectory such as dist/channel to preserve release.yml single-archive invariant')

    if args.init_key:
        priv_out = pathlib.Path(args.init_key).resolve() if isinstance(args.init_key, str) else args.private_key
        if not priv_out:
            p.error('--init-key requires <output-path> or --private-key <output-path>')
        run_manifest_tool(
            [
                'keygen',
                '--key-id',
                args.key_id,
                '--private-out',
                str(priv_out),
                '--trust-out',
                str(args.trust_roots),
            ],
            args.go_bin,
        )
        canonical_trust = (ROOT / 'packaging' / 'update-trust-roots.json').resolve()
        if args.trust_roots == canonical_trust:
            shutil.copyfile(args.trust_roots, ROOT / 'web' / 'controller' / 'update-trust-roots.json')
        print(f'Generated keypair ({args.key_id}) and synced trust roots.')
        return 0

    now = datetime.datetime.now(datetime.timezone.utc)
    published_at = now.strftime('%Y-%m-%dT%H:%M:%SZ')
    stamp = now.strftime('%Y%m%d-%H%M%S')

    if args.promote_from:
        if not args.private_key:
            p.error('--promote-from requires --private-key')
        run_manifest_tool(
            [
                'verify',
                '--trust-roots',
                str(args.trust_roots),
                '--manifest',
                str(args.promote_from),
            ],
            args.go_bin,
        )
        src_doc = json.loads(args.promote_from.read_text(encoding='utf-8'))
        payload = src_doc['payload']
        old_snap = payload['snapshot_id']
        payload['channel'] = 'stable'
        payload['promoted_from'] = old_snap
        payload['published_at'] = published_at
        payload['snapshot_id'] = f"stable-{stamp}-{payload['companion']['version']}"
        out_dir.mkdir(parents=True, exist_ok=True)
        unsigned_path = out_dir / 'payload-stable.unsigned.json'
        signed_path = out_dir / 'manifest-stable.json'
        unsigned_path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
        run_manifest_tool(
            [
                'sign',
                '--private-key',
                str(args.private_key),
                '--payload',
                str(unsigned_path),
                '--out',
                str(signed_path),
            ],
            args.go_bin,
        )
        run_manifest_tool(
            [
                'verify',
                '--trust-roots',
                str(args.trust_roots),
                '--manifest',
                str(signed_path),
                '--variant',
                'B31',
            ],
            args.go_bin,
        )
        print(str(signed_path))
        return 0

    prod_ver = args.version or json.loads((ROOT / 'product-version.json').read_text(encoding='utf-8'))['version']
    release_tag = args.release_tag or f'v{prod_ver}'
    comp_rel_path = f'/u60/companion/{prod_ver}/u60-companion-slot-{prod_ver}-arm64.tar.gz'
    comp_out = out_dir / comp_rel_path.removeprefix('/u60/')
    comp_size, comp_sha = build_companion_slot_archive(args.build_dir, prod_ver, comp_out, args.trust_roots)

    size_map = {}
    if args.artifact_sizes_json and args.artifact_sizes_json.is_file():
        size_map = json.loads(args.artifact_sizes_json.read_text(encoding='utf-8'))

    deps = json.loads((ROOT / 'packaging' / 'dependencies.json').read_text(encoding='utf-8'))

    def resolve_dep_size(dep_key: str, spec: dict) -> int:
        if dep_key in size_map and int(size_map[dep_key]) > 0:
            return int(size_map[dep_key])
        if args.deps_cache_dir:
            for candidate_name in (dep_key, pathlib.PurePosixPath(spec['url']).name):
                cand = args.deps_cache_dir / candidate_name
                if cand.is_file() and sha256_file(cand) == spec['sha256']:
                    return cand.stat().st_size
        raise ValueError(
            f"Exact byte size required for dependency '{dep_key}'; pass --deps-cache-dir or --artifact-sizes-json"
        )

    mh_spec = deps['mihomo']
    mh_ver = parse_version_from_url('mihomo', mh_spec['url'])
    mh_size = resolve_dep_size('mihomo', mh_spec)

    ts_spec = deps['tailscale']
    ts_ver = parse_version_from_url('tailscale', ts_spec['url'])
    ts_size = resolve_dep_size('tailscale', ts_spec)

    engines = {
        'mihomo': {
            'version': mh_ver,
            'format': 'gzip',
            'binaries': ['mihomo'],
            'archive_path': f'/u60/engines/mihomo/{mh_ver}/mihomo-linux-arm64-v{mh_ver}.gz',
            'fallback_urls': [mh_spec['url']],
            'size_bytes': mh_size,
            'sha256': mh_spec['sha256'],
        },
        'tailscale': {
            'version': ts_ver,
            'format': 'tailscale-tgz',
            'binaries': ['tailscale', 'tailscaled'],
            'archive_path': f'/u60/engines/tailscale/{ts_ver}/tailscale_{ts_ver}_arm64.tgz',
            'fallback_urls': [ts_spec['url']],
            'size_bytes': ts_size,
            'sha256': ts_spec['sha256'],
        },
    }

    if args.lpac_bin and args.lpac_bin.is_file():
        lpac_ver = 'c2fcf5e4'
        lpac_rel = f'/u60/engines/lpac/{lpac_ver}/lpac-slot-{lpac_ver}-arm64.tar.gz'
        lpac_out = out_dir / lpac_rel.removeprefix('/u60/')
        lpac_size, lpac_sha = build_lpac_slot_archive(args.lpac_bin, lpac_out)
        lpac_entry = {
            'version': lpac_ver,
            'format': 'tar.gz',
            'binaries': ['lpac'],
            'archive_path': lpac_rel,
            'size_bytes': lpac_size,
            'sha256': lpac_sha,
        }
        if args.fallback_release_url:
            lpac_entry['fallback_urls'] = [args.fallback_release_url.rstrip('/') + '/' + lpac_out.name]
        engines['lpac'] = lpac_entry

    rule_items = {}
    rule_bundle_ver = parse_version_from_url('cn-domain', deps['cn-domain']['url'])
    for rkey, (fname, prov) in RULE_META.items():
        rspec = deps[rkey]
        rsize = resolve_dep_size(rkey, rspec)
        rule_items[rkey] = {
            'file_name': fname,
            'provider_name': prov,
            'archive_path': f'/u60/rules/{rule_bundle_ver}/{fname}',
            'fallback_urls': [rspec['url']],
            'size_bytes': rsize,
            'sha256': rspec['sha256'],
        }

    boot_sha = sha256_file(ROOT / 'scripts' / 'portable' / 'portable-boot.sh')
    companion_entry = {
        'version': prod_ver,
        'release_tag': release_tag,
        'min_boot_abi': 1,
        'archive_path': comp_rel_path,
        'size_bytes': comp_size,
        'sha256': comp_sha,
    }
    if args.fallback_release_url:
        companion_entry['fallback_urls'] = [args.fallback_release_url.rstrip('/') + '/' + comp_out.name]
    if git_clean() or args.include_dirty_git_identity:
        commit_sha = git_rev('HEAD')
        tree_sha = git_rev('HEAD^{tree}')
        if commit_sha:
            companion_entry['source_commit'] = commit_sha
        if tree_sha:
            companion_entry['source_tree'] = tree_sha
    elif args.public_archive:
        print('Warning: dirty working tree; omitting source_commit/source_tree from manifest.', flush=True)
    if args.public_archive and args.public_archive.is_file():
        companion_entry['public_archive_sha256'] = sha256_file(args.public_archive)
    if args.notes:
        companion_entry['notes'] = args.notes

    payload = {
        'schema': 'u60_channel_manifest.v1',
        'channel': args.channel,
        'snapshot_id': f'{args.channel}-{stamp}-{prod_ver}',
        'published_at': published_at,
        'min_boot_abi': 1,
        'supported_firmwares': {
            'B28': {
                'firmware_version': 'BD_FLYMODEMMU5250V1.0.0B28',
                'kernel': '5.15.185-perf',
            },
            'B31': {
                'firmware_version': 'BD_CNMU5250V1.0.0B31',
                'kernel': '5.15.194-perf',
            },
        },
        'boot_shim': {
            'abi': 1,
            'boot_fingerprint': f'sha256:{boot_sha}',
        },
        'companion': companion_entry,
        'engines': engines,
        'rules': {
            'bundle_version': rule_bundle_ver,
            'items': rule_items,
        },
    }

    out_dir.mkdir(parents=True, exist_ok=True)
    unsigned_path = out_dir / f'payload-{args.channel}.unsigned.json'
    unsigned_path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')

    if args.private_key:
        signed_path = out_dir / f'manifest-{args.channel}.json'
        run_manifest_tool(
            [
                'sign',
                '--private-key',
                str(args.private_key),
                '--payload',
                str(unsigned_path),
                '--out',
                str(signed_path),
            ],
            args.go_bin,
        )
        run_manifest_tool(
            [
                'verify',
                '--trust-roots',
                str(args.trust_roots),
                '--manifest',
                str(signed_path),
                '--variant',
                'B31',
            ],
            args.go_bin,
        )
        print(str(signed_path))
    else:
        print(str(unsigned_path))
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
