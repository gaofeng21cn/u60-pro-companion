#!/bin/sh
# A single observer for the usage ledger, verified charge policy, and bounded
# 6-hour online update manifest checks / idle auto-staging.
# It never manages the screen, Wi-Fi, routing, or Clash. No request output is logged.
set -u
ROOT="${ROOT:-/data/u60-panel}"
LOCK="${MAINTENANCE_LOCK:-/tmp/u60-panel-maintenance.lock}"
PIDFILE="${MAINTENANCE_PIDFILE:-/tmp/u60-panel-maintenance.pid}"
case "${1:-}" in
 watch)
  umask 077
  exec 9>"$LOCK" || exit 1
  flock -n 9 || exit 0
  echo "$$" > "$PIDFILE"
  trap 'rm -f "$PIDFILE"' EXIT
  trap 'exit 0' INT TERM HUP
  tick_count=0
  while :; do
   if [ ! -f /tmp/u60-standby/asleep ];then
    ( exec 9>&-; printf '%s\n' '{"action":"maintenance.tick","args":{}}' | "$ROOT/panel-control" >/dev/null 2>&1 )
    tick_count=$((tick_count + 1))
    if [ "$tick_count" -ge 720 ] && [ -x "$ROOT/panel-web-control" ]; then
     tick_count=0
     ( exec 9>&-; printf '%s\n' '{"action":"web.update.tick","args":{}}' | "$ROOT/panel-web-control" >/dev/null 2>&1 )
    fi
   fi
   sleep 30 9>&-
  done
  ;;
 *) exit 2 ;;
esac
