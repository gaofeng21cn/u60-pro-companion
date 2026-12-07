#!/usr/bin/env python3
"""End-to-end signed channel publisher, qualification gate, and GitHub release origin sync."""
import argparse
import hashlib
import json
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[1]
DEFAULT_CHANNEL_RELEASE_TAG = 'u60-channel-assets'
COMPANION_TAG_PATTERN = re.compile(r'^v[0-9]+\.[0-9]+\.[0-9]+(?:-companion)?$')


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


def collect_first_party_assets(payload: dict, out_dir: pathlib.Path) -> list[tuple[str, pathlib.Path, str]]:
    """Collect first-party built slot archives (companion + optional lpac) for GitHub Release origin."""
    uploads: list[tuple[str, pathlib.Path, str]] = []

    comp = payload['companion']
    comp_rel = comp['archive_path'].removeprefix('/u60/')
    comp_file = out_dir / comp_rel
    if not comp_file.is_file():
        raise FileNotFoundError(f'Missing companion slot archive: {comp_file}')
    if sha256_file(comp_file) != comp['sha256']:
        raise ValueError(f'SHA-256 mismatch for {comp_file}')
    uploads.append((comp_rel, comp_file, comp['sha256']))

    lpac_spec = payload.get('engines', {}).get('lpac')
    if isinstance(lpac_spec, dict) and lpac_spec.get('archive_path'):
        lpac_rel = lpac_spec['archive_path'].removeprefix('/u60/')
        lpac_file = out_dir / lpac_rel
        if lpac_file.is_file():
            if sha256_file(lpac_file) != lpac_spec['sha256']:
                raise ValueError(f'SHA-256 mismatch for {lpac_file}')
            uploads.append((lpac_rel, lpac_file, lpac_spec['sha256']))

    return uploads


def sync_local_stage(stage_dir: pathlib.Path, items: list[tuple[str, pathlib.Path, str]]) -> None:
    for rel, src, expected_sha in items:
        dst = stage_dir / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        if dst.is_file() and sha256_file(dst) == expected_sha:
            continue
        shutil.copyfile(src, dst)
        dst.chmod(0o644)


def release_asset_filename(rel: str, src: pathlib.Path) -> str:
    if rel == 'channels/canary/manifest.json':
        return 'manifest-canary.json'
    if rel == 'channels/stable/manifest.json':
        return 'manifest-stable.json'
    return src.name


def publish_github_release(
    github_repo: str,
    release_tag: str,
    uploads: list[tuple[str, pathlib.Path, str]],
) -> None:
    if not release_tag or COMPANION_TAG_PATTERN.match(release_tag):
        raise ValueError(f'Invalid channel asset release tag {release_tag!r}; must not match product SemVer tag')

    with tempfile.TemporaryDirectory(prefix='u60-gh-release-assets-') as td:
        stage = pathlib.Path(td)
        staged_files: list[str] = []
        for rel, src, expected_sha in uploads:
            if sha256_file(src) != expected_sha:
                raise ValueError(f'SHA-256 mismatch before upload for {src}')
            asset_name = release_asset_filename(rel, src)
            dst = stage / asset_name
            shutil.copyfile(src, dst)
            staged_files.append(str(dst))

        view = subprocess.run(
            ['gh', 'release', 'view', release_tag, '--repo', github_repo, '--json', 'tagName,isPrerelease'],
            capture_output=True,
            text=True,
            check=False,
        )
        if view.returncode != 0:
            subprocess.run(
                [
                    'gh', 'release', 'create', release_tag,
                    '--repo', github_repo,
                    '--target', 'main',
                    '--prerelease',
                    '--latest=false',
                    '--title', 'U60 Pro Companion Channel Assets',
                    '--notes', 'Rolling channel manifests and first-party slot archives consumed by dl.medopl.com pull-through mirror.',
                ],
                check=True,
            )
        else:
            meta = json.loads(view.stdout or '{}')
            if not meta.get('isPrerelease'):
                subprocess.run(
                    ['gh', 'release', 'edit', release_tag, '--repo', github_repo, '--prerelease', '--latest=false'],
                    check=True,
                )
        subprocess.run(
            ['gh', 'release', 'upload', release_tag, '--repo', github_repo, '--clobber', *staged_files],
            check=True,
        )
    print(f'GITHUB_RELEASE_SYNC=OK repo={github_repo} tag={release_tag} assets={len(staged_files)}')


def verify_edge_https(
    base_url: str,
    channel: str,
    manifest_path: pathlib.Path,
    payload: dict,
    wait_cache_ttl_sec: int = 0,
) -> None:
    base = base_url.rstrip('/')
    manifest_url = f'{base}/u60/channels/{channel}/manifest.json'
    expected_bytes = manifest_path.read_bytes()

    deadline = time.monotonic() + max(0, wait_cache_ttl_sec)
    etag = ''
    while True:
        with urllib.request.urlopen(urllib.request.Request(manifest_url, headers={'User-Agent': 'u60-verify/1.0'}), timeout=20) as resp:
            assert resp.status == 200, resp.status
            body = resp.read()
            etag = resp.headers.get('ETag') or ''
            if body == expected_bytes:
                break
            if time.monotonic() >= deadline:
                raise AssertionError(f'Remote {manifest_url} bytes differ from local signed manifest (cache TTL may still be warm)')
        time.sleep(5)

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
        with urllib.request.urlopen(urllib.request.Request(f'{base}{ap}', method='HEAD', headers={'User-Agent': 'u60-verify/1.0'}), timeout=25) as resp:
            assert resp.status == 200
            cl = int(resp.headers.get('Content-Length', '-1'))
            assert cl == sz, f'Content-Length mismatch for {ap}: {cl} != {sz}'

    print(f'HTTPS_VERIFY=OK channel={channel} url={manifest_url}')


def reject_deprecated_edge_push(args: argparse.Namespace) -> None:
    if args.edge_host or args.edge_root:
        raise SystemExit(
            'Direct SSH/SCP sync to /srv/u60 (--edge-host/--edge-root) is retired. '
            'dl.medopl.com is now a declarative pull-through cache; publish manifests and first-party slots '
            'to GitHub Release via --github-repo gaofeng21cn/u60-pro-companion --channel-release-tag u60-channel-assets.'
        )


def run_canary(args: argparse.Namespace) -> None:
    reject_deprecated_edge_push(args)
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
    fallback_url = args.fallback_release_url
    if not fallback_url and args.github_repo:
        repo = args.github_repo.strip('/')
        fallback_url = f'https://github.com/{repo}/releases/download/{args.channel_release_tag}'
    if fallback_url:
        cmd += ['--fallback-release-url', fallback_url]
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

    uploads = collect_first_party_assets(pay, args.out_dir)
    uploads.insert(0, ('channels/canary/manifest.json', manifest_path, sha256_file(manifest_path)))

    if args.local_stage_dir:
        sync_local_stage(args.local_stage_dir, uploads)
        print(f'LOCAL_STAGE_SYNC=OK dir={args.local_stage_dir}')
    if args.github_repo:
        publish_github_release(args.github_repo, args.channel_release_tag, uploads)
    if args.verify_base_url:
        verify_edge_https(args.verify_base_url, 'canary', manifest_path, pay, args.verify_wait_sec)


def run_promote(args: argparse.Namespace) -> None:
    reject_deprecated_edge_push(args)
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
    if args.github_repo:
        publish_github_release(args.github_repo, args.channel_release_tag, uploads)
    if args.verify_base_url:
        verify_edge_https(args.verify_base_url, 'stable', stable_path, stable_pay, args.verify_wait_sec)


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--mode', required=True, choices=['canary', 'promote'])
    p.add_argument('--signing-key', type=pathlib.Path, required=True)
    p.add_argument('--trust-roots', type=pathlib.Path, default=ROOT / 'packaging' / 'update-trust-roots.json')
    p.add_argument('--out-dir', '--output-dir', dest='out_dir', type=pathlib.Path, default=ROOT / 'dist' / 'channel')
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
    p.add_argument('--github-repo', default='', help='GitHub repository owning rolling channel assets (e.g. gaofeng21cn/u60-pro-companion)')
    p.add_argument('--channel-release-tag', default=DEFAULT_CHANNEL_RELEASE_TAG, help='GitHub Release tag holding rolling manifests and first-party slots')
    p.add_argument('--local-stage-dir', type=pathlib.Path)
    p.add_argument('--verify-base-url', default='')
    p.add_argument('--verify-wait-sec', type=int, default=65, help='Max seconds to wait for edge cache TTL refresh during HTTPS verify')
    p.add_argument('--edge-host', default='', help=argparse.SUPPRESS)
    p.add_argument('--edge-root', default='', help=argparse.SUPPRESS)
    return p.parse_args()


def main() -> None:
    args = parse_args()
    if args.mode == 'canary':
        run_canary(args)
    else:
        run_promote(args)


if __name__ == '__main__':
    main()
