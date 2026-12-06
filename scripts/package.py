#!/usr/bin/env python3
"""Package only reviewed project files; no device backups or credentials."""
import argparse,gzip,hashlib,importlib.util,json,pathlib,re,shutil,subprocess,tarfile
R=pathlib.Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location('prepare',R/'scripts/prepare.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--version',default='v'+json.loads((R/'product-version.json').read_text())['version']+'-companion')
args=parser.parse_args()
VERSION=args.version
if not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+-[a-z0-9-]+',VERSION):raise SystemExit('Invalid package version')
out=R/'dist'/('u60-pro-enhanced-'+VERSION)
if out.exists():raise SystemExit('Release directory exists; inspect it before rebuilding')
out.mkdir(parents=True)
for n in ['prepare.py']:shutil.copyfile(R/'scripts'/n,out/n)
for n in ['dependencies.json','factory-web.sha256','factory-web-B31.sha256','FACTORY-SHA256SUMS','FACTORY-SHA256SUMS-B31','update-trust-roots.json','channel-manifest.schema.json']:shutil.copyfile(R/'packaging'/n,out/n)
shutil.copyfile(R/'README.md',out/'README.md')
shutil.copytree(R/'docs',out/'docs');shutil.copytree(R/'licenses',out/'licenses')
release_assets=out/'release-assets'
release_assets.mkdir()
for f in (R/'release-assets').rglob('*'):
 if not f.is_file():continue
 rel=f.relative_to(R/'release-assets')
 # A maintainer's uncommitted copy must not leak into a public artifact.
 tracked=subprocess.run(['git','ls-files','--error-unmatch','--',str(f.relative_to(R))],cwd=R,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode==0
 if not tracked:raise SystemExit('Untracked release asset: '+rel.as_posix())
 committed=subprocess.run(['git','show','HEAD:'+f.relative_to(R).as_posix()],cwd=R,check=True,stdout=subprocess.PIPE).stdout
 (release_assets/rel).parent.mkdir(parents=True,exist_ok=True)
 (release_assets/rel).write_bytes(committed)
# Include the exact patched lpac source and reproducible build recipe with
# its binary; no runtime install step downloads unreviewed eSIM code.
source=out/'source';source.mkdir()
shutil.copytree(R/'scripts/lpac-patches',source/'scripts/lpac-patches')
shutil.copyfile(R/'scripts/prepare-lpac.py',source/'scripts/prepare-lpac.py')
shutil.copyfile(R/'build/lpac-deps/lpac-c2fcf5e4.tar.gz',source/'lpac-source.tar.gz')
shutil.copytree(R/'esim-agent',source/'esim-agent',ignore=shutil.ignore_patterns('target'))
shutil.copytree(R/'tools',out/'tools',ignore=shutil.ignore_patterns('__pycache__'))
macos=out/'macos';macos.mkdir();shutil.copyfile(R/'scripts/macos/u60-rndis.sh',macos/'u60-rndis.sh');(macos/'u60-rndis.sh').chmod(0o755)
for n in ['LICENSE','THIRD_PARTY_NOTICES.md']:shutil.copyfile(R/n,out/n)
i=out/'installer';p=i/'payload';data=p/'data';panel=data/'u60-panel';panel.mkdir(parents=True)
for f in sorted((R/'panel').glob('*.sh')):
 if f.name.endswith('-init.sh'):continue
 shutil.copyfile(f,panel/f.name);(panel/f.name).chmod(0o700)
for n in ['u60-panel','panel-control','panel-ubus','panel-wifi-crypto','panel-relay','panel-standby','panel-web','panel-web-control','u60-esim']:
 shutil.copyfile(R/'build'/n,panel/n);(panel/n).chmod(0o700)
lpac=panel/'lpac';shutil.copyfile(R/'build/lpac/lpac',lpac);lpac.chmod(0o700)
for n,text in {'network-profile':'direct','tailscale-lan':'0','tailscale-mode':'tun','standby-mode':'normal','usb-role':'LAN','boot-abi':'1'}.items():(panel/n).write_text(text+'\n')
deps=json.loads((R/'packaging/dependencies.json').read_text())
mh_ver=(re.search(r'/(v[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9._-]*)/',deps['mihomo']['url']).group(1)).lstrip('v')
ts_ver=re.search(r'tailscale_([0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9._-]*)_arm64',deps['tailscale']['url']).group(1)
rule_ver=re.search(r'/([0-9a-f]{40})/',deps['cn-domain']['url']).group(1)[:12]
rule_digest_src=''.join(f"{k}:{deps[k]['sha256']}\n" for k in ('cn-domain','cn-ip','foreign-domain'))
installed_meta={
 'companion':re.sub(r'^v|-companion$','',VERSION),
 'release_tag':VERSION,
 'mihomo':mh_ver,
 'mihomo_sha256':deps['mihomo']['sha256'],
 'tailscale':ts_ver,
 'tailscale_sha256':deps['tailscale']['sha256'],
 'lpac':'c2fcf5e4',
 'lpac_bin_sha256':hashlib.sha256(lpac.read_bytes()).hexdigest(),
 'rules':rule_ver,
 'rules_sha256':hashlib.sha256(rule_digest_src.encode()).hexdigest(),
}
(panel/'installed-versions.json').write_text(json.dumps(installed_meta,indent=2)+'\n')
(panel/'installed-versions.json').chmod(0o600)
for d in ['u60-clash/rules','tailscale/bin','u60-web/public']:(data/d).mkdir(parents=True)
clash=data/'u60-clash';shutil.copytree(R/'ui',clash/'ui')
shutil.copyfile(R/'scripts/portable/config.example.yaml',clash/'config.example.yaml')
for n,target,command in [('start.sh',clash,'network-profile.sh clash-start'),('tailscale-start.sh',data/'tailscale','tailscale-mode.sh start')]:
 f=target/n;f.write_text('#!/bin/sh\nexec /data/u60-panel/'+command+'\n');f.chmod(0o700)
for n in ['setup-clash.sh','setup-tailscale.sh']:
 shutil.copyfile(R/'scripts/portable'/n,panel/n);(panel/n).chmod(0o700)
web=data/'u60-web';shutil.copyfile(R/'web/factory/mount.sh',web/'mount.sh');(web/'mount.sh').chmod(0o700)
for n in ['update-trust-roots.json','factory-web.sha256','factory-web-B31.sha256']:
 shutil.copyfile(R/'packaging'/n,web/n);(web/n).chmod(0o600)
for local,remote in [('u60-web-advanced.js','js/u60-web-advanced.js'),('u60-web-esim.js','js/u60-web-esim.js'),('u60-enhanced.js','js/auth/u60-enhanced.js'),('u60-web-model.js','js/u60-web-model.js'),('u60-enhanced.html','tmpl/auth/u60-enhanced.html')]:
 dest=web/'public'/remote;dest.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(R/'web/factory'/local,dest)
for n in ['jsQR.js','jsQR-LICENSE.txt']:shutil.copyfile(R/'web/vendor'/n,web/'public/js'/n)
(web/'public/u60-extension-version.txt').write_text(VERSION+'\n')
(p/'init').mkdir();(p/'boot').mkdir()
for local,remote in [('usb-isolate','u60-usb-isolate'),('usb-role','u60-usb-role'),('wifi-relay','u60-wifi-relay'),('standby','u60-standby'),('web','u60-web'),('auth-bypass','u60-auth-bypass'),('usb-ncm-trial','u60-ncm-trial'),('usb-ecm-trial','u60-ecm-trial')]:
 shutil.copyfile(R/'panel'/(local+'-init.sh'),p/'init'/remote);(p/'init'/remote).chmod(0o700)
shutil.copyfile(R/'scripts/portable/portable-boot.sh',p/'boot/portable-boot.sh')
for n in ['check-device.sh','install-new-device.sh','upgrade-installed.sh','restore-boot.sh','deploy-from-computer.py']:shutil.copyfile(R/'scripts/portable'/n,i/n)
m.manifest(out);m.verify(out)
archive=out.parent/(out.name+'.tar.gz')
with archive.open('wb') as raw,gzip.GzipFile(fileobj=raw,filename='',mode='wb',mtime=0) as gz,tarfile.open(fileobj=gz,mode='w') as tar:
 for f in sorted(out.rglob('*')):
  if not f.is_file():continue
  info=tar.gettarinfo(str(f),arcname=out.name+'/'+f.relative_to(out).as_posix());info.uid=info.gid=0;info.uname=info.gname='';info.mtime=0
  with f.open('rb') as stream:tar.addfile(info,stream)
archive.with_name('SHA256SUMS.txt').write_text(hashlib.sha256(archive.read_bytes()).hexdigest()+'  '+archive.name+'\n')
print(archive)
