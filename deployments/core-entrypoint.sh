#!/bin/sh
set -eu

if [ -z "${INFRAVEY_DATABASE_URL:-}" ]; then
  if [ ! -r /run/secrets/db_password ]; then
    echo "error: INFRAVEY_DATABASE_URL is unset and /run/secrets/db_password is missing" >&2
    exit 1
  fi
  db_password="$(tr -d '\r\n' < /run/secrets/db_password)"
  if [ -z "$db_password" ]; then
    echo "error: /run/secrets/db_password is empty" >&2
    exit 1
  fi
  export INFRAVEY_DATABASE_URL="postgres://infravey:${db_password}@db:5432/infravey?sslmode=disable"
fi

exec /usr/local/bin/infravey "$@"
