RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

CREATE TABLE IF NOT EXISTS admin_signin.backup_retention (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    days integer NOT NULL DEFAULT 7 CHECK (days > 0)
);
INSERT INTO admin_signin.backup_retention DEFAULT VALUES ON CONFLICT (singleton) DO NOTHING;

CREATE OR REPLACE FUNCTION admin_signin.backup_retention_days(session_digest bytea)
RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    IF admin_signin.lock_session($1) IS NULL THEN RETURN NULL; END IF;
    RETURN (SELECT days FROM admin_signin.backup_retention WHERE singleton);
END $$;

CREATE OR REPLACE FUNCTION admin_signin.set_backup_retention_days(session_digest bytea, csrf_digest bytea, requested_days integer)
RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    previous_days integer;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_session($1);
    IF principal IS NULL OR NOT EXISTS (
        SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2
    ) THEN RETURN NULL; END IF;
    IF requested_days IS NULL OR requested_days < 1 THEN
        RAISE EXCEPTION 'Backup retention must be a positive number of days' USING ERRCODE='22023';
    END IF;
    SELECT days INTO STRICT previous_days FROM admin_signin.backup_retention WHERE singleton FOR UPDATE;
    IF previous_days <> requested_days THEN
        UPDATE admin_signin.backup_retention SET days=requested_days WHERE singleton;
        INSERT INTO admin_auth.audit_events(actor_principal_id,action,outcome,correlation_id,reason)
            VALUES (principal,'backup_retention_changed','success',gen_random_uuid(),
                    format('days: %s -> %s', previous_days, requested_days));
    END IF;
    RETURN requested_days;
END $$;

REVOKE ALL ON FUNCTION admin_signin.backup_retention_days(bytea),
    admin_signin.set_backup_retention_days(bytea,bytea,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_signin.backup_retention_days(bytea),
    admin_signin.set_backup_retention_days(bytea,bytea,integer) TO umnia_admin_signin;

DO $verify$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    tbl regclass := 'admin_signin.backup_retention'::regclass;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c,LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c,LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_proc p,LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
           WHERE p.oid IN ('admin_signin.backup_retention_days(bytea)'::regprocedure,
                           'admin_signin.set_backup_retention_days(bytea,bytea,integer)'::regprocedure)
           AND (p.proowner<>owner_id OR (a.grantee<>owner_id AND
               (a.grantee<>'umnia_admin_signin'::regrole OR a.privilege_type<>'EXECUTE' OR a.is_grantable))))
    THEN RAISE EXCEPTION 'Unexpected backup retention privileges'; END IF;
END $verify$;
