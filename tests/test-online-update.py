#!/usr/bin/env python3
"""Host-only integration test for u60_channel_manifest.v1, /data/u60-runtime slots,
build-channel-manifest.py signing/promotion, and qualification.json export."""
import gzip
import hashlib
import json
import os
import pathlib
import shutil
import subprocess
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[1]


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def resolve_go_bin() -> str:
    for candidate in (shutil.which('go'), '/opt/homebrew/bin/go', '/usr/local/bin/go'):
        if candidate and pathlib.Path(candidate).is_file():
            return candidate
    raise RuntimeError('go binary not found')


def test_runtime_slots_script(tmp: pathlib.Path) -> None:
    data_root = tmp / 'data'
    panel_dir = data_root / 'u60-panel'
    clash_dir = data_root / 'u60-clash'
    ts_bin = data_root / 'tailscale' / 'bin'
    web_pub = data_root / 'u60-web' / 'public'
    for d in (panel_dir, clash_dir / 'rules', clash_dir / 'ui', ts_bin, web_pub):
        d.mkdir(parents=True, exist_ok=True)
    panel_dir.chmod(0o700)

    (panel_dir / 'portable-release').write_text('u60-pro-B31-20261205-000001\n', encoding='utf-8')
    (panel_dir / 'portable-boot.sh').write_text('#!/bin/sh\nexit 0\n', encoding='utf-8')
    (panel_dir / 'network-profile').write_text('clash\n', encoding='utf-8')
    for b in ('u60-panel', 'panel-control', 'panel-web', 'panel-web-control', 'lpac'):
        p = panel_dir / b
        p.write_text(f'#!/bin/sh\n# {b}\n', encoding='utf-8')
        p.chmod(0o700)
    (panel_dir / 'panel-autostart.sh').write_text('#!/bin/sh\nexit 0\n', encoding='utf-8')
    (clash_dir / 'mihomo').write_bytes(b'fake-mihomo-v1')
    (clash_dir / 'config.yaml').write_text('mixed-port: 7890\n', encoding='utf-8')
    (clash_dir / 'rules' / 'cn-domain.mrs').write_bytes(b'mrs-v1')
    (ts_bin / 'tailscaled').write_bytes(b'fake-tailscaled-v1')
    (ts_bin / 'tailscale').write_bytes(b'fake-tailscale-v1')
    (web_pub / 'u60-extension-version.txt').write_text('v0.2.4-companion\n', encoding='utf-8')

    env = os.environ.copy()
    env['U60_DATA_ROOT'] = str(data_root)
    script = ROOT / 'panel' / 'runtime-slots.sh'

    out = subprocess.check_output(['sh', str(script), 'bootstrap'], env=env, text=True)
    res = json.loads(out)
    assert res['ok'] is True
    assert res['companion_current'] == '0.2.4'

    # /data/u60-panel itself must remain a real directory (never a symlink) for O_NOFOLLOW guards.
    assert panel_dir.is_dir() and not panel_dir.is_symlink()
    # L4 boot shim stays a real file, while L2/L3 executables become indirect symlinks.
    assert not (panel_dir / 'portable-boot.sh').is_symlink()
    assert (panel_dir / 'u60-panel').is_symlink()
    assert os.readlink(panel_dir / 'u60-panel').endswith('/u60-runtime/companion/current/bin/u60-panel')
    assert (panel_dir / 'lpac').is_symlink()
    assert (clash_dir / 'mihomo').is_symlink()
    assert (ts_bin / 'tailscaled').is_symlink()
    assert (clash_dir / 'rules' / 'cn-domain.mrs').is_symlink()
    # User config stays untouched.
    assert (clash_dir / 'config.yaml').read_text(encoding='utf-8') == 'mixed-port: 7890\n'

    # Idempotence on second bootstrap run.
    out2 = subprocess.check_output(['sh', str(script), 'bootstrap'], env=env, text=True)
    assert json.loads(out2)['companion_current'] == '0.2.4'

    status = json.loads(subprocess.check_output(['sh', str(script), 'status'], env=env, text=True))
    assert status['initialized'] is True
    assert status['mihomo']['current'] == 'baseline'
    assert status['tailscale']['current'] == 'baseline'

    # Verify hardlink zero-copy bootstrap and subsequent sync-flat after flat upgrade bytes.
    slot_panel = data_root / 'u60-runtime' / 'companion' / 'versions' / '0.2.4' / 'bin' / 'u60-panel'
    assert slot_panel.is_file()
    (panel_dir / 'u60-panel').unlink()
    (panel_dir / 'u60-panel').write_text('#!/bin/sh\n# v0.2.5\n', encoding='utf-8')
    (panel_dir / 'u60-panel').chmod(0o700)
    (panel_dir / 'installed-versions.json').write_text(json.dumps({
        'companion': '0.2.5', 'mihomo': '1.19.31', 'tailscale': '1.102.4',
        'lpac': 'c2fcf5e4', 'rules': '160377cf695a',
    }), encoding='utf-8')
    out3 = subprocess.check_output(['sh', str(script), 'sync-flat'], env=env, text=True)
    assert json.loads(out3)['companion_current'] == '0.2.5'
    assert (panel_dir / 'u60-panel').is_symlink()
    new_slot_panel = data_root / 'u60-runtime' / 'companion' / 'versions' / '0.2.5' / 'bin' / 'u60-panel'
    assert 'v0.2.5' in new_slot_panel.read_text(encoding='utf-8')
    assert (data_root / 'u60-runtime' / 'engines' / 'mihomo' / 'current').resolve().name == '1.19.31'

    # Test 2-generation GC: keep current + previous, prune older generations.
    comp_fam = data_root / 'u60-runtime' / 'companion'
    for ver in ('0.2.5', '0.2.6'):
        (comp_fam / 'versions' / ver).mkdir(parents=True, exist_ok=True)
    (comp_fam / 'previous').unlink(missing_ok=True)
    (comp_fam / 'previous').symlink_to('versions/0.2.5')
    (comp_fam / 'current').unlink()
    (comp_fam / 'current').symlink_to('versions/0.2.6')

    subprocess.check_call(['sh', str(script), 'gc'], env=env, stdout=subprocess.DEVNULL)
    remaining = sorted(p.name for p in (comp_fam / 'versions').iterdir())
    assert remaining == ['0.2.5', '0.2.6'], remaining


def test_manifest_builder_and_offline_hot_update(tmp: pathlib.Path, go_bin: str) -> None:
    priv_key = tmp / 'keys' / 'release-private.json'
    trust_roots = tmp / 'keys' / 'trust-roots.json'
    build_dir = tmp / 'fake-build'
    build_dir.mkdir(parents=True)

    # Compile a tiny host panel-control stub that answers {"ok":true} for post-switch health probe.
    stub_control = build_dir / 'panel-control'
    stub_control.write_text('#!/bin/sh\nprintf \'{"ok":true,"data":{},"sections":[]}\\n\'\n', encoding='utf-8')
    stub_control.chmod(0o700)
    for name in (
        'u60-panel',
        'panel-ubus',
        'panel-wifi-crypto',
        'panel-relay',
        'panel-standby',
        'panel-web',
        'panel-web-control',
        'u60-esim',
    ):
        p = build_dir / name
        p.write_text(f'#!/bin/sh\n# {name} v0.2.5\nexit 0\n', encoding='utf-8')
        p.chmod(0o700)

    lpac_bin = build_dir / 'lpac'
    lpac_bin.write_bytes(b'#!/bin/sh\nexit 0\n')
    lpac_bin.chmod(0o700)

    pub_archive_dir = tmp / 'release-cand'
    pub_archive_dir.mkdir()
    pub_archive = pub_archive_dir / 'u60-pro-enhanced-v0.2.5-companion.tar.gz'
    pub_archive.write_bytes(b'deterministic-public-archive-bytes-for-qualification-test')
    pub_archive_sha = sha256_bytes(pub_archive.read_bytes())

    # 1. Generate isolated test keypair via build-channel-manifest.py --init-key without touching repo trust roots.
    orig_embedded = (ROOT / 'web' / 'controller' / 'update-trust-roots.json').read_bytes()
    subprocess.check_call(
        [
            'python3',
            str(ROOT / 'scripts' / 'build-channel-manifest.py'),
            '--go-bin',
            go_bin,
            '--init-key',
            '--key-id',
            'test-root-v1',
            '--private-key',
            str(priv_key),
            '--trust-roots',
            str(trust_roots),
        ],
        stdout=subprocess.DEVNULL,
    )
    assert (ROOT / 'web' / 'controller' / 'update-trust-roots.json').read_bytes() == orig_embedded

    sizes_json = tmp / 'sizes.json'
    sizes_json.write_text(
        json.dumps(
            {
                'mihomo': 1048576,
                'tailscale': 2097152,
                'cn-domain': 4096,
                'foreign-domain': 8192,
                'cn-ip': 2048,
            }
        ),
        encoding='utf-8',
    )

    channel_out = tmp / 'channel-out'
    canary_manifest_str = subprocess.check_output(
        [
            'python3',
            str(ROOT / 'scripts' / 'build-channel-manifest.py'),
            '--go-bin',
            go_bin,
            '--channel',
            'canary',
            '--version',
            '0.2.5',
            '--release-tag',
            'v0.2.5-companion',
            '--notes',
            'Canary slot hot-update test',
            '--build-dir',
            str(build_dir),
            '--lpac-bin',
            str(lpac_bin),
            '--artifact-sizes-json',
            str(sizes_json),
            '--public-archive',
            str(pub_archive),
            '--private-key',
            str(priv_key),
            '--trust-roots',
            str(trust_roots),
            '--include-dirty-git-identity',
            '--out-dir',
            str(channel_out),
        ],
        text=True,
    ).strip()
    canary_manifest = pathlib.Path(canary_manifest_str)
    assert canary_manifest.is_file()

    # 2. Promote canary manifest -> stable manifest and verify promoted_from lineage.
    stable_manifest_str = subprocess.check_output(
        [
            'python3',
            str(ROOT / 'scripts' / 'build-channel-manifest.py'),
            '--go-bin',
            go_bin,
            '--promote-from',
            str(canary_manifest),
            '--private-key',
            str(priv_key),
            '--trust-roots',
            str(trust_roots),
            '--out-dir',
            str(channel_out),
        ],
        text=True,
    ).strip()
    stable_manifest = pathlib.Path(stable_manifest_str)
    stable_doc = json.loads(stable_manifest.read_text(encoding='utf-8'))
    canary_doc = json.loads(canary_manifest.read_text(encoding='utf-8'))
    assert stable_doc['payload']['channel'] == 'stable'
    assert stable_doc['payload']['promoted_from'] == canary_doc['payload']['snapshot_id']
    assert stable_doc['payload']['companion']['public_archive_sha256'] == pub_archive_sha

    # 3. Build host controller binary and execute offline drop-in companion hot-update + qualification export!
    ctrl_bin = tmp / 'panel-web-control-host'
    subprocess.check_call(
        [go_bin, 'build', '-o', str(ctrl_bin), '.'],
        cwd=ROOT / 'web' / 'controller',
    )

    sim_root = tmp / 'sim-device'
    sim_data = sim_root / 'data'
    sim_tmp = sim_root / 'tmp'
    for sub in ('u60-panel', 'u60-clash/rules', 'u60-web/public', 'u60-packages', 'tailscale/bin'):
        (sim_data / sub).mkdir(parents=True, exist_ok=True)
    sim_tmp.mkdir(parents=True, exist_ok=True)
    (sim_data / 'u60-panel').chmod(0o700)
    (sim_data / 'u60-panel' / 'portable-release').write_text('u60-pro-B31-20261201-000001\n', encoding='utf-8')
    (sim_data / 'u60-panel' / 'compat-mode').write_text('b31-ui-first\n', encoding='utf-8')
    (sim_data / 'u60-panel' / 'network-profile').write_text('direct\n', encoding='utf-8')
    (sim_data / 'u60-clash' / 'config.yaml').write_text('port: 7890\n', encoding='utf-8')
    shutil.copyfile(trust_roots, sim_data / 'u60-web' / 'update-trust-roots.json')

    # Synthesize matching stock web files in /tmp/u60-stock-web and record their hashes in factory-web-B31.sha256.
    stock_web = sim_tmp / 'u60-stock-web'
    (stock_web / 'js' / 'config' / 'ufi' / 'U60Pro').mkdir(parents=True, exist_ok=True)
    stock_files = {
        'index.html': b'<html><head></head><body><ul class="main-navigation-list"><li class="home"></li></ul><script data-main="js/main"></script></body></html>',
        'js/main.js': b'require.config({paths:{app:"auth/app"}});',
        'js/config/ufi/U60Pro/menu.js': b'define(function(){return[{hash:"#home",path:"home"}]});',
        'js/auth/home.js': b'if("sim ready"!=w.sim_states){var b=t.getPinData();r.page(function(e){var t=e.sim_states;return"sim undetected"==t?r.pageState.NO_SIM:"wait pin"==t?r.pageState.WAIT_PIN:"wait puk"!=t&&0!=e.pinnumber||0==e.puknumber?0==e.puknumber||"sim destroy"==t?r.pageState.PUK_LOCKED:void location.reload():r.pageState.WAIT_PUK}(b))}',
    }
    hash_lines = []
    for rel, content in stock_files.items():
        fp = stock_web / rel
        fp.parent.mkdir(parents=True, exist_ok=True)
        fp.write_bytes(content)
        hash_lines.append(f'{sha256_bytes(content)}  {rel}\n')
    custom_b31_hashes = ''.join(hash_lines).encode('utf-8')
    (sim_data / 'u60-web' / 'factory-web-B31.sha256').write_bytes(custom_b31_hashes)

    # Rebuild slot archive with matching synthetic B31 web hashes inside meta.
    comp_archive_src = channel_out / stable_doc['payload']['companion']['archive_path'].removeprefix('/u60/')
    with tempfile.TemporaryDirectory(prefix='u60-repack-') as rtd:
        rdir = pathlib.Path(rtd)
        subprocess.check_call(['tar', '-xzf', str(comp_archive_src), '-C', str(rdir)])
        (rdir / 'meta' / 'factory-web-B31.sha256').write_bytes(custom_b31_hashes)
        sums = []
        for f in sorted(rdir.rglob('*')):
            if f.is_file() and f.name != 'SHA256SUMS':
                sums.append(f"{sha256_bytes(f.read_bytes())}  {f.relative_to(rdir).as_posix()}\n")
        (rdir / 'SHA256SUMS').write_text(''.join(sums), encoding='utf-8')
        repacked = sim_data / 'u60-packages' / comp_archive_src.name
        with repacked.open('wb') as raw_out:
            with gzip.GzipFile(fileobj=raw_out, filename='', mode='wb', mtime=0) as gz:
                import tarfile

                with tarfile.open(fileobj=gz, mode='w') as tf:
                    for f in sorted(rdir.rglob('*')):
                        if not f.is_file():
                            continue
                        rel = f.relative_to(rdir).as_posix()
                        ti = tf.gettarinfo(str(f), arcname=rel)
                        ti.uid = ti.gid = 0
                        ti.mtime = 0
                        with f.open('rb') as s:
                            tf.addfile(ti, s)

    # Re-sign stable manifest with repacked companion digest & size, dropping kernel strictness for macOS host uname!
    payload = stable_doc['payload']
    payload['supported_firmwares']['B31']['kernel'] = ''
    payload['companion']['size_bytes'] = repacked.stat().st_size
    payload['companion']['sha256'] = sha256_bytes(repacked.read_bytes())
    unsigned_repack = tmp / 'repacked.unsigned.json'
    unsigned_repack.write_text(json.dumps(payload, indent=2), encoding='utf-8')
    signed_dropin = sim_data / 'u60-packages' / 'manifest-stable.json'
    subprocess.check_call(
        [
            str(ctrl_bin),
            '--manifest-tool',
            'sign',
            '--private-key',
            str(priv_key),
            '--payload',
            str(unsigned_repack),
            '--out',
            str(signed_dropin),
        ]
    )

    def call_ctrl(action: str, args: dict | None = None) -> dict:
        out = subprocess.check_output(
            [str(ctrl_bin), '--test-root', str(sim_root)],
            input=json.dumps({'action': action, 'args': args or {}}),
            text=True,
        )
        return json.loads(out)

    chk = call_ctrl('web.update.check', {})
    assert chk['ok'] is True, chk
    assert chk['available_count'] >= 1

    # Simulate portable-boot.sh's umask 077 and pre-existing 0700 directory poisoning
    # so we prove OTA hot-updates always materialize 0755 traversable directories and
    # preserve stock menu.js route order (#home before #u60_enhanced).
    poisoned_dir = sim_data / 'u60-web' / 'public' / 'js' / 'auth'
    poisoned_dir.mkdir(parents=True, exist_ok=True)
    poisoned_dir.chmod(0o700)
    (sim_data / 'u60-web').chmod(0o700)
    old_umask = os.umask(0o077)
    try:
        app_res = call_ctrl('web.update.apply', {'target': 'companion', 'confirm_metered': True})
    finally:
        os.umask(old_umask)
    assert app_res['ok'] is True, app_res
    assert 'companion' in app_res['last_applied_summary']
    assert (sim_data / 'u60-web' / 'public' / 'u60-extension-version.txt').read_text(encoding='utf-8').strip() == 'v0.2.5-companion'
    patched_index = (sim_data / 'u60-web' / 'public' / 'index.html').read_text(encoding='utf-8')
    assert 'u60=0.2.5' in patched_index and '#u60_enhanced_more' in patched_index
    patched_menu = (sim_data / 'u60-web' / 'public' / 'js' / 'config' / 'ufi' / 'U60Pro' / 'menu.js').read_text(encoding='utf-8')
    assert patched_menu.index('#home') < patched_menu.index('#u60_enhanced'), patched_menu
    patched_home = (sim_data / 'u60-web' / 'public' / 'js' / 'auth' / 'home.js').read_text(encoding='utf-8')
    assert 'sim2_states' in patched_home and 'location.reload' not in patched_home, patched_home
    assert (sim_data / 'u60-web' / 'mount.sh').is_file()
    assert 'normalize_public_permissions' in (sim_data / 'u60-web' / 'mount.sh').read_text(encoding='utf-8')
    for must_755 in (
        sim_data / 'u60-web',
        sim_data / 'u60-web' / 'public',
        sim_data / 'u60-web' / 'public' / 'js',
        sim_data / 'u60-web' / 'public' / 'js' / 'auth',
        sim_data / 'u60-web' / 'public' / 'tmpl' / 'auth',
        sim_data / 'u60-clash' / 'ui',
    ):
        mode = must_755.stat().st_mode & 0o777
        assert mode == 0o755, (must_755, oct(mode))
    for pub_file in (sim_data / 'u60-web' / 'public').rglob('*'):
        if pub_file.is_file():
            mode = pub_file.stat().st_mode & 0o777
            assert mode == 0o644, (pub_file, oct(mode))

    # Verify screen-snapshot.json zero-fork cache was emitted!
    snap_file = sim_data / 'u60-runtime' / 'state' / 'screen-snapshot.json'
    assert snap_file.is_file()

    # Export wireless release qualification receipt and validate against scripts/verify-release-qualification.py!
    qual_res = call_ctrl('web.update.qualification', {})
    assert qual_res['ok'] is True, qual_res
    assert 'report' in qual_res and qual_res['report']['lines']
    qual_path = tmp / 'qualification.json'
    qual_path.write_text(json.dumps(qual_res['qualification'], indent=2), encoding='utf-8')

    candidate_doc = {
        'schema_version': 'u60.release-candidate.v1',
        'tag': 'v0.2.5-companion',
        'archive': pub_archive.name,
        'archive_sha256': pub_archive_sha,
        'source_commit': payload['companion']['source_commit'],
        'source_tree': payload['companion']['source_tree'],
        'host_regressions': 'passed',
    }
    (pub_archive_dir / 'candidate.json').write_text(json.dumps(candidate_doc, indent=2), encoding='utf-8')
    verdict_out = subprocess.check_output(
        [
            'python3',
            str(ROOT / 'scripts' / 'verify-release-qualification.py'),
            str(pub_archive_dir),
            str(qual_path),
        ],
        text=True,
    )
    verdict = json.loads(verdict_out)
    assert verdict['tag'] == 'v0.2.5-companion' and verdict['firmware'] == 'B31'

    # 4. Verify installed-versions.json metadata prevents false update_available for matching flat-installed versions.
    shutil.rmtree(sim_data / 'u60-runtime')
    for fpath in (
        sim_data / 'u60-panel' / 'u60-panel',
        sim_data / 'u60-panel' / 'lpac',
        sim_data / 'u60-clash' / 'mihomo',
        sim_data / 'tailscale' / 'bin' / 'tailscaled',
    ):
        fpath.unlink(missing_ok=True)
        fpath.write_bytes(b'#!/bin/sh\nexit 0\n')
        fpath.chmod(0o700)
    (sim_data / 'u60-clash' / 'rules' / 'cn-domain.mrs').write_bytes(b'mrs')
    (sim_data / 'u60-panel' / 'installed-versions.json').write_text(json.dumps({
        'companion': '0.2.5',
        'mihomo': payload['engines']['mihomo']['version'],
        'mihomo_sha256': payload['engines']['mihomo']['sha256'],
        'tailscale': payload['engines']['tailscale']['version'],
        'tailscale_sha256': payload['engines']['tailscale']['sha256'],
        'lpac': payload['engines']['lpac']['version'],
        'rules': payload['rules']['bundle_version'],
    }), encoding='utf-8')
    chk_aligned = call_ctrl('web.update.check', {})
    assert chk_aligned['ok'] is True and chk_aligned['available_count'] == 0, chk_aligned
    assert not (sim_data / 'u60-runtime' / 'companion' / 'current').exists()

    # 5. Exercise publish-channel.py unified Canary + candidate.json + local stage sync + qualification-gated Stable promotion.
    pub_out = tmp / 'publish-out'
    stage_dir = tmp / 'local-edge-stage'
    cand_out = pub_archive_dir / 'candidate-from-publisher.json'
    subprocess.check_call(
        [
            'python3',
            str(ROOT / 'scripts' / 'publish-channel.py'),
            '--mode', 'canary',
            '--allow-dirty',
            '--include-dirty-git-identity',
            '--go-bin', go_bin,
            '--version', '0.2.5',
            '--release-tag', 'v0.2.5-companion',
            '--notes', 'Automated publish-channel pipeline test',
            '--build-dir', str(build_dir),
            '--lpac-bin', str(lpac_bin),
            '--artifact-sizes-json', str(sizes_json),
            '--public-archive', str(pub_archive),
            '--candidate-out', str(cand_out),
            '--signing-key', str(priv_key),
            '--trust-roots', str(trust_roots),
            '--out-dir', str(pub_out),
            '--local-stage-dir', str(stage_dir),
        ],
        stdout=subprocess.DEVNULL,
    )
    assert cand_out.is_file()
    (pub_archive_dir / 'candidate.json').write_text(cand_out.read_text(encoding='utf-8'), encoding='utf-8')
    assert (stage_dir / 'channels' / 'canary' / 'manifest.json').is_file()
    assert (stage_dir / 'companion' / '0.2.5' / 'u60-companion-slot-0.2.5-arm64.tar.gz').is_file()

    # Update qualification receipt using the new publisher canary archive SHA256!
    pub_canary_doc = json.loads((pub_out / 'manifest-canary.json').read_text(encoding='utf-8'))
    (sim_data / 'u60-packages' / 'manifest-canary.json').write_text(
        json.dumps({**pub_canary_doc}, indent=2), encoding='utf-8'
    )
    subprocess.check_call(
        [
            'python3',
            str(ROOT / 'scripts' / 'publish-channel.py'),
            '--mode', 'promote',
            '--go-bin', go_bin,
            '--canary-manifest', str(pub_out / 'manifest-canary.json'),
            '--signing-key', str(priv_key),
            '--trust-roots', str(trust_roots),
            '--candidate-dir', str(pub_archive_dir),
            '--qualification', str(qual_path),
            '--out-dir', str(pub_out),
            '--local-stage-dir', str(stage_dir),
        ],
        stdout=subprocess.DEVNULL,
    )
    promoted_stage = json.loads((stage_dir / 'channels' / 'stable' / 'manifest.json').read_text(encoding='utf-8'))
    assert promoted_stage['payload']['channel'] == 'stable'
    assert promoted_stage['payload']['promoted_from'] == pub_canary_doc['payload']['snapshot_id']

    # 6. Verify deprecated --edge-host fails closed and --github-repo uploads first-party assets via gh CLI.
    dep_res = subprocess.run(
        [
            'python3',
            str(ROOT / 'scripts' / 'publish-channel.py'),
            '--mode', 'promote',
            '--canary-manifest', str(pub_out / 'manifest-canary.json'),
            '--signing-key', str(priv_key),
            '--trust-roots', str(trust_roots),
            '--out-dir', str(pub_out),
            '--edge-host', 'opl-hub-hk',
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert dep_res.returncode != 0
    assert '--github-repo' in (dep_res.stderr + dep_res.stdout)

    mock_bin = tmp / 'mock-bin'
    mock_bin.mkdir(parents=True, exist_ok=True)
    gh_log = tmp / 'gh-calls.log'
    gh_upload_dir = tmp / 'gh-uploaded'
    gh_upload_dir.mkdir(parents=True, exist_ok=True)
    mock_gh = mock_bin / 'gh'
    mock_gh.write_text(
        '#!/usr/bin/env python3\n'
        'import os, pathlib, shutil, sys\n'
        'args = sys.argv[1:]\n'
        'with open(os.environ["MOCK_GH_LOG"], "a", encoding="utf-8") as f:\n'
        '    f.write(" ".join(args) + "\\n")\n'
        'if args[:2] == ["release", "view"]:\n'
        '    print("{\\"tagName\\":\\"u60-channel-assets\\",\\"isPrerelease\\":false}")\n'
        '    sys.exit(0)\n'
        'if len(args) >= 2 and args[0] == "release" and args[1] == "upload":\n'
        '    out = pathlib.Path(os.environ["MOCK_GH_UPLOAD_DIR"])\n'
        '    for item in args[3:]:\n'
        '        if item.startswith("--"):\n'
        '            continue\n'
        '        p = pathlib.Path(item)\n'
        '        if p.is_file():\n'
        '            shutil.copyfile(p, out / p.name)\n'
        'sys.exit(0)\n',
        encoding='utf-8',
    )
    mock_gh.chmod(0o755)
    mock_env = os.environ.copy()
    mock_env['PATH'] = str(mock_bin) + os.pathsep + mock_env.get('PATH', '')
    mock_env['MOCK_GH_LOG'] = str(gh_log)
    mock_env['MOCK_GH_UPLOAD_DIR'] = str(gh_upload_dir)

    subprocess.check_call(
        [
            'python3',
            str(ROOT / 'scripts' / 'publish-channel.py'),
            '--mode', 'canary',
            '--allow-dirty',
            '--include-dirty-git-identity',
            '--go-bin', go_bin,
            '--version', '0.2.5',
            '--build-dir', str(build_dir),
            '--lpac-bin', str(lpac_bin),
            '--artifact-sizes-json', str(sizes_json),
            '--signing-key', str(priv_key),
            '--trust-roots', str(trust_roots),
            '--out-dir', str(pub_out),
            '--github-repo', 'gaofeng21cn/u60-pro-companion',
            '--channel-release-tag', 'u60-channel-assets',
        ],
        env=mock_env,
        stdout=subprocess.DEVNULL,
    )
    uploaded_names = sorted(p.name for p in gh_upload_dir.iterdir())
    assert uploaded_names == [
        'lpac-slot-c2fcf5e4-arm64.tar.gz',
        'manifest-canary.json',
        'u60-companion-slot-0.2.5-arm64.tar.gz',
    ], uploaded_names
    uploaded_manifest = json.loads((gh_upload_dir / 'manifest-canary.json').read_text(encoding='utf-8'))
    assert uploaded_manifest['payload']['companion']['fallback_urls'] == [
        'https://github.com/gaofeng21cn/u60-pro-companion/releases/download/u60-channel-assets/u60-companion-slot-0.2.5-arm64.tar.gz'
    ], uploaded_manifest['payload']['companion']
    assert uploaded_manifest['payload']['engines']['lpac']['fallback_urls'] == [
        'https://github.com/gaofeng21cn/u60-pro-companion/releases/download/u60-channel-assets/lpac-slot-c2fcf5e4-arm64.tar.gz'
    ], uploaded_manifest['payload']['engines']['lpac']
    assert uploaded_manifest['payload']['companion']['release_tag'] == 'v0.2.5'
    gh_calls = gh_log.read_text(encoding='utf-8').splitlines()
    assert (
        'release edit u60-channel-assets --repo gaofeng21cn/u60-pro-companion '
        '--prerelease --latest=false'
    ) in gh_calls, gh_calls


def main() -> None:
    go_bin = resolve_go_bin()
    with tempfile.TemporaryDirectory(prefix='u60-online-update-test-') as td:
        tmp = pathlib.Path(td)
        test_runtime_slots_script(tmp / 'slots')
        test_manifest_builder_and_offline_hot_update(tmp / 'e2e', go_bin)
    print('PASS: online update slots, Ed25519 manifest signing/promotion, web synthesis, and release qualification')


if __name__ == '__main__':
    main()
