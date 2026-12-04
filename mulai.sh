#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
if [ ! -f .env ]; then
  password=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  [ "${#password}" -eq 64 ]
  temp=$(mktemp ./.temu-env.XXXXXX)
  trap 'rm -f "$temp"' EXIT
  sed "s/GENERATE_ON_FIRST_START/$password/" .env.example > "$temp"
  ln "$temp" .env 2>/dev/null || test -f .env
  rm -f "$temp"
  trap - EXIT
fi
if grep -q '^POSTGRES_PASSWORD=GENERATE_ON_FIRST_START$' .env; then
  echo 'Isi POSTGRES_PASSWORD di .env dengan sandi acak terlebih dahulu.' >&2
  exit 1
fi
docker compose up --build -d --wait
docker compose ps
