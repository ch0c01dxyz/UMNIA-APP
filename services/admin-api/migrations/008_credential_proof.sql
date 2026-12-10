RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regprocedure('admin_redemption.begin_proof(uuid,bytea,bytea)') IS NULL AS install_proof
\gset
\if :install_proof
ALTER TABLE admin_redemption.bindings
    ADD COLUMN proof_digest bytea CHECK (octet_length(proof_digest) = 32),
    ADD COLUMN proof_credential bytea REFERENCES admin_auth.credentials(credential_id),
    ADD COLUMN proof_expires_at timestamptz,
    ADD CHECK (num_nonnulls(proof_digest, proof_credential, proof_expires_at) IN (0, 3));
\endif

CREATE OR REPLACE FUNCTION admin_redemption.next_proof_credential(principal uuid)
RETURNS bytea LANGUAGE sql SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE WHEN main.verified_at IS NULL THEN main.credential_id
                WHEN spare.verified_at IS NULL THEN spare.credential_id END
    FROM admin_redemption.bindings b
    JOIN admin_auth.credentials main ON main.credential_id = b.primary_credential AND main.principal_id = b.principal_id
    JOIN admin_auth.credentials spare ON spare.credential_id = b.spare_credential AND spare.principal_id = b.principal_id
    WHERE b.principal_id = $1 AND main.credential_id <> spare.credential_id
      AND main.revoked_at IS NULL AND spare.revoked_at IS NULL
$$;
REVOKE ALL ON FUNCTION admin_redemption.next_proof_credential(uuid) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_redemption.begin_proof(case_id uuid, session_digest bytea, challenge_digest bytea)
RETURNS bytea LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    target bytea;
BEGIN
    principal := admin_redemption.recovery_principal($1, $2);
    IF principal IS NULL OR $3 IS NULL OR octet_length($3) <> 32 OR $3 = $2 THEN RETURN NULL; END IF;
    -- Use the same serialization order as registration, reapproval and restore.
    PERFORM FROM admin_auth.principals p WHERE p.id = principal FOR UPDATE;
    IF admin_redemption.recovery_principal($1, $2) IS DISTINCT FROM principal THEN RETURN NULL; END IF;
    target := admin_redemption.next_proof_credential(principal);
    IF target IS NULL THEN RETURN NULL; END IF;
    UPDATE admin_redemption.bindings b SET proof_digest = $3, proof_credential = target,
        proof_expires_at = least(b.expires_at, clock_timestamp() + interval '5 minutes')
        WHERE b.principal_id = principal AND b.case_id = $1 AND b.session_digest = $2
          AND b.expires_at > clock_timestamp() AND b.proof_digest IS DISTINCT FROM $3;
    IF NOT FOUND THEN RETURN NULL; END IF;
    RETURN target;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.begin_proof(uuid,bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.begin_proof(uuid,bytea,bytea) TO umnia_admin_redeemer;

CREATE OR REPLACE FUNCTION admin_redemption.proof_key(case_id uuid, session_digest bytea, challenge_digest bytea, credential_id bytea)
RETURNS TABLE(public_key_cose bytea, user_handle bytea) LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    principal := admin_redemption.recovery_principal($1, $2);
    RETURN QUERY SELECT c.public_key_cose, p.user_handle
        FROM admin_redemption.bindings b JOIN admin_auth.principals p ON p.id = b.principal_id
        JOIN admin_auth.credentials c ON c.credential_id = b.proof_credential
        WHERE b.principal_id = principal AND b.case_id = $1 AND b.session_digest = $2
          AND b.proof_digest = $3 AND b.proof_credential = $4 AND b.proof_expires_at > clock_timestamp()
          AND b.proof_credential = admin_redemption.next_proof_credential(principal);
END $$;
REVOKE ALL ON FUNCTION admin_redemption.proof_key(uuid,bytea,bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.proof_key(uuid,bytea,bytea,bytea) TO umnia_admin_redeemer;

CREATE OR REPLACE FUNCTION admin_redemption.finish_proof(case_id uuid, session_digest bytea, challenge_digest bytea,
    credential_id bytea, new_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    principal := admin_redemption.recovery_principal($1, $2);
    IF principal IS NULL OR $5 IS NULL OR $5 NOT BETWEEN 0 AND 4294967295 THEN RETURN false; END IF;
    PERFORM FROM admin_auth.principals p WHERE p.id = principal FOR UPDATE;
    IF NOT EXISTS (SELECT FROM admin_redemption.proof_key($1,$2,$3,$4)) THEN RETURN false; END IF;
    UPDATE admin_redemption.bindings SET proof_digest = NULL, proof_credential = NULL, proof_expires_at = NULL
        WHERE principal_id = principal;
    UPDATE admin_auth.credentials c SET verified_at = clock_timestamp(), sign_count = $5
        WHERE c.principal_id = principal AND c.credential_id = $4 AND c.verified_at IS NULL AND c.revoked_at IS NULL
          AND ((c.sign_count = 0 AND $5 = 0) OR $5 > c.sign_count);
    IF NOT FOUND THEN
        INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id,reason)
            VALUES (session_user,principal,'restore_credential_proof','failure',$1,'signature counter did not advance');
        RETURN false;
    END IF;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,'restore_credential_verified','success',$1);
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.finish_proof(uuid,bytea,bytea,bytea,bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.finish_proof(uuid,bytea,bytea,bytea,bigint) TO umnia_admin_redeemer;

DO $verify$
DECLARE
    fn record;
BEGIN
    FOR fn IN SELECT * FROM (VALUES
        ('admin_redemption.next_proof_credential(uuid)'::regprocedure, false),
        ('admin_redemption.begin_proof(uuid,bytea,bytea)'::regprocedure, true),
        ('admin_redemption.proof_key(uuid,bytea,bytea,bytea)'::regprocedure, true),
        ('admin_redemption.finish_proof(uuid,bytea,bytea,bytea,bigint)'::regprocedure, true)
    ) v(proc, callable) LOOP
        IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
                   WHERE p.oid = fn.proc AND (p.proowner <> 'umnia_admin_migrator'::regrole OR
                   (a.grantee <> p.proowner AND (NOT fn.callable OR a.grantee <> 'umnia_admin_redeemer'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected proof function owner or privileges'; END IF;
    END LOOP;
END $verify$;
