#!/bin/sh
# Run the approved restore command on the native host while reopening is excluded.
set -eu
test "$(id -u)" -eq 0
retry=false
if test "${1:-}" = --retry-interrupted; then retry=true; shift; fi
test "$#" -gt 0
state=/etc/umnia/admin-state
guard=$state.transition
test -d "$state" && test ! -L "$state" || exit 1
test -f "$guard" && test ! -L "$guard" || exit 1
case "$(stat -c '%u:%a' "$guard")" in
    0:600|0:640) ;;
    *) exit 1 ;;
esac
exec 9<>"$guard"
flock -nx 9 || { echo 'Another host transition is in progress.' >&2; exit 1; }
test "$(find "$state" -mindepth 1 -maxdepth 1 -printf x)" = x
marker=$state/restore.lock
if test -e "$state/normal"; then marker=$state/normal; fi
if "$retry" && test -e "$state/restore.running"; then marker=$state/restore.running; fi
test -f "$marker" && test ! -L "$marker" && test ! -s "$marker" || exit 1
umask 077
tmp=$(mktemp /etc/umnia/.restore-case.XXXXXX)
trap 'rm -f -- "$tmp"' EXIT
cat /proc/sys/kernel/random/uuid > "$tmp"
mv -Tf "$tmp" "$state.case"
sync -f /etc/umnia
running=$state/restore.running
if test "$marker" != "$running"; then mv -Tn "$marker" "$running"; fi
test -f "$running" && test ! -e "$state/normal" && test ! -e "$state/restore.lock" || exit 1
sync -f "$state"
cat "$state.case"
# Keep the lock in the child too. An interrupted restore leaves the durable
# running marker, including when the database outlives the launching process.
"$@"
mv -Tn "$running" "$state/restore.lock"
test ! -e "$running" && test -f "$state/restore.lock" || exit 1
sync -f "$state"
