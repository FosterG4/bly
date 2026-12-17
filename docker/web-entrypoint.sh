#!/bin/sh
# Wait for the hub CA certificate (written by the hub to the shared volume)
# before starting Next.js, which verifies the hub with NODE_EXTRA_CA_CERTS.
set -eu
CA="${NODE_EXTRA_CA_CERTS:-/certs/hub-ca.crt}"
i=0
until [ -s "$CA" ]; do
  i=$((i + 1))
  if [ "$i" -ge 90 ]; then
    echo "web: hub CA not found at $CA after 90s" >&2
    exit 1
  fi
  sleep 1
done
exec node node_modules/next/dist/bin/next start -p 3000 -H 0.0.0.0
