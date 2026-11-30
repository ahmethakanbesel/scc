#!/bin/sh
# Creates the two service databases and the two roles (DECISIONS.md, 32):
#   scc_owner owns the tables and runs migrations; scc_app is what services connect as (no BYPASSRLS).
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE scc_owner LOGIN PASSWORD '${SCC_OWNER_PASSWORD}';
CREATE ROLE scc_app LOGIN PASSWORD '${SCC_APP_PASSWORD}' NOBYPASSRLS;
CREATE DATABASE api OWNER scc_owner;
CREATE DATABASE sender OWNER scc_owner;
SQL
for db in api sender; do
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$db" <<SQL
REVOKE ALL ON SCHEMA public FROM PUBLIC;
ALTER SCHEMA public OWNER TO scc_owner;
GRANT USAGE ON SCHEMA public TO scc_app;
GRANT CONNECT ON DATABASE $db TO scc_app;
SQL
done
