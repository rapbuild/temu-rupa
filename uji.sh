#!/bin/sh
set -eu
cd "$(dirname "$0")"
TEMU_TEST_PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
[ "${#TEMU_TEST_PASSWORD}" -eq 48 ]
export TEMU_TEST_PASSWORD
test_project="temurupatest$$"
cleanup(){ docker compose -p "$test_project" -f compose.test.yaml down >/dev/null; }
trap cleanup EXIT
docker compose -p "$test_project" -f compose.test.yaml up --abort-on-container-exit --exit-code-from test
