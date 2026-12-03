-- Run as the actual Admin API login after provisioning and again after replay.
DO $test$
DECLARE
    relation record;
    checked_tables integer := 0;
BEGIN
    IF current_database() <> 'umnia_admin' OR current_user <> 'umnia_admin'
        OR session_user <> current_user THEN
        RAISE EXCEPTION 'run the schema checks through the Admin runtime login';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_roles
        WHERE rolname = 'umnia_admin_migrator' AND NOT (
            rolcanlogin OR rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls
        )
    ) OR pg_has_role(current_user, 'umnia_admin_migrator', 'SET') THEN
        RAISE EXCEPTION 'migration role attributes or membership violate the Admin boundary';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_database
        WHERE datname = current_database() AND datdba = 'umnia_admin_migrator'::regrole
    ) OR NOT EXISTS (
        SELECT 1 FROM pg_namespace
        WHERE nspname = 'admin_auth' AND nspowner = 'umnia_admin_migrator'::regrole
    ) THEN
        RAISE EXCEPTION 'expected migration ownership of the Admin database and schema';
    END IF;

    IF has_database_privilege(current_database(), 'CREATE')
        OR has_schema_privilege('admin_auth', 'CREATE')
        OR has_schema_privilege('public', 'CREATE') THEN
        RAISE EXCEPTION 'Admin runtime can create database or schema objects';
    END IF;

    FOR relation IN
        SELECT c.oid, c.relname, c.relowner
        FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = 'admin_auth' AND c.relkind = 'r'
          AND c.relname IN ('principals', 'credentials', 'audit_events', 'enrollment_grants', 'challenges', 'sessions')
    LOOP
        checked_tables := checked_tables + 1;
        IF relation.relowner <> 'umnia_admin_migrator'::regrole
            OR has_table_privilege(relation.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
            OR has_any_column_privilege(relation.oid, 'SELECT, INSERT, UPDATE, REFERENCES') THEN
            RAISE EXCEPTION 'unexpected owner or runtime privileges on admin_auth.%', relation.relname;
        END IF;
    END LOOP;
    IF checked_tables <> 6 THEN
        RAISE EXCEPTION 'expected six Admin authentication tables, found %', checked_tables;
    END IF;

    IF EXISTS (
        SELECT 1 FROM pg_database WHERE datname = 'umnia_business' AND has_database_privilege(oid, 'CONNECT')
    ) THEN
        RAISE EXCEPTION 'Admin runtime can connect to the Business database';
    END IF;
END
$test$;
