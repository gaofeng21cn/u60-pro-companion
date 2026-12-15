#!/bin/sh
# Read-only lower layers; stock ZTE partition is never remounted writable.
# Preserve a read-only bind view of the pristine stock web directory at
# /tmp/u60-stock-web so on-device Companion slot updates can verify factory
# checksums and synthesize patched assets without needing a computer over ADB.
set -eu
umask 022
root="${U60_STOCK_WEB_ROOT:-/usr/zte_web/web}"
stock="${U60_STOCK_WEB_PRESERVE:-/tmp/u60-stock-web}"
layer="${U60_WEB_PUBLIC_LAYER:-/data/u60-web/public}"
factory_sums="${U60_WEB_FACTORY_SUMS:-/data/u60-web/factory.sha256}"
view="${U60_WEB_OVERLAY_VIEW:-/tmp/u60-webroot}"
mounts_file="${U60_PROC_MOUNTS:-/proc/mounts}"
web_ctl="${U60_WEB_CONTROL_BIN:-/data/u60-panel/panel-web-control}"

mounted() { awk -v target="$1" '$2==target {found=1} END {exit !found}' "$mounts_file"; }

unmount_target() {
 target="$1"
 if ! mounted "$target"; then
  return 0
 fi
 umount "$target" 2>/dev/null || umount -l "$target" 2>/dev/null || return 1
}

normalize_public_permissions() {
 parent_dir="$(dirname "$layer")"
 [ -d "$parent_dir" ] && chmod 755 "$parent_dir" 2>/dev/null || true
 [ -d "$layer" ] || return 1
 chmod 755 "$layer"
 find "$layer" -type d -exec chmod 755 '{}' \;
 find "$layer" -type f -exec chmod 644 '{}' \;
}

preserve_stock() {
 if mounted "$stock"; then
  return 0
 fi
 if ! mounted "$root"; then
  mkdir -p "$stock"
  chmod 755 "$stock"
  if mount -o bind "$root" "$stock" 2>/dev/null; then
   mount -o remount,ro,bind "$stock" 2>/dev/null || true
  fi
 fi
}

verify_stock() {
 check_dir="$root"
 if mounted "$stock"; then
  check_dir="$stock"
 elif [ -d "/rom/usr/zte_web/web" ]; then
  check_dir="/rom/usr/zte_web/web"
 fi
 (cd "$check_dir" && sha256sum -c "$factory_sums" >/dev/null 2>&1)
}

do_start() {
 [ -r "$layer/u60-extension-version.txt" ] || exit 1
 normalize_public_permissions
 if mounted "$root"; then
  [ "$(cat "$root/u60-extension-version.txt" 2>/dev/null)" = "$(cat "$layer/u60-extension-version.txt")" ] || exit 1
  exit 0
 fi
 preserve_stock
 if [ -x "$web_ctl" ] && [ "${U60_WEB_SKIP_RECONCILE:-0}" != "1" ]; then
  reconcile_stock="$root"
  if mounted "$stock"; then
   reconcile_stock="$stock"
  elif [ -d "/rom/usr/zte_web/web" ]; then
   reconcile_stock="/rom/usr/zte_web/web"
  fi
  "$web_ctl" --reconcile-web --stock-dir "$reconcile_stock" >/dev/null 2>&1 || true
 fi
 # OTA/firmware changes fail closed to the original stock website.
 verify_stock || exit 1
 lower_stock="$root"
 if mounted "$stock"; then
  lower_stock="$stock"
 fi
 mkdir -p "$view"
 chmod 755 "$view"
 mounted "$view" || mount -t overlay overlay -o "ro,lowerdir=$layer:$lower_stock" "$view"
 if ! mount -o bind "$view" "$root"; then unmount_target "$view"; exit 1; fi
}

do_stop() {
 if mounted "$root"; then
  [ -f "$root/u60-extension-version.txt" ] || exit 1
  unmount_target "$root"
 fi
 if mounted "$view"; then unmount_target "$view"; fi
}

case "${1:-}" in
 start)
  do_start
  ;;
 stop)
  do_stop
  ;;
 stop-all)
  do_stop
  if mounted "$stock"; then unmount_target "$stock" || true; fi
  ;;
 reload)
  [ -r "$layer/u60-extension-version.txt" ] || exit 1
  do_stop
  do_start
  ;;
 *) exit 2;;
esac
