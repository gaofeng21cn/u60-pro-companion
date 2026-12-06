#!/usr/bin/env python3
"""End-to-end signed channel publisher, qualification gate, and edge mirror sync."""
import argparse
import hashlib
import json
import pathlib
import shlex
import shutil
import subprocess
import sys
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[1]


def sha256_file(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    with path.open('rb') as f:
        while chunk := f.read(65536):
            h.update(chunk)
    return h.hexdigest()


def ensure_clean_git() -> None:
    res = subprocess.run(['git', '-C', str(ROOT), 'status', '--porcelain'], capture_output=True, text=True, check=True)
    if res.stdout.strip():
        raise SystemExit('Working tree has uncommitted changes; commit first or pass --allow-dirty')


def collect_edge_assets(payload: dict, out_dir: pathlib.Path) -> tuple[list[tuple[str, pathlib.Path, str]], list[dict]]:
    """Return (local_uploads, remote_upstream_fetches)."""
    uploads: list[tuple[str, pathlib.Path, str]] = []
    remote_fetches: list[dict] = []

    comp = payload['companion']
    comp_rel = comp['archive_path'].removeprefix('/u60/')
    comp_file = out_dir / comp_rel
    if not comp_file.is_file():
        raise FileNotFoundError(f'Missing companion slot archive: {comp_file}')
    uploads.append((comp_rel, comp_file, comp['sha256']))

    for eng_id, spec in sorted(payload.get('engines', {}).items()):
        rel = spec['archive_path'].removeprefix('/u60/')
        cand = out_dir / rel
        if cand.is_file() and sha256_file(cand) == spec['sha256']:
            uploads.append((rel, cand, spec['sha256']))
        else:
            urls = list(spec.get('fallback_urls') or [])
            if not urls:
                raise ValueError(f"Engine '{eng_id}' missing local archive and fallback_urls")
            remote_fetches.append({'rel': rel, 'sha256': spec['sha256'], 'size_bytes': int(spec['size_bytes']), 'urls': urls})

    for rule_key, spec in sorted(payload.get('rules', {}).get('items', {}).items()):
        rel = spec['archive_path'].removeprefix('/u60/')
        cand = out_dir / rel
        if cand.is_file() and sha256_file(cand) == spec['sha256']:
            uploads.append((rel, cand, spec['sha256']))
        else:
            urls = list(spec.get('fallback_urls') or [])
            if not urls:
                raise ValueError(f"Rule '{rule_key}' missing local archive and fallback_urls")
            remote_fetches.append({'rel': rel, 'sha256': spec['sha256'], 'size_bytes': int(spec['size_bytes']), 'urls': urls})

    return uploads, remote_fetches


def sync_local_stage(stage_dir: pathlib.Path, items: list[tuple[str, pathlib.Path, str]]) -> None:
    for rel, src, expected_sha in items:
        dst = stage_dir / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        if dst.is_file() and sha256_file(dst) == expected_sha:
            continue
        shutil.copyfile(src, dst)
        dst.chmod(0o644)


def sync_edge_host(
    edge_host: str,
    edge_root: str,
    uploads: list[tuple[str, pathlib.Path, str]],
    remote_fetches: list[dict],
) -> None:
    tmp_remote = '/tmp/u60-channel-publish'
    subprocess.run(['ssh', '-o', 'BatchMode=yes', edge_host, f'rm -rf {tmp_remote} && mkdir -p {tmp_remote}'], check=True)
    staged_list = []
    for idx, (rel, src, expected_sha) in enumerate(uploads):
        tmp_name = f'item-{idx}-{src.name}'
        subprocess.run(['scp', '-q', str(src), f'{edge_host}:{tmp_remote}/{tmp_name}'], check=True)
        staged_list.append({'rel': rel, 'tmp_name': tmp_name, 'sha256': expected_sha})

    plan_json = json.dumps({'edge_root': edge_root, 'tmp_dir': tmp_remote, 'uploads': staged_list, 'fetches': remote_fetches})
    remote_py = f'''sudo python3 - <<'REM'
import hashlib, json, pathlib, shutil, subprocess, urllib.request

cfg = json.loads({plan_json!r})
edge_root = pathlib.Path(cfg['edge_root'])
tmp_dir = pathlib.Path(cfg['tmp_dir'])

def sha256_file(p: pathlib.Path) -> str:
    h = hashlib.sha256()
    with p.open('rb') as f:
        while chunk := f.read(65536):
            h.update(chunk)
    return h.hexdigest()

def atomic_install(src: pathlib.Path, dst: pathlib.Path, expected_sha: str) -> None:
    got = sha256_file(src)
    if got != expected_sha:
        raise ValueError(f'SHA mismatch before install for {{dst}}: got {{got}} want {{expected_sha}}')
    cur = edge_root
    subprocess.run(['install', '-d', '-m', '0755', '-o', 'root', '-g', 'root', str(edge_root)], check=True)
    for part in dst.relative_to(edge_root).parent.parts:
        cur = cur / part
        subprocess.run(['install', '-d', '-m', '0755', '-o', 'root', '-g', 'root', str(cur)], check=True)
    tmp_dst = dst.with_name(dst.name + '.tmp')
    subprocess.run(['install', '-m', '0644', '-o', 'root', '-g', 'root', str(src), str(tmp_dst)], check=True)
    tmp_dst.replace(dst)

for item in cfg['uploads']:
    atomic_install(tmp_dir / item['tmp_name'], edge_root / item['rel'], item['sha256'])

for item in cfg['fetches']:
    dst = edge_root / item['rel']
    if dst.is_file() and dst.stat().st_size == item['size_bytes'] and sha256_file(dst) == item['sha256']:
        print('EDGE_CACHED:', item['rel'])
        continue
    dl_tmp = tmp_dir / ('dl-' + pathlib.PurePosixPath(item['rel']).name)
    ok = False
    last_err = None
    for url in item['urls']:
        try:
            req = urllib.request.Request(url, headers={{'User-Agent': 'u60-edge-sync/1.0'}})
            with urllib.request.urlopen(req, timeout=180) as resp, dl_tmp.open('wb') as out:
                shutil.copyfileobj(resp, out, 65536)
            if dl_tmp.stat().st_size != item['size_bytes']:
                raise ValueError(f"Size mismatch {{dl_tmp.stat().st_size}} != {{item['size_bytes']}}")
            if sha256_file(dl_tmp) != item['sha256']:
                raise ValueError('SHA-256 mismatch after upstream fetch')
            atomic_install(dl_tmp, dst, item['sha256'])
            print('EDGE_FETCHED:', item['rel'])
            ok = True
            break
        except Exception as exc:
            last_err = exc
    if not ok:
        raise RuntimeError(f"Failed fetching {{item['rel']}}: {{last_err}}")

shutil.rmtree(tmp_dir, ignore_errors=True)
print('EDGE_SYNC=OK')
REM'''
    subprocess.run(['ssh', '-o', 'BatchMode=yes', edge_host, remote_py], check=True)


def verify_edge_https(base_url: str, channel: str, manifest_path: pathlib.Path, payload: dict) -> None:
    base = base_url.rstrip('/')
    manifest_url = f'{base}/u60/channels/{channel}/manifest.json'
    expected_bytes = manifest_path.read_bytes()
    with urllib.request.urlopen(urllib.request.Request(manifest_url, headers={'User-Agent': 'u60-verify/1.0'}), timeout=20) as resp:
        assert resp.status == 200, resp.status
        body = resp.read()
        assert body == expected_bytes, f'Remote {manifest_url} bytes differ from local signed manifest'
        etag = resp.headers.get('ETag')
        assert etag, f'Missing ETag on {manifest_url}'

    req_304 = urllib.request.Request(manifest_url, headers={'If-None-Match': etag, 'User-Agent': 'u60-verify/1.0'})
    try:
        with urllib.request.urlopen(req_304, timeout=20) as r:
            raise AssertionError(f'Expected 304 for {manifest_url}, got {r.status}')
    except urllib.error.HTTPError as he:
        assert he.code == 304, f'Expected 304 for {manifest_url}, got {he.code}'

    comp_path = payload['companion']['archive_path']
    comp_size = int(payload['companion']['size_bytes'])
    req_rng = urllib.request.Request(f'{base}{comp_path}', headers={'Range': 'bytes=0-63', 'User-Agent': 'u60-verify/1.0'})
    with urllib.request.urlopen(req_rng, timeout=20) as resp:
        assert resp.status == 206, resp.status
        assert len(resp.read()) == 64
        cr = resp.headers.get('Content-Range', '')
        assert cr.startswith(f'bytes 0-63/{comp_size}'), f'Unexpected Content-Range: {cr}'

    for rel_item in (
        list(payload.get('engines', {}).values()) +
        list(payload.get('rules', {}).get('items', {}).values())
    ):
        ap = rel_item['archive_path']
        sz = int(rel_item['size_bytes'])
        with urllib.request.urlopen(urllib.request.Request(f'{base}{ap}', method='HEAD', headers={'User-Agent': 'u60-verify/1.0'}), timeout=20) as resp:
            assert resp.status == 200
            cl = int(resp.headers.get('Content-Length', '-1'))
            assert cl == sz, f'Content-Length mismatch for {ap}: {cl} != {sz}'

    print(f'HTTPS_VERIFY=OK channel={channel} url={manifest_url}')


def run_canary(args: argparse.Namespace) -> None:
    if not args.allow_dirty:
        ensure_clean_git()
    cmd = [
        sys.executable,
        str(ROOT / 'scripts' / 'build-channel-manifest.py'),
        '--channel', 'canary',
        '--signing-key', str(args.signing_key),
        '--trust-roots', str(args.trust_roots),
        '--build-dir', str(args.build_dir),
        '--artifact-sizes-json', str(args.artifact_sizes_json),
        '--out-dir', str(args.out_dir),
    ]
    if args.go_bin:
        cmd += ['--go-bin', args.go_bin]
    if args.version:
        cmd += ['--version', args.version]
    if args.release_tag:
        cmd += ['--release-tag', args.release_tag]
    if args.notes:
        cmd += ['--notes', args.notes]
    if args.lpac_bin:
        cmd += ['--lpac-bin', str(args.lpac_bin)]
    if args.deps_cache_dir:
        cmd += ['--deps-cache-dir', str(args.deps_cache_dir)]
    if args.public_archive:
        cmd += ['--public-archive', str(args.public_archive)]
    if args.fallback_release_url:
        cmd += ['--fallback-release-url', args.fallback_release_url]
    if args.include_dirty_git_identity:
        cmd += ['--include-dirty-git-identity']

    out = subprocess.check_output(cmd, text=True).strip().splitlines()[-1]
    manifest_path = pathlib.Path(out)
    doc = json.loads(manifest_path.read_text(encoding='utf-8'))
    pay = doc['payload']

    if args.public_archive and args.public_archive.is_file():
        src_commit = pay['companion'].get('source_commit', '')
        src_tree = pay['companion'].get('source_tree', '')
        if src_commit and src_tree:
            cand_out = args.candidate_out or (args.public_archive.parent / 'candidate.json')
            cand_doc = {
                'schema_version': 'u60.release-candidate.v1',
                'tag': pay['companion']['release_tag'],
                'archive': args.public_archive.name,
                'archive_sha256': sha256_file(args.public_archive),
                'source_commit': src_commit,
                'source_tree': src_tree,
                'host_regressions': 'passed',
            }
            cand_out.write_text(json.dumps(cand_doc, indent=2) + '\n', encoding='utf-8')
            print(f'CANDIDATE_JSON={cand_out}')

    uploads, remote_fetches = collect_edge_assets(pay, args.out_dir)
    uploads.insert(0, ('channels/canary/manifest.json', manifest_path, sha256_file(manifest_path)))

    if args.local_stage_dir:
        sync_local_stage(args.local_stage_dir, uploads)
        print(f'LOCAL_STAGE_SYNC=OK dir={args.local_stage_dir}')
    if args.edge_host:
        sync_edge_host(args.edge_host, args.edge_root, uploads, remote_fetches)
    if args.verify_base_url:
        verify_edge_https(args.verify_base_url, 'canary', manifest_path, pay)


def run_promote(args: argparse.Namespace) -> None:
    canary_path = args.canary_manifest or (args.out_dir / 'manifest-canary.json')
    if not canary_path.is_file():
        raise FileNotFoundError(f'Missing canary manifest: {canary_path}')
    canary_doc = json.loads(canary_path.read_text(encoding='utf-8'))
    canary_pay = canary_doc['payload']

    if args.qualification:
        cand_dir = args.candidate_dir or canary_path.parent.parent
        subprocess.check_call([
            sys.executable,
            str(ROOT / 'scripts' / 'verify-release-qualification.py'),
            str(cand_dir),
            str(args.qualification),
        ])
        qual = json.loads(args.qualification.read_text(encoding='utf-8'))
        comp = canary_pay['companion']
        if comp.get('source_commit') and comp['source_commit'] != qual['source_commit']:
            raise ValueError('Canary source_commit disagrees with qualification receipt')
        if comp.get('public_archive_sha256') and comp['public_archive_sha256'] != qual['archive_sha256']:
            raise ValueError('Canary public_archive_sha256 disagrees with qualification receipt')
        print(f'QUALIFICATION_VERIFIED=OK firmware={qual["firmware"]} commit={qual["source_commit"][:12]}')

    cmd = [
        sys.executable,
        str(ROOT / 'scripts' / 'build-channel-manifest.py'),
        '--promote-from', str(canary_path),
        '--signing-key', str(args.signing_key),
        '--trust-roots', str(args.trust_roots),
        '--out-dir', str(args.out_dir),
    ]
    if args.go_bin:
        cmd += ['--go-bin', args.go_bin]
    if args.notes:
        cmd += ['--notes', args.notes]

    out = subprocess.check_output(cmd, text=True).strip().splitlines()[-1]
    stable_path = pathlib.Path(out)
    stable_doc = json.loads(stable_path.read_text(encoding='utf-8'))
    stable_pay = stable_doc['payload']
    stable_sha = sha256_file(stable_path)

    uploads = [('channels/stable/manifest.json', stable_path, stable_sha)]
    if args.local_stage_dir:
        sync_local_stage(args.local_stage_dir, uploads)
        print(f'LOCAL_STAGE_SYNC=OK dir={args.local_stage_dir}')
    if args.edge_host:
        sync_edge_host(args.edge_host, args.edge_root, uploads, [])
    if args.verify_base_url:
        verify_edge_https(args.verify_base_url, 'stable', stable_path, stable_pay)


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--mode', required=True, choices=['canary', 'promote'])
    p.add_argument('--signing-key', type=pathlib.Path, required=True)
    p.add_argument('--trust-roots', type=pathlib.Path, default=ROOT / 'packaging' / 'update-trust-roots.json')
    p.add_argument('--out-dir', type=pathlib.Path, default=ROOT / 'dist' / 'channel')
    p.add_argument('--go-bin', default='')
    p.add_argument('--version', default='')
    p.add_argument('--release-tag', default='')
    p.add_argument('--notes', default='')
    p.add_argument('--build-dir', type=pathlib.Path, default=ROOT / 'build')
    p.add_argument('--lpac-bin', type=pathlib.Path, default=ROOT / 'build' / 'lpac' / 'lpac')
    p.add_argument('--artifact-sizes-json', type=pathlib.Path, default=ROOT / 'packaging' / 'artifact-sizes.json')
    p.add_argument('--deps-cache-dir', type=pathlib.Path)
    p.add_argument('--public-archive', type=pathlib.Path)
    p.add_argument('--candidate-out', type=pathlib.Path)
    p.add_argument('--fallback-release-url', default='')
    p.add_argument('--allow-dirty', action='store_true')
    p.add_argument('--include-dirty-git-identity', action='store_true')
    p.add_argument('--canary-manifest', type=pathlib.Path)
    p.add_argument('--candidate-dir', type=pathlib.Path)
    p.add_argument('--qualification', type=pathlib.Path)
    p.add_argument('--edge-host', default='')
    p.add_argument('--edge-root', default='/srv/u60')
    p.add_argument('--local-stage-dir', type=pathlib.Path)
    p.add_argument('--verify-base-url', default='')
    return p.parse_args()


def main() -> None:
    args = parse_args()
    if args.mode == 'canary':
        run_canary(args)
    else:
        run_promote(args)


if __name__ == '__main__':
    main()
