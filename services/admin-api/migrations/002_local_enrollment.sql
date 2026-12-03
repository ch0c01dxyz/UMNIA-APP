-- Use the same transaction and bootstrap identity as 001_admin_auth.sql.
RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
DO $roles$
BEGIN
    IF current_database() <> 'umnia_admin' THEN
        RAISE EXCEPTION 'Expected Admin database';
    END IF;
    IF to_regrole('umnia_admin_enrollment') IS NULL THEN
        CREATE ROLE umnia_admin_enrollment NOLOGIN;
        CREATE SCHEMA admin_provision AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (
        SELECT FROM pg_namespace WHERE nspname = 'admin_provision'
          AND nspowner = 'umnia_admin_migrator'::regrole
          AND obj_description(oid, 'pg_namespace') = 'umnia-admin-enrollment-v1'
    ) THEN
        RAISE EXCEPTION 'Unrecognized enrollment role';
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_admin_enrollment'
               AND (rolcanlogin OR rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member = 'umnia_admin_enrollment'::regrole)
    THEN RAISE EXCEPTION 'Unexpected enrollment role privileges'; END IF;
    IF to_regprocedure('admin_provision.issue_initial_grant(uuid,text,bytea,bytea,text)') IS NOT NULL THEN
        RAISE EXCEPTION 'Unsupported prototype enrollment function in Admin database';
    END IF;
END;
$roles$;
SET LOCAL ROLE umnia_admin_migrator;
COMMENT ON SCHEMA admin_provision IS 'umnia-admin-enrollment-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_enrollment;
GRANT USAGE ON SCHEMA admin_provision TO umnia_admin_enrollment;

CREATE OR REPLACE FUNCTION admin_provision.register_pending(
    target uuid, label text, handle bytea, case_reason text
) RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $issue$
DECLARE
    p admin_auth.principals%ROWTYPE;
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member = r.oid
        WHERE r.rolname = session_user AND r.rolname ~ '^umnia_enroll_[a-z0-9_]+$'
          AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
          AND m.roleid = 'umnia_admin_enrollment'::regrole AND NOT m.admin_option
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.member = r.oid AND x.roleid <> m.roleid)
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.roleid = r.oid)
    ) THEN RAISE EXCEPTION 'Dedicated enrollment login required' USING ERRCODE = '42501'; END IF;
    IF target IS NULL OR label IS NULL OR length(trim(label)) NOT BETWEEN 1 AND 128
       OR case_reason IS NULL OR length(trim(case_reason)) NOT BETWEEN 1 AND 256
       OR label ~ '[[:cntrl:]]' OR case_reason ~ '[[:cntrl:]]'
       OR handle IS NULL OR octet_length(handle) <> 32
    THEN RAISE EXCEPTION 'Invalid enrollment request'; END IF;
    INSERT INTO admin_auth.principals(id, user_handle, display_label, platform_role)
    VALUES (target, handle, trim(label), 'PLATFORM_OWNER') ON CONFLICT (id) DO NOTHING;
    IF FOUND THEN
        INSERT INTO admin_auth.audit_events(operator_identity, target_principal_id, action, outcome, correlation_id, reason)
        VALUES (session_user, target, 'pending_principal_registered', 'success', gen_random_uuid(), trim(case_reason));
        RETURN;
    END IF;
    SELECT * INTO STRICT p FROM admin_auth.principals WHERE id = target FOR UPDATE;
    IF p.status <> 'pending' OR p.display_label <> trim(label) THEN
        RAISE EXCEPTION 'Initial enrollment unavailable for this principal';
    END IF;
END;
$issue$;
REVOKE ALL ON FUNCTION admin_provision.register_pending(uuid,text,bytea,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_provision.register_pending(uuid,text,bytea,text) TO umnia_admin_enrollment;
