RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- The trusted caller must independently verify the surviving credential and
-- authorize the reported loss. This internal operation is never a login endpoint.
CREATE OR REPLACE FUNCTION admin_auth.revoke_lost_key(principal uuid, expected_version bigint,
    surviving_credential bytea, lost_credential bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    revoked timestamptz;
BEGIN
    IF current_setting('transaction_isolation')<>'read committed' THEN
        RAISE EXCEPTION 'Admin key revocation requires READ COMMITTED';
    END IF;
    PERFORM FROM admin_auth.principals p WHERE p.id=$1 AND p.status='active'
        AND p.authorization_version=$2 FOR UPDATE;
    IF NOT FOUND THEN RETURN false; END IF;

    -- The principal lock also fences FK inserts for this principal. Lock even
    -- retired credentials so their state cannot change while checking the pair.
    PERFORM FROM admin_auth.credentials c WHERE c.principal_id=$1 ORDER BY c.credential_id FOR UPDATE;
    IF NOT admin_issuance.verified_pair($1,$3,$4) THEN RETURN false; END IF;

    revoked := clock_timestamp();
    UPDATE admin_auth.credentials c SET revoked_at=revoked WHERE c.principal_id=$1 AND c.credential_id=$4;
    UPDATE admin_auth.principals p SET authorization_version=p.authorization_version+1 WHERE p.id=$1;
    UPDATE admin_auth.sessions s SET revoked_at=revoked WHERE s.principal_id=$1 AND s.revoked_at IS NULL;
    INSERT INTO admin_auth.audit_events(recorded_at,operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (revoked,session_user,$1,'admin_lost_key_revoked','success',gen_random_uuid());
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_auth.revoke_lost_key(uuid,bigint,bytea,bytea) FROM PUBLIC;

DO $verify$ BEGIN
    IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
        WHERE p.oid='admin_auth.revoke_lost_key(uuid,bigint,bytea,bytea)'::regprocedure
          AND (p.proowner<>'umnia_admin_migrator'::regrole OR p.prosecdef OR a.grantee<>p.proowner))
    THEN RAISE EXCEPTION 'Unexpected single-key loss function owner, execution mode or privileges'; END IF;
END $verify$;
