RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));

DO $install$
BEGIN
    IF current_database() <> 'umnia_admin' THEN RAISE EXCEPTION 'Expected Admin database'; END IF;
    IF to_regrole('umnia_admin_redeemer') IS NULL THEN
        CREATE ROLE umnia_admin_redeemer NOLOGIN;
        CREATE SCHEMA admin_redemption AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (
        SELECT FROM pg_namespace WHERE nspname = 'admin_redemption'
          AND nspowner = 'umnia_admin_migrator'::regrole
          AND obj_description(oid, 'pg_namespace') = 'umnia-admin-redemption-v1'
    ) THEN RAISE EXCEPTION 'Unrecognized redeemer role'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_admin_redeemer'
               AND (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member = 'umnia_admin_redeemer'::regrole
                                               OR roleid = 'umnia_admin_redeemer'::regrole)
    THEN RAISE EXCEPTION 'Unexpected redeemer role privileges'; END IF;
END $install$;

SET LOCAL ROLE umnia_admin_migrator;
SELECT obj_description('admin_redemption'::regnamespace,'pg_namespace') IS NULL AS install_redemption
\gset
COMMENT ON SCHEMA admin_redemption IS 'umnia-admin-redemption-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_redeemer;
GRANT USAGE ON SCHEMA admin_redemption TO umnia_admin_redeemer;

\if :install_redemption
CREATE TABLE admin_redemption.bindings (
    principal_id uuid PRIMARY KEY REFERENCES admin_auth.principals(id),
    case_id uuid NOT NULL REFERENCES admin_issuance.current_restore(case_id) ON DELETE CASCADE,
    authorization_version bigint NOT NULL,
    grant_digest bytea UNIQUE NOT NULL REFERENCES admin_auth.enrollment_grants(grant_digest) ON DELETE CASCADE,
    session_digest bytea UNIQUE CHECK (octet_length(session_digest) = 32),
    expires_at timestamptz,
    CHECK ((session_digest IS NULL) = (expires_at IS NULL))
);
\else
-- Refuse to bless retained sessions if either binding or revocation was disabled.
DO $retained$
BEGIN
    IF EXISTS (SELECT FROM (VALUES
        ('admin_auth.enrollment_grants'::regclass, 'bind_issued_grant', 'admin_redemption.bind_issued_grant()'::regprocedure),
        ('admin_issuance.approvals'::regclass, 'revoke_on_approval', 'admin_redemption.revoke_on_approval()'::regprocedure)
    ) expected(rel, trigger_name, proc)
    WHERE NOT EXISTS (SELECT FROM pg_trigger t WHERE t.tgrelid = expected.rel AND t.tgname = expected.trigger_name
                      AND t.tgfoid = expected.proc AND t.tgenabled IN ('O','A') AND NOT t.tgisinternal))
    THEN RAISE EXCEPTION 'Missing or disabled recovery redemption trigger'; END IF;
END $retained$;
\endif

-- Only grants issued with a known case and principal version can be redeemed.
CREATE OR REPLACE FUNCTION admin_redemption.bind_issued_grant() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    INSERT INTO admin_redemption.bindings(principal_id, case_id, authorization_version, grant_digest)
        SELECT p.id, c.case_id, p.authorization_version, NEW.grant_digest FROM admin_auth.principals p
        CROSS JOIN admin_issuance.current_restore c WHERE p.id = NEW.principal_id AND p.status = 'disabled';
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.bind_issued_grant() FROM PUBLIC;
CREATE OR REPLACE TRIGGER bind_issued_grant AFTER INSERT ON admin_auth.enrollment_grants FOR EACH ROW
    WHEN (NEW.purpose = 'recover') EXECUTE FUNCTION admin_redemption.bind_issued_grant();

CREATE OR REPLACE FUNCTION admin_redemption.revoke_on_approval() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    DELETE FROM admin_redemption.bindings WHERE principal_id = NEW.principal_id;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.revoke_on_approval() FROM PUBLIC;
CREATE OR REPLACE TRIGGER revoke_on_approval AFTER INSERT OR UPDATE ON admin_issuance.approvals
    FOR EACH ROW EXECUTE FUNCTION admin_redemption.revoke_on_approval();

CREATE OR REPLACE FUNCTION admin_redemption.require_redeemer() RETURNS void
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF session_user <> 'umnia_admin_redeemer' OR coalesce(SYSTEM_USER, '') NOT IN
       ('peer:umnia_admin_redeemer','scram-sha-256:umnia_admin_redeemer')
       OR NOT EXISTS (SELECT FROM pg_roles WHERE rolname = session_user AND rolcanlogin AND NOT
                      (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member = session_user::regrole OR roleid = session_user::regrole)
    THEN RAISE EXCEPTION 'Authenticated dedicated redeemer required' USING ERRCODE = '42501'; END IF;
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Redemption requires READ COMMITTED isolation';
    END IF;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.require_redeemer() FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_redemption.redeem_restore_grant(case_id uuid, grant_digest bytea, session_digest bytea)
RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    version bigint;
    redeemed timestamptz;
BEGIN
    PERFORM admin_redemption.require_redeemer();
    IF $3 IS NULL OR octet_length($3) <> 32 OR $2 = $3 THEN RETURN NULL; END IF;

    -- All approval and issue operations take the same principal lock first.
    SELECT p.id, p.authorization_version INTO principal, version
        FROM admin_auth.principals p JOIN admin_redemption.bindings b ON b.principal_id = p.id
        WHERE b.case_id = $1 AND b.grant_digest = $2 AND p.status = 'disabled' FOR UPDATE OF p;
    IF NOT FOUND THEN RETURN NULL; END IF;
    redeemed := clock_timestamp();
    UPDATE admin_auth.enrollment_grants g SET consumed_at = redeemed
        FROM admin_redemption.bindings b WHERE g.grant_digest = $2 AND b.grant_digest = g.grant_digest
          AND g.principal_id = principal AND b.case_id = $1 AND b.authorization_version = version
          AND b.session_digest IS NULL AND g.purpose = 'recover' AND g.revoked_at IS NULL
          AND g.consumed_at IS NULL AND g.issued_at <= redeemed AND g.expires_at > redeemed;
    IF NOT FOUND THEN RETURN NULL; END IF;
    UPDATE admin_redemption.bindings b SET session_digest = $3, expires_at = redeemed + interval '10 minutes'
        WHERE b.principal_id = principal;
    INSERT INTO admin_auth.audit_events(operator_identity, target_principal_id, action, outcome, correlation_id)
        VALUES (session_user, principal, 'restore_grant_redeemed', 'success', $1);
    RETURN principal;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.redeem_restore_grant(uuid,bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.redeem_restore_grant(uuid,bytea,bytea) TO umnia_admin_redeemer;

CREATE OR REPLACE FUNCTION admin_redemption.recovery_principal(case_id uuid, session_digest bytea)
RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_redemption.require_redeemer();
    RETURN (SELECT p.id FROM admin_redemption.bindings b JOIN admin_auth.principals p ON p.id = b.principal_id
        JOIN admin_auth.enrollment_grants g ON g.grant_digest = b.grant_digest
        WHERE b.case_id = $1 AND b.session_digest = $2 AND b.expires_at > clock_timestamp()
          AND p.status = 'disabled' AND p.authorization_version = b.authorization_version
          AND g.consumed_at IS NOT NULL AND g.revoked_at IS NULL);
END $$;
REVOKE ALL ON FUNCTION admin_redemption.recovery_principal(uuid,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.recovery_principal(uuid,bytea) TO umnia_admin_redeemer;

DO $verify$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    service_id oid := 'umnia_admin_redeemer'::regrole;
    tbl regclass := 'admin_redemption.bindings'::regclass;
    fn record;
BEGIN
    IF EXISTS (SELECT FROM pg_namespace n, LATERAL aclexplode(n.nspacl) a
               WHERE n.oid='admin_redemption'::regnamespace AND a.grantee<>owner_id
                 AND (a.grantee<>service_id OR a.privilege_type<>'USAGE' OR a.is_grantable))
       OR NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c, LATERAL aclexplode(c.relacl) a
                  WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c, LATERAL aclexplode(c.attacl) a
                  WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected redemption schema or table privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_redemption.bind_issued_grant()'::regprocedure, false),
        ('admin_redemption.revoke_on_approval()'::regprocedure, false),
        ('admin_redemption.require_redeemer()'::regprocedure, false),
        ('admin_redemption.redeem_restore_grant(uuid,bytea,bytea)'::regprocedure, true),
        ('admin_redemption.recovery_principal(uuid,bytea)'::regprocedure, true)
    ) v(proc, callable) LOOP
        IF NOT EXISTS (SELECT FROM pg_proc WHERE oid=fn.proc AND proowner=owner_id)
           OR EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
                      WHERE p.oid=fn.proc AND a.grantee<>owner_id
                        AND (NOT fn.callable OR a.grantee<>service_id OR a.is_grantable))
        THEN RAISE EXCEPTION 'Unexpected redemption function owner or privileges'; END IF;
    END LOOP;
END $verify$;
