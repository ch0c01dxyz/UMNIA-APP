RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema',0));

DO $$ BEGIN
    IF to_regrole('umnia_backup_policy_reader') IS NULL THEN
        CREATE ROLE umnia_backup_policy_reader NOLOGIN;
        CREATE SCHEMA admin_backup_policy AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname='admin_backup_policy'
        AND nspowner='umnia_admin_migrator'::regrole AND obj_description(oid,'pg_namespace')='umnia-backup-policy-reader-v1')
    THEN RAISE EXCEPTION 'Unrecognized backup policy reader installation'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_backup_policy_reader' AND
        (rolcanlogin OR rolsuper OR rolbypassrls OR rolreplication OR rolcreatedb OR rolcreaterole))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member='umnia_backup_policy_reader'::regrole)
    THEN RAISE EXCEPTION 'Unexpected backup policy reader privileges'; END IF;
END $$;

SET LOCAL ROLE umnia_admin_migrator;
COMMENT ON SCHEMA admin_backup_policy IS 'umnia-backup-policy-reader-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_backup_policy_reader;
GRANT USAGE ON SCHEMA admin_backup_policy TO umnia_backup_policy_reader;

CREATE OR REPLACE FUNCTION admin_backup_policy.retention_days() RETURNS integer
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
AS $$ SELECT days FROM admin_signin.backup_retention WHERE singleton $$;
REVOKE ALL ON FUNCTION admin_backup_policy.retention_days() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_backup_policy.retention_days() TO umnia_backup_policy_reader;

DO $verify$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    reader_id oid := 'umnia_backup_policy_reader'::regrole;
BEGIN
    IF EXISTS (SELECT FROM pg_namespace n,LATERAL aclexplode(n.nspacl) a
        WHERE n.nspname='admin_backup_policy' AND a.grantee<>owner_id
        AND (a.grantee<>reader_id OR a.privilege_type<>'USAGE' OR a.is_grantable))
       OR EXISTS (SELECT FROM pg_proc p,LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
        WHERE p.oid='admin_backup_policy.retention_days()'::regprocedure AND (p.proowner<>owner_id
        OR (a.grantee<>owner_id AND (a.grantee<>reader_id OR a.privilege_type<>'EXECUTE' OR a.is_grantable))))
    THEN RAISE EXCEPTION 'Unexpected backup policy function or schema privileges'; END IF;
END $verify$;
