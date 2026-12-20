#!/bin/sh
# Stream to the RustFS container in the disposable Compose project only.
set -eu
[ "$UMNIA_DISPOSABLE_STORAGE" = yes ] && grep -q ' /data tmpfs ' /proc/mounts || exit 2
umask 077
work=$(mktemp -d)
trap 'rm -f "$work/source" "$work/copy" "$work/restored"; rmdir "$work"' EXIT
bucket="http://rustfs:9000/umnia-qa-$(cat /proc/sys/kernel/random/uuid)"
object="$bucket/$(cat /proc/sys/kernel/random/uuid)"
request() {
  expected=$1
  shift
  actual=$(curl -sS --max-time 15 -w '%{http_code}' "$@")
  if [ "$actual" != "$expected" ]; then
    echo "Expected HTTP $expected, got $actual" >&2
    exit 1
  fi
}
signed() {
  # Keep credentials out of the command line.
  printf 'user = "%s:%s"\n' "$RUSTFS_ACCESS_KEY" "$RUSTFS_SECRET_KEY" |
    request "$1" --config - --aws-sigv4 aws:amz:us-east-1:s3 -X "$2" "$3" -o "$4" ${5:+--upload-file "$5"}
}
head -c 65536 /dev/urandom > "$work/source"
signed 200 PUT "$bucket" /dev/null
signed 200 PUT "$object" /dev/null "$work/source"
request 403 -o /dev/null "$object"
signed 200 GET "$object" "$work/copy"
cmp "$work/source" "$work/copy"
signed 204 DELETE "$object" /dev/null
signed 404 GET "$object" /dev/null
signed 200 PUT "$object" /dev/null "$work/copy"
signed 200 GET "$object" "$work/restored"
cmp "$work/source" "$work/restored"
signed 204 DELETE "$object" /dev/null
signed 204 DELETE "$bucket" /dev/null
echo "PASS private 64 KiB object, signed read, delete and restore, exact bytes"
