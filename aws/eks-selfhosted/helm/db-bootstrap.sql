-- Run once per deploy by the bootstrap Job, as the RDS master user, with
--   APP_PASSWORD=... psql -f db-bootstrap.sql
--
-- The password comes from the environment through \getenv (psql 15+; the Job
-- runs postgres:16-alpine), NOT `psql -v app_password=...`: anything on the
-- command line is readable in /proc/<pid>/cmdline by anything in the pod, and
-- deploy.sh promises secrets never pass through argv.
--
-- Idempotent: safe to re-run, and deploy.sh re-runs it on every deploy so a
-- rotated application password is re-applied to the role.
--
-- Creates a least-privilege `temporal` LOGIN role (no CREATEDB, no CREATEROLE)
-- and the two databases it owns. Temporal's schema tool then creates tables
-- as that role. The master credential is used for this and nothing else.

\set ON_ERROR_STOP on

\getenv app_password APP_PASSWORD
-- Refuse to continue without it. An unset psql variable is NOT an error:
-- :'app_password' would go to the server as the literal text
-- ":'app_password'" and become the role's password.
\if :{?app_password}
\else
  \warn 'APP_PASSWORD is not set in the environment'
  DO $$ BEGIN RAISE EXCEPTION 'APP_PASSWORD is not set'; END $$;
\endif
SELECT length(:'app_password') >= 16 AS app_password_ok \gset
\if :app_password_ok
\else
  DO $$ BEGIN RAISE EXCEPTION 'APP_PASSWORD is shorter than 16 characters'; END $$;
\endif

SELECT 'CREATE ROLE temporal LOGIN'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'temporal')
\gexec

-- Outside a DO block so psql can interpolate the variable; :'x' quotes it as a
-- literal, so the password never needs escaping.
ALTER ROLE temporal WITH LOGIN PASSWORD :'app_password';

-- On RDS the master user is not a superuser. To create a database OWNED BY
-- another role it must be a member of that role.
GRANT temporal TO CURRENT_USER;

SELECT 'CREATE DATABASE temporal OWNER temporal'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'temporal')
\gexec

SELECT 'CREATE DATABASE temporal_visibility OWNER temporal'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'temporal_visibility')
\gexec

-- Nobody else connects to Temporal's databases.
REVOKE CONNECT ON DATABASE temporal FROM PUBLIC;
REVOKE CONNECT ON DATABASE temporal_visibility FROM PUBLIC;
