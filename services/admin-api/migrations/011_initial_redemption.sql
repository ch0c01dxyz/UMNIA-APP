RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));

DO $install$ BEGIN
    IF to_regrole('umnia_admin_initial_redeemer') IS NULL THEN
        CREATE ROLE umnia_admin_initial_redeemer NOLOGIN;
        CREATE SCHEMA admin_initial AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname='admin_initial'
        AND nspowner='umnia_admin_migrator'::regrole AND obj_description(oid,'pg_namespace')='umnia-admin-initial-redemption-v1')
    THEN RAISE EXCEPTION 'Unrecognized initial redeemer role'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_initial_redeemer'
        AND (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member='umnia_admin_initial_redeemer'::regrole
           OR roleid='umnia_admin_initial_redeemer'::regrole)
    THEN RAISE EXCEPTION 'Unexpected initial redeemer role privileges'; END IF;
END $install$;

SET LOCAL ROLE umnia_admin_migrator;
SELECT obj_description('admin_initial'::regnamespace,'pg_namespace') IS NULL AS install_initial_redemption
\gset
COMMENT ON SCHEMA admin_initial IS 'umnia-admin-initial-redemption-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_initial_redeemer;
GRANT USAGE ON SCHEMA admin_initial TO umnia_admin_initial_redeemer;

\if :install_initial_redemption
-- Keep the receipt after reissue so unrecognized consumed grants still fail closed.
CREATE TABLE admin_initial.redemptions (
    grant_digest bytea PRIMARY KEY REFERENCES admin_auth.enrollment_grants(grant_digest) ON DELETE CASCADE,
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    authorization_version bigint NOT NULL CHECK (authorization_version > 0),
    session_digest bytea NOT NULL UNIQUE CHECK (octet_length(session_digest)=32 AND session_digest<>grant_digest),
    expires_at timestamptz NOT NULL
);
\endif

CREATE OR REPLACE FUNCTION admin_initial.require_redeemer()
RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF session_user <> 'umnia_admin_initial_redeemer' OR coalesce(SYSTEM_USER,'') NOT IN
       ('peer:umnia_admin_initial_redeemer','scram-sha-256:umnia_admin_initial_redeemer')
       OR NOT EXISTS (SELECT FROM pg_roles WHERE rolname=session_user AND rolcanlogin
           AND NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member=session_user::regrole OR roleid=session_user::regrole)
    THEN RAISE EXCEPTION 'Authenticated dedicated initial redeemer required' USING ERRCODE='42501'; END IF;
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Initial redemption requires READ COMMITTED isolation';
    END IF;
END $$;
REVOKE ALL ON FUNCTION admin_initial.require_redeemer() FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_initial.eligible(principal uuid)
RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT FROM admin_auth.principals p WHERE p.id=$1 AND p.status='pending' AND p.authorization_version=1)
       AND EXISTS (SELECT FROM admin_auth.audit_events e WHERE e.target_principal_id=$1
           AND e.action='pending_principal_registered' AND e.outcome='success')
       AND NOT EXISTS (SELECT FROM admin_auth.credentials c WHERE c.principal_id=$1)
       AND NOT EXISTS (SELECT FROM admin_auth.enrollment_grants g WHERE g.principal_id=$1
           AND (g.purpose='recover' OR (g.consumed_at IS NOT NULL AND NOT EXISTS
               (SELECT FROM admin_initial.redemptions r WHERE r.grant_digest=g.grant_digest
                AND r.principal_id=$1 AND r.authorization_version=1))))
$$;
REVOKE ALL ON FUNCTION admin_initial.eligible(uuid) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_recovery.issue_initial_grant(principal uuid, digest bytea)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    issued timestamptz;
BEGIN
    PERFORM admin_issuance.lock_activation('umnia_admin_grant_issuer', 'umnia_issue_', 'root');
    IF digest IS NULL OR octet_length(digest) <> 32 THEN RAISE EXCEPTION 'Invalid grant digest'; END IF;
    IF NOT admin_initial.eligible($1) THEN RAISE EXCEPTION 'Initial enrollment unavailable for this principal'; END IF;
    issued := clock_timestamp();
    UPDATE admin_auth.enrollment_grants g SET revoked_at=issued
        WHERE g.principal_id=$1 AND g.purpose='enroll' AND g.revoked_at IS NULL;
    INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,issued_at,expires_at)
        VALUES ($2,$1,'enroll',issued,issued + interval '10 minutes');
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,$1,'initial_grant_issued','success',gen_random_uuid());
END $$;

CREATE OR REPLACE FUNCTION admin_initial.redeem_initial_grant(grant_digest bytea, session_digest bytea)
RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    redeemed timestamptz;
BEGIN
    PERFORM admin_initial.require_redeemer();
    IF $2 IS NULL OR octet_length($2)<>32 OR $2=$1 THEN RETURN NULL; END IF;
    SELECT p.id INTO principal FROM admin_auth.principals p
        JOIN admin_auth.enrollment_grants g ON g.principal_id=p.id
        WHERE g.grant_digest=$1 AND g.purpose='enroll' FOR UPDATE OF p;
    IF NOT FOUND OR NOT admin_initial.eligible(principal) THEN RETURN NULL; END IF;
    redeemed := clock_timestamp();
    INSERT INTO admin_initial.redemptions(grant_digest,principal_id,authorization_version,session_digest,expires_at)
        SELECT g.grant_digest,p.id,p.authorization_version,$2,redeemed + interval '10 minutes'
        FROM admin_auth.enrollment_grants g JOIN admin_auth.principals p ON p.id=g.principal_id
        WHERE p.id=principal AND g.grant_digest=$1 AND g.purpose='enroll' AND g.revoked_at IS NULL
          AND g.consumed_at IS NULL AND g.issued_at<=redeemed AND g.expires_at>redeemed
        ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN NULL; END IF;
    UPDATE admin_auth.enrollment_grants g SET consumed_at=redeemed WHERE g.grant_digest=$1;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,'initial_grant_redeemed','success',gen_random_uuid());
    RETURN principal;
END $$;
REVOKE ALL ON FUNCTION admin_initial.redeem_initial_grant(bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_initial.redeem_initial_grant(bytea,bytea) TO umnia_admin_initial_redeemer;

CREATE OR REPLACE FUNCTION admin_initial.enrollment_principal(session_digest bytea)
RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_initial.require_redeemer();
    RETURN (SELECT r.principal_id FROM admin_initial.redemptions r
        JOIN admin_auth.enrollment_grants g ON g.grant_digest=r.grant_digest AND g.principal_id=r.principal_id
        JOIN admin_auth.principals p ON p.id=r.principal_id AND p.authorization_version=r.authorization_version
        WHERE r.session_digest=$1 AND r.expires_at>clock_timestamp() AND g.purpose='enroll'
          AND g.consumed_at IS NOT NULL AND g.revoked_at IS NULL AND admin_initial.eligible(p.id));
END $$;
REVOKE ALL ON FUNCTION admin_initial.enrollment_principal(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_initial.enrollment_principal(bytea) TO umnia_admin_initial_redeemer;

DO $verify$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    tbl regclass := 'admin_initial.redemptions'::regclass;
    fn record;
BEGIN
    IF EXISTS (SELECT FROM pg_namespace n, LATERAL aclexplode(n.nspacl) a WHERE n.oid='admin_initial'::regnamespace
        AND a.grantee<>owner_id AND (a.grantee<>'umnia_admin_initial_redeemer'::regrole OR a.privilege_type<>'USAGE' OR a.is_grantable))
       OR NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c, LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c, LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected initial redemption schema or table privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_initial.require_redeemer()'::regprocedure,false),
        ('admin_initial.eligible(uuid)'::regprocedure,false),
        ('admin_initial.redeem_initial_grant(bytea,bytea)'::regprocedure,true),
        ('admin_initial.enrollment_principal(bytea)'::regprocedure,true)
    ) v(proc,callable) LOOP
        IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE p.oid=fn.proc AND (p.proowner<>owner_id OR (a.grantee<>owner_id
            AND (NOT fn.callable OR a.grantee<>'umnia_admin_initial_redeemer'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected initial redemption function owner or privileges'; END IF;
    END LOOP;
END $verify$;
