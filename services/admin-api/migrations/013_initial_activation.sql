RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regprocedure('admin_initial.activate_enrollment(bytea)') IS NULL AS install_initial_activation
\gset
\if :install_initial_activation
ALTER TABLE admin_initial.redemptions ADD COLUMN activated_version bigint
    CHECK (activated_version=authorization_version+1);
\endif

CREATE OR REPLACE FUNCTION admin_initial.activate_enrollment(session_digest bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    receipt admin_initial.redemptions%ROWTYPE;
    staged admin_initial.staged_keys%ROWTYPE;
    promoted_at timestamptz;
BEGIN
    PERFORM admin_initial.require_redeemer();
    -- Start at the same principal lock as registration, proof, reissue and restore.
    SELECT p.id INTO principal FROM admin_initial.redemptions r JOIN admin_auth.principals p ON p.id=r.principal_id
        WHERE r.session_digest=$1 AND r.expires_at>clock_timestamp() FOR UPDATE OF p;
    IF NOT FOUND THEN RETURN false; END IF;
    SELECT r.* INTO receipt FROM admin_initial.redemptions r
        WHERE r.session_digest=$1 AND r.principal_id=principal AND r.expires_at>clock_timestamp();
    IF NOT FOUND THEN RETURN false; END IF;

    IF receipt.activated_version IS NOT NULL THEN
        -- Only confirm the outcome, through the original receipt expiry. Normal
        -- sign-in can advance counters independently after initial activation.
        RETURN EXISTS (SELECT FROM admin_auth.principals p WHERE p.id=principal AND p.status='active'
                       AND p.authorization_version=receipt.activated_version)
            AND (SELECT count(*)=2 FROM admin_auth.credentials c WHERE c.principal_id=principal AND c.revoked_at IS NULL)
            AND (SELECT count(*)=2 FROM admin_initial.staged_keys k JOIN admin_auth.credentials c
                 ON c.credential_id=k.credential_id AND c.public_key_cose=k.public_key_cose
                 WHERE k.grant_digest=receipt.grant_digest AND k.verified_at IS NOT NULL AND k.retired_at IS NOT NULL
                   AND c.principal_id=principal AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL);
    END IF;

    IF admin_initial.enrollment_principal($1) IS DISTINCT FROM principal
       OR (SELECT count(*) FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt.grant_digest
           AND k.verified_at IS NOT NULL AND k.retired_at IS NULL) <> 2
    THEN RETURN false; END IF;
    FOR staged IN SELECT * FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt.grant_digest ORDER BY slot LOOP
        PERFORM admin_initial.lock_key(staged.credential_id,staged.public_key_cose);
    END LOOP;
    promoted_at := clock_timestamp();
    IF receipt.expires_at<=promoted_at OR EXISTS (
        SELECT FROM admin_initial.staged_keys k JOIN admin_auth.credentials c
        ON c.credential_id=k.credential_id OR c.public_key_cose=k.public_key_cose WHERE k.grant_digest=receipt.grant_digest)
    THEN RETURN false; END IF;

    FOR staged IN SELECT * FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt.grant_digest ORDER BY slot LOOP
        -- Transfer one reservation under both key locks. The trigger remains
        -- enabled, and concurrent transactions never see the reservation absent.
        DELETE FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt.grant_digest AND k.slot=staged.slot;
        INSERT INTO admin_auth.credentials(principal_id,credential_id,public_key_cose,sign_count,verified_at)
            VALUES (principal,staged.credential_id,staged.public_key_cose,staged.sign_count,staged.verified_at);
        IF NOT FOUND THEN RAISE EXCEPTION 'Initial credential promotion did not insert a credential'; END IF;
        INSERT INTO admin_initial.staged_keys(grant_digest,slot,credential_id,public_key_cose,sign_count,verified_at,retired_at)
            VALUES (receipt.grant_digest,staged.slot,staged.credential_id,staged.public_key_cose,staged.sign_count,staged.verified_at,promoted_at);
    END LOOP;
    UPDATE admin_auth.principals SET status='active',authorization_version=authorization_version+1 WHERE id=principal;
    UPDATE admin_initial.redemptions r SET activated_version=r.authorization_version+1 WHERE r.grant_digest=receipt.grant_digest;
    UPDATE admin_auth.enrollment_grants g SET revoked_at=promoted_at WHERE g.grant_digest=receipt.grant_digest;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,'initial_principal_activated','success',gen_random_uuid());
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_initial.activate_enrollment(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_initial.activate_enrollment(bytea) TO umnia_admin_initial_redeemer;

DO $verify$ BEGIN
    IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
        WHERE p.oid='admin_initial.activate_enrollment(bytea)'::regprocedure
          AND (p.proowner<>'umnia_admin_migrator'::regrole OR (a.grantee<>p.proowner
          AND (a.grantee<>'umnia_admin_initial_redeemer'::regrole OR a.is_grantable))))
    THEN RAISE EXCEPTION 'Unexpected initial activation function owner or privileges'; END IF;
END $verify$;
