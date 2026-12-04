RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
DO $roles$
BEGIN
    IF current_database() <> 'umnia_admin' THEN RAISE EXCEPTION 'Expected Admin database'; END IF;
    IF to_regrole('umnia_admin_recovery') IS NULL THEN
        CREATE ROLE umnia_admin_recovery NOLOGIN;
        CREATE SCHEMA admin_recovery AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (
        SELECT FROM pg_namespace WHERE nspname = 'admin_recovery'
          AND nspowner = 'umnia_admin_migrator'::regrole
          AND obj_description(oid, 'pg_namespace') = 'umnia-admin-recovery-v1'
    ) THEN RAISE EXCEPTION 'Unrecognized recovery role'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_admin_recovery'
               AND (rolcanlogin OR rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member = 'umnia_admin_recovery'::regrole)
    THEN RAISE EXCEPTION 'Unexpected recovery role privileges'; END IF;
END;
$roles$;

SET LOCAL ROLE umnia_admin_migrator;
COMMENT ON SCHEMA admin_recovery IS 'umnia-admin-recovery-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_recovery;
GRANT USAGE ON SCHEMA admin_recovery TO umnia_admin_recovery;

CREATE OR REPLACE FUNCTION admin_recovery.invalidate_after_restore(case_id uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $revoke$
DECLARE
    previous_operator text;
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member = r.oid
        WHERE r.rolname = session_user AND r.rolname ~ '^umnia_recover_[a-z0-9_]+$'
          AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolreplication OR r.rolcreatedb OR r.rolbypassrls)
          AND m.roleid = 'umnia_admin_recovery'::regrole AND NOT m.admin_option
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.member = r.oid AND x.roleid <> m.roleid)
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.roleid = r.oid)
    ) THEN RAISE EXCEPTION 'Dedicated recovery login required' USING ERRCODE = '42501'; END IF;
    IF case_id IS NULL THEN RAISE EXCEPTION 'A restore case ID is required'; END IF;
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Restore invalidation requires READ COMMITTED isolation';
    END IF;
    LOCK TABLE admin_auth.principals, admin_auth.credentials, admin_auth.enrollment_grants,
               admin_auth.challenges, admin_auth.sessions, admin_auth.audit_events IN EXCLUSIVE MODE;
    SELECT operator_identity INTO previous_operator FROM admin_auth.audit_events
        WHERE action = 'restore_access_invalidated' AND correlation_id = case_id;
    IF FOUND THEN
        IF previous_operator IS DISTINCT FROM session_user THEN
            RAISE EXCEPTION 'Restore case belongs to a different operator';
        END IF;
        RETURN;
    END IF;
    INSERT INTO admin_auth.audit_events(operator_identity, action, outcome, correlation_id, reason)
    VALUES (session_user, 'restore_access_invalidated', 'success', case_id, 'Database restore');
    UPDATE admin_auth.principals SET status = 'disabled', authorization_version = authorization_version + 1;
    UPDATE admin_auth.credentials SET revoked_at = now() WHERE revoked_at IS NULL;
    UPDATE admin_auth.enrollment_grants SET revoked_at = now() WHERE revoked_at IS NULL;
    UPDATE admin_auth.challenges SET consumed_at = now() WHERE consumed_at IS NULL;
    UPDATE admin_auth.sessions SET revoked_at = now() WHERE revoked_at IS NULL;
END;
$revoke$;
REVOKE ALL ON FUNCTION admin_recovery.invalidate_after_restore(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.invalidate_after_restore(uuid) TO umnia_admin_recovery;
