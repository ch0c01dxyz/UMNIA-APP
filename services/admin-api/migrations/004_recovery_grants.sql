RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));

DO $install$
BEGIN
    IF current_database() <> 'umnia_admin' THEN RAISE EXCEPTION 'Expected Admin database'; END IF;
    IF to_regrole('umnia_admin_grant_issuer') IS NULL THEN
        CREATE ROLE umnia_admin_grant_issuer NOLOGIN;
        CREATE SCHEMA admin_issuance AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (
        SELECT FROM pg_namespace WHERE nspname = 'admin_issuance'
          AND nspowner = 'umnia_admin_migrator'::regrole
          AND obj_description(oid, 'pg_namespace') = 'umnia-admin-issuance-v1'
    ) THEN RAISE EXCEPTION 'Unrecognized issuer role'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_admin_grant_issuer'
               AND (rolcanlogin OR rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member = 'umnia_admin_grant_issuer'::regrole)
    THEN RAISE EXCEPTION 'Unexpected issuer role privileges'; END IF;
END;
$install$;
SET LOCAL ROLE umnia_admin_migrator;
SELECT obj_description('admin_issuance'::regnamespace,'pg_namespace') IS NULL AS install_issuance
\gset
COMMENT ON SCHEMA admin_issuance IS 'umnia-admin-issuance-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_grant_issuer;
GRANT USAGE ON SCHEMA admin_recovery TO umnia_admin_grant_issuer;

\if :install_issuance
CREATE TABLE admin_issuance.current_restore (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    case_id uuid UNIQUE NOT NULL
);
CREATE TABLE admin_issuance.approvals (
    principal_id uuid PRIMARY KEY REFERENCES admin_auth.principals(id),
    case_id uuid NOT NULL REFERENCES admin_issuance.current_restore(case_id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

\endif

-- Migration 003 emits this event once per fresh case, under its revocation locks.
-- Never infer the latest case from audit timestamps on retained installations.
CREATE OR REPLACE FUNCTION admin_issuance.track_restore() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    DELETE FROM admin_issuance.current_restore;
    INSERT INTO admin_issuance.current_restore(case_id) VALUES (NEW.correlation_id);
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION admin_issuance.track_restore() FROM PUBLIC;
CREATE OR REPLACE TRIGGER track_restore AFTER INSERT ON admin_auth.audit_events FOR EACH ROW
    WHEN (NEW.action = 'restore_access_invalidated' AND NEW.outcome = 'success')
    EXECUTE FUNCTION admin_issuance.track_restore();

CREATE OR REPLACE FUNCTION admin_issuance.check_request(case_id uuid, principal uuid, role_name regrole, login_prefix text)
RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member = r.oid
        WHERE r.rolname = session_user AND r.rolname ~ ('^' || login_prefix || '[a-z0-9_]+$')
          AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
          AND m.roleid = role_name AND NOT m.admin_option
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.member = r.oid AND x.roleid <> m.roleid)
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.roleid = r.oid)
    ) THEN RAISE EXCEPTION 'Dedicated operator login required' USING ERRCODE = '42501'; END IF;
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Recovery requires READ COMMITTED isolation';
    END IF;
    PERFORM FROM admin_auth.principals p WHERE p.id = principal AND p.status = 'disabled' FOR UPDATE;
    IF NOT FOUND OR NOT EXISTS (SELECT FROM admin_issuance.current_restore c WHERE c.case_id = $1)
    THEN RAISE EXCEPTION 'No current restore for this disabled principal'; END IF;
END $$;
REVOKE ALL ON FUNCTION admin_issuance.check_request(uuid,uuid,regrole,text) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_recovery.approve_restore_grant(case_id uuid, principal uuid)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_issuance.check_request(case_id, principal, 'umnia_admin_recovery', 'umnia_recover_');
    IF coalesce(SYSTEM_USER, '') NOT IN ('peer:' || session_user, 'scram-sha-256:' || session_user) THEN
        RAISE EXCEPTION 'Authenticated recovery operator connection required' USING ERRCODE = '42501';
    END IF;
    UPDATE admin_auth.enrollment_grants SET revoked_at = clock_timestamp()
        WHERE principal_id = principal AND consumed_at IS NULL AND revoked_at IS NULL;
    INSERT INTO admin_issuance.approvals(principal_id, case_id, expires_at)
        VALUES (principal, case_id, clock_timestamp() + interval '10 minutes')
        ON CONFLICT (principal_id) DO UPDATE SET case_id = EXCLUDED.case_id, expires_at = EXCLUDED.expires_at;
    INSERT INTO admin_auth.audit_events(operator_identity, target_principal_id, action, outcome, correlation_id)
        VALUES (session_user, principal, 'restore_grant_approved', 'success', case_id);
END $$;
REVOKE ALL ON FUNCTION admin_recovery.approve_restore_grant(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.approve_restore_grant(uuid,uuid) TO umnia_admin_recovery;

CREATE OR REPLACE FUNCTION admin_recovery.issue_restore_grant(case_id uuid, principal uuid, digest bytea)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    issued timestamptz;
BEGIN
    PERFORM admin_issuance.check_request(case_id, principal, 'umnia_admin_grant_issuer', 'umnia_issue_');
    IF coalesce(SYSTEM_USER, '') NOT IN ('peer:root', 'scram-sha-256:' || session_user) THEN
        RAISE EXCEPTION 'Authenticated issuer connection required' USING ERRCODE = '42501';
    END IF;
    IF digest IS NULL OR octet_length(digest) <> 32 THEN RAISE EXCEPTION 'Invalid grant digest'; END IF;
    issued := clock_timestamp();
    DELETE FROM admin_issuance.approvals a
        WHERE a.principal_id = principal AND a.case_id = $1 AND a.expires_at > issued;
    IF NOT FOUND THEN RAISE EXCEPTION 'Fresh recovery approval required'; END IF;
    INSERT INTO admin_auth.enrollment_grants(grant_digest, principal_id, purpose, issued_at, expires_at)
        VALUES (digest, principal, 'recover', issued, issued + interval '10 minutes');
    INSERT INTO admin_auth.audit_events(operator_identity, target_principal_id, action, outcome, correlation_id)
        VALUES (session_user, principal, 'restore_grant_issued', 'success', case_id);
END $$;
REVOKE ALL ON FUNCTION admin_recovery.issue_restore_grant(uuid,uuid,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.issue_restore_grant(uuid,uuid,bytea) TO umnia_admin_grant_issuer;

DO $verify$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    tbl regclass;
    fn record;
BEGIN
    IF EXISTS (SELECT FROM pg_namespace n, LATERAL aclexplode(n.nspacl) a
               WHERE n.oid='admin_issuance'::regnamespace AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected issuer schema privileges'; END IF;
    FOREACH tbl IN ARRAY ARRAY['admin_issuance.current_restore'::regclass, 'admin_issuance.approvals'::regclass] LOOP
        IF NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
           OR EXISTS (SELECT FROM pg_class c, LATERAL aclexplode(c.relacl) a
                      WHERE c.oid=tbl AND a.grantee<>owner_id)
           OR EXISTS (SELECT FROM pg_attribute c, LATERAL aclexplode(c.attacl) a
                      WHERE c.attrelid=tbl AND a.grantee<>owner_id)
        THEN RAISE EXCEPTION 'Unexpected issuance table owner or privileges'; END IF;
    END LOOP;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_issuance.track_restore()'::regprocedure, 0::oid),
        ('admin_issuance.check_request(uuid,uuid,regrole,text)'::regprocedure, 0::oid),
        ('admin_recovery.approve_restore_grant(uuid,uuid)'::regprocedure, 'umnia_admin_recovery'::regrole::oid),
        ('admin_recovery.issue_restore_grant(uuid,uuid,bytea)'::regprocedure, 'umnia_admin_grant_issuer'::regrole::oid)
    ) v(proc, allowed) LOOP
        IF NOT EXISTS (SELECT FROM pg_proc WHERE oid=fn.proc AND proowner=owner_id)
           OR EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
                      WHERE p.oid=fn.proc AND a.grantee<>owner_id
                        AND (fn.allowed=0 OR a.grantee<>fn.allowed OR a.is_grantable))
        THEN RAISE EXCEPTION 'Unexpected issuance function owner or privileges'; END IF;
    END LOOP;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='admin_auth.audit_events'::regclass
                   AND tgname='track_restore' AND tgenabled IN ('O','A'))
    THEN RAISE EXCEPTION 'Restore case tracking must be enabled'; END IF;
END;
$verify$;
