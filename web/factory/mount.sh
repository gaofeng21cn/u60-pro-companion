#!/bin/sh
# Read-only lower layers; stock ZTE partition is never remounted writable.
# Preserve a read-only bind view of the pristine stock web directory at
# /tmp/u60-stock-web so on-device Companion slot updates can verify factory
# checksums and synthesize patched assets without needing a computer over ADB.
set -eu
root="${U60_STOCK_WEB_ROOT:-/usr/zte_web/web}"
stock="${U60_STOCK_WEB_PRESERVE:-/tmp/u60-stock-web}"
layer="${U60_WEB_PUBLIC_LAYER:-/data/u60-web/public}"
factory_sums="${U60_WEB_FACTORY_SUMS:-/data/u60-web/factory.sha256}"
view="${U60_WEB_OVERLAY_VIEW:-/tmp/u60-webroot}"
mounts_file="${U60_PROC_MOUNTS:-/proc/mounts}"

mounted() { awk -v target="$1" '$2==target {found=1} END {exit !found}' "$mounts_file"; }

preserve_stock() {
 if mounted "$stock"; then
  return 0
 fi
 if ! mounted "$root"; then
  mkdir -p "$stock"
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
 if mounted "$root"; then
  [ "$(cat "$root/u60-extension-version.txt" 2>/dev/null)" = "$(cat "$layer/u60-extension-version.txt")" ] || exit 1
  exit 0
 fi
 preserve_stock
 # OTA/firmware changes fail closed to the original stock website.
 verify_stock || exit 1
 lower_stock="$root"
 if mounted "$stock"; then
  lower_stock="$stock"
 fi
 mkdir -p "$view"
 mounted "$view" || mount -t overlay overlay -o "ro,lowerdir=$layer:$lower_stock" "$view"
 if ! mount -o bind "$view" "$root"; then umount "$view"; exit 1; fi
}

do_stop() {
 if mounted "$root"; then
  [ -f "$root/u60-extension-version.txt" ] || exit 1
  umount "$root"
 fi
 if mounted "$view"; then umount "$view"; fi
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
  if mounted "$stock"; then umount "$stock" 2>/dev/null || true; fi
  ;;
 reload)
  [ -r "$layer/u60-extension-version.txt" ] || exit 1
  do_stop
  do_start
  ;;
 *) exit 2;;
esac
