#!/bin/sh
set -eu
cd /opt/cryon-cloud
umask 077
if ! openssl x509 -checkend 2592000 -noout -in tls/server.pem >/dev/null; then
    openssl req -newkey rsa:2048 -nodes -keyout tls/server.key.next -out tls/server.csr -subj '/CN=144.31.243.201' 2>/dev/null
    openssl x509 -req -in tls/server.csr -CA tls/ca.pem -CAkey tls/ca.key -CAcreateserial -out tls/server.pem.next -days 90 -extfile tls/server.ext 2>/dev/null
    openssl verify -CAfile tls/ca.pem -verify_ip 144.31.243.201 tls/server.pem.next
    cp tls/server.pem tls/server.pem.previous
    cp tls/server.key tls/server.key.previous
    cat tls/server.key.next > tls/server.key
    cat tls/server.pem.next > tls/server.pem
    docker compose -f compose.yml exec -T tls nginx -t
    docker compose -f compose.yml exec -T tls nginx -s reload
    rm -f tls/server.key.next tls/server.pem.next
fi
mkdir -p backups
dump="backups/cryon-$(date -u +%Y%m%d).dump"
docker compose -f compose.yml exec -T postgres pg_dump -U cryon -d cryon -Fc > "$dump.tmp"
mv "$dump.tmp" "$dump"
find backups -maxdepth 1 -name 'cryon-*.dump' -type f -mtime +7 -delete
