#!/bin/sh
# Runs once, on the first start of an empty data directory: one Postgres, two
# isolated databases and roles (Ahoy's and iamkit's). Neither can see the other.
set -eu

: "${AHOY_DB_PASSWORD:?}" "${IAMKIT_DB_PASSWORD:?}"

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE ahoy LOGIN PASSWORD '${AHOY_DB_PASSWORD}';
CREATE DATABASE ahoy OWNER ahoy;
CREATE ROLE iamkit LOGIN PASSWORD '${IAMKIT_DB_PASSWORD}';
CREATE DATABASE iamkit OWNER iamkit;
CREATE DATABASE ahoy_test OWNER ahoy;
SQL
