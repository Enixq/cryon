#!/bin/sh
# Run ONLY after the owner explicitly approves the production update.
# Usage: sudo sh update-api.sh /absolute/path/to/new/cryon-cloud --apply
set -eu
umask 077
[ "$#" -eq 2 ] && [ "$2" = --apply ] || { echo 'Usage: update-api.sh /absolute/new/cryon-cloud --apply' >&2; exit 2; }
root=/opt/cryon-cloud
[ "$(readlink -f "$root")" = /opt/cryon-cloud ] || { echo 'Unexpected installation root' >&2; exit 2; }
candidate=$(readlink -f "$1")
[ -f "$candidate" ] && [ -x "$candidate" ] && [ "$candidate" != "$root/cryon-cloud" ] || { echo 'Invalid staged API binary' >&2; exit 2; }
cd "$root"
[ -f compose.yml ] && [ -f cryon-cloud ] || { echo 'Missing existing Cryon installation' >&2; exit 2; }
compose() { docker compose -p cryon-cloud -f compose.yml "$@"; }
container=$(compose ps -q api)
[ -n "$container" ] && [ "$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$container")" = cryon-cloud ] || { echo 'Unexpected API project' >&2; exit 2; }
stamp=$(date -u +%Y%m%dT%H%M%SZ)
mkdir -p backups
backup="backups/cryon-pre-connect-$stamp.dump"
compose exec -T postgres pg_dump -U cryon -d cryon -Fc > "$backup.tmp"
[ -s "$backup.tmp" ]
compose exec -T postgres pg_restore -l < "$backup.tmp" > /dev/null
mv "$backup.tmp" "$backup"
previous="cryon-cloud.pre-connect-$stamp"
cp -p cryon-cloud "$previous"
install -m 755 "$candidate" cryon-cloud.next
rollback() {
    echo 'API update failed; restoring the previous Cryon API. Additive tables are retained.' >&2
    compose stop api || true
    extended=$(compose exec -T postgres psql -U cryon -d cryon -Atc "SELECT EXISTS(SELECT 1 FROM sync_events WHERE entity_type<>'favorite')")
    if [ "$extended" != f ]; then
        echo 'Extended events already exist. Refusing an unsafe rollback to a legacy API. Keep API stopped and use a protocol-2-compatible rollback binary; do not delete events or restore over live data.' >&2
        return 1
    fi
    cp -p "$previous" cryon-cloud.rollback
    mv cryon-cloud.rollback cryon-cloud
    compose up -d --no-deps --force-recreate api
}
# No database/TLS container recreation, down, volume deletion, port change or
# edits to another application's files. Recreate only this project's API.
compose stop api
mv cryon-cloud.next cryon-cloud
if ! compose up -d --no-deps --force-recreate api; then rollback; exit 1; fi
attempt=0
until compose exec -T api wget -q -O /dev/null http://127.0.0.1:8080/health/ready; do
    attempt=$((attempt+1))
    if [ "$attempt" -ge 30 ]; then rollback; exit 1; fi
    sleep 1
done
echo "Cryon API updated. Backup: $root/$backup. Previous binary: $root/$previous. Verify HTTPS and two-client acceptance before releasing clients."
