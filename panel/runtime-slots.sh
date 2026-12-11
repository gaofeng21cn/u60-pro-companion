#!/bin/sh
# Manage /data/u60-runtime multi-version immutable slots, idempotent bootstrap/sync
# from flat or USB-upgraded installs, and two-generation slot garbage collection.
# /data/u60-panel itself always stays a real 0700 directory so O_NOFOLLOW state
# guards in panel-ledger and panel-charge remain strictly satisfied.
set -eu
umask 077

DATA_ROOT="${U60_DATA_ROOT:-/data}"
RUNTIME_ROOT="${U60_RUNTIME_ROOT:-$DATA_ROOT/u60-runtime}"
PANEL_DIR="$DATA_ROOT/u60-panel"
CLASH_DIR="$DATA_ROOT/u60-clash"
TS_DIR="$DATA_ROOT/tailscale"
WEB_DIR="$DATA_ROOT/u60-web"

atomic_ln() {
 target=$1
 link_path=$2
 tmp_link="${link_path}.next.$$"
 rm -f "$tmp_link"
 ln -s "$target" "$tmp_link"
 if mv -fT "$tmp_link" "$link_path" 2>/dev/null; then
  return 0
 fi
 rm -f "$tmp_link"
 ln -sfn "$target" "$link_path"
}

slot_version() {
 link="$1"
 [ -L "$link" ] || { printf ''; return 0; }
 rel=$(readlink "$link" 2>/dev/null || true)
 printf '%s' "${rel##*/}"
}

clean_ver() {
 printf '%s' "$1" | tr -cd 'a-zA-Z0-9._+-' | cut -c1-60
}

read_installed_field() {
 key=$1
 meta="$PANEL_DIR/installed-versions.json"
 [ -r "$meta" ] || return 0
 if command -v jsonfilter >/dev/null 2>&1; then
  val=$(jsonfilter -i "$meta" -e "@.$key" 2>/dev/null || true)
 else
  val=$(tr ',{}' '\n' < "$meta" 2>/dev/null | sed -n "s/^[ 	]*\"$key\"[ 	]*:[ 	]*\"\([^\"]*\)\".*/\1/p" | head -n 1)
 fi
 clean_ver "$val"
}

link_or_copy() {
 src=$1; dst=$2; mode=$3
 mkdir -p "$(dirname "$dst")"
 if [ -f "$dst" ] && [ ! -L "$dst" ] && [ "$src" -ef "$dst" ] 2>/dev/null; then
  chmod "$mode" "$dst"
  return 0
 fi
 tmp_dst="$dst.tmp.$$"
 rm -f "$tmp_dst"
 if ln "$src" "$tmp_dst" 2>/dev/null; then
  mv -f "$tmp_dst" "$dst"
  rm -f "$tmp_dst"
 else
  rm -f "$tmp_dst"
  cp -Lp "$src" "$tmp_dst"
  mv -f "$tmp_dst" "$dst"
 fi
 chmod "$mode" "$dst"
}

normalize_public_tree() {
 tree_dir=$1
 [ -d "$tree_dir" ] && [ ! -L "$tree_dir" ] || return 0
 chmod 755 "$tree_dir"
 find "$tree_dir" -type d -exec chmod 755 '{}' \;
 find "$tree_dir" -type f -exec chmod 644 '{}' \;
}

copy_tree_hardlink() {
 src_dir=$1; dst_dir=$2; mode=$3
 [ -d "$src_dir" ] && [ ! -L "$src_dir" ] || return 0
 mkdir -p "$dst_dir"
 (
  cd "$src_dir" || exit 0
  find . -type f | sed 's|^\./||' | while IFS= read -r rel; do
   [ -n "$rel" ] || continue
   [ ! -L "$src_dir/$rel" ] || continue
   link_or_copy "$src_dir/$rel" "$dst_dir/$rel" "$mode"
  done
 )
}

resolve_source_file() {
 p=$1
 if [ -f "$p" ] && [ ! -L "$p" ]; then
  printf '%s' "$p"
  return 0
 fi
 if [ -L "$p" ]; then
  real=$(readlink -f "$p" 2>/dev/null || true)
  if [ -n "$real" ] && [ -f "$real" ]; then
   printf '%s' "$real"
   return 0
  fi
 fi
 return 1
}

ensure_dirs() {
 mkdir -p \
  "$RUNTIME_ROOT" \
  "$RUNTIME_ROOT/companion/versions" \
  "$RUNTIME_ROOT/engines/mihomo/versions" \
  "$RUNTIME_ROOT/engines/tailscale/versions" \
  "$RUNTIME_ROOT/engines/lpac/versions" \
  "$RUNTIME_ROOT/rules/versions" \
  "$RUNTIME_ROOT/cache" \
  "$RUNTIME_ROOT/staging" \
  "$RUNTIME_ROOT/active-leases" \
  "$RUNTIME_ROOT/state"
 chmod 700 "$RUNTIME_ROOT" "$RUNTIME_ROOT/staging" "$RUNTIME_ROOT/state" "$RUNTIME_ROOT/cache" "$RUNTIME_ROOT/active-leases"
}

sync_companion() {
 cur=$(slot_version "$RUNTIME_ROOT/companion/current")
 comp_ver=$(read_installed_field companion)
 if [ -z "$comp_ver" ] && [ -r "$WEB_DIR/public/u60-extension-version.txt" ]; then
  ext_raw=$(cat "$WEB_DIR/public/u60-extension-version.txt" 2>/dev/null || true)
  ext_raw=${ext_raw#v}
  ext_raw=${ext_raw%-companion}
  comp_ver=$(clean_ver "$ext_raw")
 fi
 if [ -z "$comp_ver" ]; then
  raw_rel=$(cat "$PANEL_DIR/portable-release" 2>/dev/null || echo "baseline")
  comp_ver=$(clean_ver "$raw_rel")
 fi
 [ -n "$comp_ver" ] || comp_ver="baseline"

 has_flat=0
 for bin in u60-panel panel-control panel-ubus panel-wifi-crypto panel-relay panel-standby panel-web panel-web-control u60-esim; do
  if [ -f "$PANEL_DIR/$bin" ] && [ ! -L "$PANEL_DIR/$bin" ]; then
   has_flat=1; break
  fi
 done
 if [ "$has_flat" = 0 ]; then
  for sh_file in "$PANEL_DIR"/*.sh; do
   [ -f "$sh_file" ] && [ ! -L "$sh_file" ] || continue
   [ "$(basename "$sh_file")" = "portable-boot.sh" ] && continue
   has_flat=1; break
  done
 fi

 if [ "$cur" = "$comp_ver" ] && [ "$has_flat" = 0 ]; then
  return 0
 fi

 comp_slot="$RUNTIME_ROOT/companion/versions/$comp_ver"
 mkdir -p "$comp_slot/bin" "$comp_slot/scripts" "$comp_slot/web-extension" "$comp_slot/meta" "$comp_slot/clash-ui"

 for bin in u60-panel panel-control panel-ubus panel-wifi-crypto panel-relay panel-standby panel-web panel-web-control u60-esim; do
  src_bin=$(resolve_source_file "$PANEL_DIR/$bin" 2>/dev/null || true)
  [ -n "$src_bin" ] || continue
  link_or_copy "$src_bin" "$comp_slot/bin/$bin" 700
 done

 for sh_file in "$PANEL_DIR"/*.sh; do
  [ -e "$sh_file" ] || continue
  base=$(basename "$sh_file")
  [ "$base" = "portable-boot.sh" ] && continue
  src_sh=$(resolve_source_file "$sh_file" 2>/dev/null || true)
  [ -n "$src_sh" ] || continue
  link_or_copy "$src_sh" "$comp_slot/scripts/$base" 700
 done

 [ -d "$CLASH_DIR" ] && chmod 755 "$CLASH_DIR" 2>/dev/null || true
 normalize_public_tree "$CLASH_DIR/ui"
 copy_tree_hardlink "$CLASH_DIR/ui" "$comp_slot/clash-ui/ui" 644
 normalize_public_tree "$comp_slot/clash-ui/ui"
 if [ -f "$CLASH_DIR/config.example.yaml" ] && [ ! -L "$CLASH_DIR/config.example.yaml" ]; then
  link_or_copy "$CLASH_DIR/config.example.yaml" "$comp_slot/clash-ui/config.example.yaml" 600
 fi
 [ -d "$WEB_DIR" ] && chmod 755 "$WEB_DIR" 2>/dev/null || true
 if [ -f "$WEB_DIR/mount.sh" ] && [ ! -L "$WEB_DIR/mount.sh" ]; then
  link_or_copy "$WEB_DIR/mount.sh" "$comp_slot/scripts/web-mount.sh" 700
 fi
 normalize_public_tree "$WEB_DIR/public"
 copy_tree_hardlink "$WEB_DIR/public" "$comp_slot/web-public" 644
 normalize_public_tree "$comp_slot/web-public"
 for meta_file in update-trust-roots.json factory-web.sha256 factory-web-B31.sha256; do
  if [ -f "$WEB_DIR/$meta_file" ] && [ ! -L "$WEB_DIR/$meta_file" ]; then
   link_or_copy "$WEB_DIR/$meta_file" "$comp_slot/meta/$meta_file" 600
  fi
 done

 printf '{"component":"companion","version":"%s","source":"flat-bootstrap"}\n' "$comp_ver" > "$comp_slot/slot-receipt.json"
 chmod 600 "$comp_slot/slot-receipt.json"
 if [ -n "$cur" ] && [ "$cur" != "$comp_ver" ]; then
  atomic_ln "versions/$cur" "$RUNTIME_ROOT/companion/previous"
 fi
 atomic_ln "versions/$comp_ver" "$RUNTIME_ROOT/companion/current"

 for bin in u60-panel panel-control panel-ubus panel-wifi-crypto panel-relay panel-standby panel-web panel-web-control u60-esim; do
  if [ -f "$comp_slot/bin/$bin" ]; then
   atomic_ln "$RUNTIME_ROOT/companion/current/bin/$bin" "$PANEL_DIR/$bin"
  fi
 done
 for sh_file in "$comp_slot/scripts"/*.sh; do
  [ -f "$sh_file" ] || continue
  base=$(basename "$sh_file")
  [ "$base" = "web-mount.sh" ] && continue
  atomic_ln "$RUNTIME_ROOT/companion/current/scripts/$base" "$PANEL_DIR/$base"
 done
}

sync_lpac() {
 cur=$(slot_version "$RUNTIME_ROOT/engines/lpac/current")
 ver=$(read_installed_field lpac)
 [ -n "$ver" ] || ver="baseline"
 has_flat=0
 [ -f "$PANEL_DIR/lpac" ] && [ ! -L "$PANEL_DIR/lpac" ] && has_flat=1
 [ "$cur" = "$ver" ] && [ "$has_flat" = 0 ] && return 0
 src_bin=$(resolve_source_file "$PANEL_DIR/lpac" 2>/dev/null || true)
 [ -n "$src_bin" ] || return 0
 slot="$RUNTIME_ROOT/engines/lpac/versions/$ver"
 link_or_copy "$src_bin" "$slot/bin/lpac" 700
 printf '{"component":"lpac","version":"%s","source":"flat-bootstrap"}\n' "$ver" > "$slot/slot-receipt.json"
 chmod 600 "$slot/slot-receipt.json"
 [ -z "$cur" ] || [ "$cur" = "$ver" ] || atomic_ln "versions/$cur" "$RUNTIME_ROOT/engines/lpac/previous"
 atomic_ln "versions/$ver" "$RUNTIME_ROOT/engines/lpac/current"
 atomic_ln "$RUNTIME_ROOT/engines/lpac/current/bin/lpac" "$PANEL_DIR/lpac"
}

sync_mihomo() {
 cur=$(slot_version "$RUNTIME_ROOT/engines/mihomo/current")
 ver=$(read_installed_field mihomo)
 [ -n "$ver" ] || ver="baseline"
 sha=$(read_installed_field mihomo_sha256)
 has_flat=0
 [ -f "$CLASH_DIR/mihomo" ] && [ ! -L "$CLASH_DIR/mihomo" ] && has_flat=1
 [ "$cur" = "$ver" ] && [ "$has_flat" = 0 ] && return 0
 src_bin=$(resolve_source_file "$CLASH_DIR/mihomo" 2>/dev/null || true)
 [ -n "$src_bin" ] || return 0
 slot="$RUNTIME_ROOT/engines/mihomo/versions/$ver"
 link_or_copy "$src_bin" "$slot/bin/mihomo" 700
 if [ -n "$sha" ]; then
  printf '{"component":"mihomo","version":"%s","sha256":"%s","source":"flat-bootstrap"}\n' "$ver" "$sha" > "$slot/slot-receipt.json"
 else
  printf '{"component":"mihomo","version":"%s","source":"flat-bootstrap"}\n' "$ver" > "$slot/slot-receipt.json"
 fi
 chmod 600 "$slot/slot-receipt.json"
 [ -z "$cur" ] || [ "$cur" = "$ver" ] || atomic_ln "versions/$cur" "$RUNTIME_ROOT/engines/mihomo/previous"
 atomic_ln "versions/$ver" "$RUNTIME_ROOT/engines/mihomo/current"
 atomic_ln "$RUNTIME_ROOT/engines/mihomo/current/bin/mihomo" "$CLASH_DIR/mihomo"
}

sync_tailscale() {
 cur=$(slot_version "$RUNTIME_ROOT/engines/tailscale/current")
 ver=$(read_installed_field tailscale)
 [ -n "$ver" ] || ver="baseline"
 sha=$(read_installed_field tailscale_sha256)
 has_flat=0
 for b in tailscale tailscaled; do
  [ -f "$TS_DIR/bin/$b" ] && [ ! -L "$TS_DIR/bin/$b" ] && has_flat=1
 done
 [ "$cur" = "$ver" ] && [ "$has_flat" = 0 ] && return 0
 src_tsd=$(resolve_source_file "$TS_DIR/bin/tailscaled" 2>/dev/null || true)
 [ -n "$src_tsd" ] || return 0
 slot="$RUNTIME_ROOT/engines/tailscale/versions/$ver"
 for b in tailscale tailscaled; do
  src_b=$(resolve_source_file "$TS_DIR/bin/$b" 2>/dev/null || true)
  [ -n "$src_b" ] || continue
  link_or_copy "$src_b" "$slot/bin/$b" 700
 done
 if [ -n "$sha" ]; then
  printf '{"component":"tailscale","version":"%s","sha256":"%s","source":"flat-bootstrap"}\n' "$ver" "$sha" > "$slot/slot-receipt.json"
 else
  printf '{"component":"tailscale","version":"%s","source":"flat-bootstrap"}\n' "$ver" > "$slot/slot-receipt.json"
 fi
 chmod 600 "$slot/slot-receipt.json"
 [ -z "$cur" ] || [ "$cur" = "$ver" ] || atomic_ln "versions/$cur" "$RUNTIME_ROOT/engines/tailscale/previous"
 atomic_ln "versions/$ver" "$RUNTIME_ROOT/engines/tailscale/current"
 for b in tailscale tailscaled; do
  [ -f "$slot/bin/$b" ] || continue
  atomic_ln "$RUNTIME_ROOT/engines/tailscale/current/bin/$b" "$TS_DIR/bin/$b"
 done
}

sync_rules() {
 [ -d "$CLASH_DIR/rules" ] || return 0
 cur=$(slot_version "$RUNTIME_ROOT/rules/current")
 ver=$(read_installed_field rules)
 [ -n "$ver" ] || ver="baseline"
 sha=$(read_installed_field rules_sha256)
 has_flat=0
 has_any=0
 for mrs in "$CLASH_DIR/rules"/*.mrs; do
  [ -e "$mrs" ] || continue
  has_any=1
  [ -f "$mrs" ] && [ ! -L "$mrs" ] && has_flat=1
 done
 [ "$has_any" = 1 ] || return 0
 [ "$cur" = "$ver" ] && [ "$has_flat" = 0 ] && return 0
 slot="$RUNTIME_ROOT/rules/versions/$ver"
 mkdir -p "$slot"
 for mrs in "$CLASH_DIR/rules"/*.mrs; do
  [ -e "$mrs" ] || continue
  base=$(basename "$mrs")
  src_mrs=$(resolve_source_file "$mrs" 2>/dev/null || true)
  [ -n "$src_mrs" ] || continue
  link_or_copy "$src_mrs" "$slot/$base" 600
 done
 if [ -n "$sha" ]; then
  printf '{"component":"rules","version":"%s","sha256":"%s","source":"flat-bootstrap"}\n' "$ver" "$sha" > "$slot/slot-receipt.json"
 else
  printf '{"component":"rules","version":"%s","source":"flat-bootstrap"}\n' "$ver" > "$slot/slot-receipt.json"
 fi
 chmod 600 "$slot/slot-receipt.json"
 [ -z "$cur" ] || [ "$cur" = "$ver" ] || atomic_ln "versions/$cur" "$RUNTIME_ROOT/rules/previous"
 atomic_ln "versions/$ver" "$RUNTIME_ROOT/rules/current"
 for mrs in "$slot"/*.mrs; do
  [ -f "$mrs" ] || continue
  base=$(basename "$mrs")
  atomic_ln "$RUNTIME_ROOT/rules/current/$base" "$CLASH_DIR/rules/$base"
 done
}

sync_flat() {
 ensure_dirs
 [ -d "$PANEL_DIR" ] && [ ! -L "$PANEL_DIR" ] || return 0
 sync_companion
 sync_lpac
 sync_mihomo
 sync_tailscale
 sync_rules
}

prune_family() {
 family_dir="$1"
 [ -d "$family_dir/versions" ] || return 0
 cur=$(slot_version "$family_dir/current")
 prev=$(slot_version "$family_dir/previous")
 for entry in "$family_dir/versions"/*; do
  [ -d "$entry" ] && [ ! -L "$entry" ] || continue
  ver=$(basename "$entry")
  [ "$ver" = "$cur" ] && continue
  [ "$ver" = "$prev" ] && continue
  rm -rf "$entry"
 done
}

gc_slots() {
 prune_family "$RUNTIME_ROOT/companion"
 prune_family "$RUNTIME_ROOT/engines/mihomo"
 prune_family "$RUNTIME_ROOT/engines/tailscale"
 prune_family "$RUNTIME_ROOT/engines/lpac"
 prune_family "$RUNTIME_ROOT/rules"
 rm -rf "$RUNTIME_ROOT/staging"/*
 rm -f "$RUNTIME_ROOT/cache"/*.blob "$RUNTIME_ROOT/cache"/*.blob.part
 if [ -d "$DATA_ROOT/u60-upgrade-backups" ]; then
  rm -rf "$DATA_ROOT/u60-upgrade-backups"/*
  rmdir "$DATA_ROOT/u60-upgrade-backups" 2>/dev/null || true
 fi
}

case "${1:-status}" in
 bootstrap|sync-flat)
  sync_flat
  printf '{"ok":true,"companion_current":"%s"}\n' "$(slot_version "$RUNTIME_ROOT/companion/current")"
  ;;
 gc)
  gc_slots
  printf '{"ok":true}\n'
  ;;
 status)
  printf '{"ok":true,"initialized":%s,"companion":{"current":"%s","previous":"%s"},"mihomo":{"current":"%s","previous":"%s"},"tailscale":{"current":"%s","previous":"%s"},"lpac":{"current":"%s","previous":"%s"},"rules":{"current":"%s","previous":"%s"}}\n' \
   "$([ -L "$RUNTIME_ROOT/companion/current" ] && echo true || echo false)" \
   "$(slot_version "$RUNTIME_ROOT/companion/current")" \
   "$(slot_version "$RUNTIME_ROOT/companion/previous")" \
   "$(slot_version "$RUNTIME_ROOT/engines/mihomo/current")" \
   "$(slot_version "$RUNTIME_ROOT/engines/mihomo/previous")" \
   "$(slot_version "$RUNTIME_ROOT/engines/tailscale/current")" \
   "$(slot_version "$RUNTIME_ROOT/engines/tailscale/previous")" \
   "$(slot_version "$RUNTIME_ROOT/engines/lpac/current")" \
   "$(slot_version "$RUNTIME_ROOT/engines/lpac/previous")" \
   "$(slot_version "$RUNTIME_ROOT/rules/current")" \
   "$(slot_version "$RUNTIME_ROOT/rules/previous")"
  ;;
 *)
  echo "Usage: $0 {status|bootstrap|sync-flat|gc}" >&2
  exit 2
  ;;
esac
