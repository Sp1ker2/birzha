#!/bin/sh
# Creates .env with a random key. Never changes a value already there.
set -eu
cd "$(dirname "$0")"
umask 077
touch .env
grep -q "^INTERNAL_KEY=" .env || echo "INTERNAL_KEY=$(openssl rand -hex 24)" >> .env
echo ".env is ready"
