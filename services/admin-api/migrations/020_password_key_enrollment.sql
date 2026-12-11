RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- The account profile is selected by the console operator before grant issuance.
CREATE OR REPLACE FUNCTION admin_initial.password_profile(session_digest bytea)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id = p.id)
    FROM admin_initial.enrollment_principal($1) p(id) WHERE p.id IS NOT NULL
$$;
REVOKE ALL ON FUNCTION admin_initial.password_profile(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_initial.password_profile(bytea) TO umnia_admin_initial_redeemer;

CREATE OR REPLACE FUNCTION admin_redemption.password_profile(case_id uuid, session_digest bytea)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id = p.id)
    FROM admin_redemption.recovery_principal($1,$2) p(id) WHERE p.id IS NOT NULL
$$;
REVOKE ALL ON FUNCTION admin_redemption.password_profile(uuid,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.password_profile(uuid,bytea) TO umnia_admin_redeemer;

CREATE OR REPLACE FUNCTION admin_initial.finish_registration(session_digest bytea, challenge_digest bytea,
    credential_id bytea, public_key_cose bytea, sign_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.lock_principal($1);
    receipt bytea;
BEGIN
    IF principal IS NULL OR $3 IS NULL OR octet_length($3) NOT BETWEEN 1 AND 1023
       OR $4 IS NULL OR octet_length($4) NOT BETWEEN 1 AND 1024 OR $5 IS NULL OR $5 NOT BETWEEN 0 AND 4294967295
    THEN RETURN false; END IF;
    PERFORM admin_initial.lock_key($3,$4);
    UPDATE admin_initial.redemptions r SET challenge_digest=NULL,challenge_purpose=NULL,challenge_expires_at=NULL
        WHERE r.session_digest=$1 AND r.challenge_digest=$2 AND r.challenge_purpose='register'
          AND r.challenge_expires_at>clock_timestamp() RETURNING r.grant_digest INTO receipt;
    IF NOT FOUND OR EXISTS (SELECT FROM admin_auth.credentials c WHERE c.credential_id=$3 OR c.public_key_cose=$4)
    THEN RETURN false; END IF;
    INSERT INTO admin_initial.staged_keys(grant_digest,slot,credential_id,public_key_cose,sign_count)
        SELECT receipt,coalesce(max(k.slot),0)+1,$3,$4,$5 FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt
        HAVING count(*) < CASE WHEN EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=principal) THEN 1 ELSE 2 END ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN false; END IF;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,'initial_credential_registered','success',gen_random_uuid());
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_initial.next_proof_key(receipt bytea) RETURNS bytea
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT k.credential_id FROM admin_initial.staged_keys k WHERE k.grant_digest=$1
      AND k.verified_at IS NULL AND k.retired_at IS NULL AND (EXISTS (SELECT FROM admin_initial.redemptions r JOIN admin_signin.password_profiles f ON f.principal_id=r.principal_id WHERE r.grant_digest=$1) OR EXISTS (
        SELECT FROM admin_initial.staged_keys spare WHERE spare.grant_digest=$1 AND spare.slot=2 AND spare.retired_at IS NULL))
    ORDER BY k.slot LIMIT 1
$$;

CREATE OR REPLACE FUNCTION admin_redemption.finish_registration(case_id uuid, session_digest bytea, challenge_digest bytea,
    credential_id bytea, public_key_cose bytea, sign_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    principal := admin_redemption.recovery_principal($1, $2);
    IF principal IS NULL OR $3 IS NULL OR octet_length($3) <> 32
       OR $4 IS NULL OR octet_length($4) NOT BETWEEN 1 AND 1023
       OR $5 IS NULL OR octet_length($5) NOT BETWEEN 1 AND 1024
       OR $6 IS NULL OR $6 NOT BETWEEN 0 AND 4294967295 THEN RETURN false; END IF;

    PERFORM FROM admin_auth.principals p WHERE p.id = principal FOR UPDATE;
    -- Serialize attempts to reuse one canonical public key under different IDs or principals.
    PERFORM pg_advisory_xact_lock(hashtextextended(encode(sha256($5), 'hex'), 0));
    IF admin_redemption.recovery_principal($1, $2) IS DISTINCT FROM principal OR NOT EXISTS (
        SELECT FROM admin_redemption.bindings b WHERE b.principal_id = principal AND b.case_id = $1
            AND b.session_digest = $2 AND b.registration_digest = $3
            AND b.registration_expires_at > clock_timestamp() AND b.spare_credential IS NULL
            AND (b.primary_credential IS NULL OR NOT EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=principal)))
       OR EXISTS (SELECT FROM admin_auth.credentials c WHERE c.public_key_cose = $5)
    THEN RETURN false; END IF;

    INSERT INTO admin_auth.credentials(credential_id, principal_id, public_key_cose, sign_count)
        VALUES ($4, principal, $5, $6) ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN false; END IF;
    UPDATE admin_redemption.bindings b SET registration_digest = NULL, registration_expires_at = NULL,
        primary_credential = coalesce(b.primary_credential, $4),
        spare_credential = CASE WHEN b.primary_credential IS NOT NULL THEN $4 END
        WHERE b.principal_id = principal;
    INSERT INTO admin_auth.audit_events(operator_identity, target_principal_id, action, outcome, correlation_id)
        VALUES (session_user, principal, 'restore_credential_registered', 'success', $1);
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_redemption.next_proof_credential(principal uuid)
RETURNS bytea LANGUAGE sql SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE WHEN main.verified_at IS NULL THEN main.credential_id
                WHEN spare.verified_at IS NULL THEN spare.credential_id END
    FROM admin_redemption.bindings b
    JOIN admin_auth.credentials main ON main.credential_id = b.primary_credential AND main.principal_id = b.principal_id
    LEFT JOIN admin_auth.credentials spare ON spare.credential_id = b.spare_credential AND spare.principal_id = b.principal_id
    WHERE b.principal_id = $1 AND (
        (b.spare_credential IS NULL AND EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=$1))
        OR main.credential_id <> spare.credential_id)
      AND main.revoked_at IS NULL AND spare.revoked_at IS NULL
$$;

CREATE OR REPLACE FUNCTION admin_initial.activate_password_key(session_digest bytea, encoded_hash text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.lock_principal($1);
    receipt bytea;
    staged admin_initial.staged_keys%ROWTYPE;
    finished timestamptz;
BEGIN
    IF principal IS NULL OR $2 IS NULL OR length($2) NOT BETWEEN 60 AND 256
       OR NOT EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=principal AND f.password_hash IS NULL)
    THEN RETURN false; END IF;
    SELECT r.grant_digest INTO STRICT receipt FROM admin_initial.redemptions r WHERE r.session_digest=$1;
    SELECT k.* INTO staged FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt AND k.slot=1
        AND k.verified_at IS NOT NULL AND k.retired_at IS NULL;
    IF NOT FOUND THEN RETURN false; END IF;
    PERFORM admin_initial.lock_key(staged.credential_id,staged.public_key_cose);
    IF admin_initial.enrollment_principal($1) IS DISTINCT FROM principal THEN RETURN false; END IF;
    finished := clock_timestamp();
    DELETE FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt AND k.slot=1;
    INSERT INTO admin_auth.credentials(principal_id,credential_id,public_key_cose,sign_count,verified_at)
        VALUES (principal,staged.credential_id,staged.public_key_cose,staged.sign_count,staged.verified_at);
    INSERT INTO admin_initial.staged_keys(grant_digest,slot,credential_id,public_key_cose,sign_count,verified_at,retired_at)
        VALUES (receipt,1,staged.credential_id,staged.public_key_cose,staged.sign_count,staged.verified_at,finished);
    UPDATE admin_signin.password_profiles SET credential_id=staged.credential_id,password_hash=$2 WHERE principal_id=principal;
    UPDATE admin_auth.principals SET status='active',authorization_version=authorization_version+1 WHERE id=principal;
    UPDATE admin_initial.redemptions r SET activated_version=r.authorization_version+1 WHERE r.grant_digest=receipt;
    UPDATE admin_auth.enrollment_grants g SET revoked_at=finished WHERE g.grant_digest=receipt;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES(session_user,principal,'initial_principal_activated','success',gen_random_uuid());
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_initial.activate_password_key(bytea,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_initial.activate_password_key(bytea,text) TO umnia_admin_initial_redeemer;

CREATE OR REPLACE FUNCTION admin_redemption.set_password_key(case_id uuid, session_digest bytea, encoded_hash text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_redemption.recovery_principal($1,$2);
BEGIN
    IF principal IS NULL OR $3 IS NULL OR length($3) NOT BETWEEN 60 AND 256 THEN RETURN false; END IF;
    PERFORM FROM admin_auth.principals p WHERE p.id=principal FOR UPDATE;
    IF admin_redemption.recovery_principal($1,$2) IS DISTINCT FROM principal THEN RETURN false; END IF;
    UPDATE admin_signin.password_profiles f SET credential_id=c.credential_id,password_hash=$3
        FROM admin_redemption.bindings b JOIN admin_auth.credentials c ON c.credential_id=b.primary_credential
        WHERE f.principal_id=principal AND b.principal_id=principal AND c.principal_id=principal
          AND b.case_id=$1 AND b.session_digest=$2 AND b.spare_credential IS NULL
          AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL AND f.credential_id IS DISTINCT FROM c.credential_id;
    RETURN FOUND;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.set_password_key(uuid,bytea,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.set_password_key(uuid,bytea,text) TO umnia_admin_redeemer;

ALTER TABLE admin_issuance.activations ALTER COLUMN spare_credential DROP NOT NULL;
CREATE OR REPLACE FUNCTION admin_issuance.verified_restore_keys(principal uuid, main_key bytea, spare_key bytea)
RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE WHEN EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=$1) THEN
        $3 IS NULL AND EXISTS (SELECT FROM admin_signin.password_profiles f JOIN admin_auth.credentials c
            ON c.credential_id=f.credential_id AND c.principal_id=f.principal_id WHERE f.principal_id=$1
            AND f.password_hash IS NOT NULL AND c.credential_id=$2 AND c.revoked_at IS NULL AND c.verified_at IS NOT NULL)
        AND (SELECT count(*)=1 FROM admin_auth.credentials c WHERE c.principal_id=$1 AND c.revoked_at IS NULL)
        ELSE admin_issuance.verified_pair($1,$2,$3) END
$$;
REVOKE ALL ON FUNCTION admin_issuance.verified_restore_keys(uuid,bytea,bytea) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_issuance.current_activation(case_id uuid, principal uuid)
RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT FROM admin_issuance.activations a
        JOIN admin_issuance.current_restore r ON r.case_id = a.case_id
        JOIN admin_auth.principals p ON p.id = a.principal_id
        WHERE a.case_id = $1 AND p.id = $2 AND p.status = 'active'
          AND p.authorization_version = a.authorization_version
          AND admin_issuance.verified_restore_keys(p.id, a.primary_credential, a.spare_credential))
$$;

CREATE OR REPLACE FUNCTION admin_recovery.activate_restored_principal(case_id uuid, principal uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    binding admin_redemption.bindings%ROWTYPE;
BEGIN
    PERFORM admin_issuance.lock_activation('umnia_admin_recovery', 'umnia_recover_', session_user);
    IF admin_issuance.current_activation($1,$2) THEN RETURN true; END IF;

    SELECT b.* INTO binding FROM admin_redemption.bindings b
        JOIN admin_auth.principals p ON p.id = b.principal_id
        JOIN admin_issuance.current_restore r ON r.case_id = b.case_id
        JOIN admin_auth.enrollment_grants g ON g.grant_digest = b.grant_digest AND g.principal_id = p.id
        WHERE b.case_id = $1 AND b.principal_id = $2 AND p.status = 'disabled'
          AND p.authorization_version = b.authorization_version
          AND b.session_digest IS NOT NULL AND b.expires_at > clock_timestamp()
          AND g.purpose = 'recover' AND g.consumed_at IS NOT NULL AND g.revoked_at IS NULL
          AND admin_issuance.verified_restore_keys(p.id, b.primary_credential, b.spare_credential);
    IF NOT FOUND THEN RETURN false; END IF;

    -- Transfer ownership of the proven credentials before the normal binding-delete trigger runs.
    UPDATE admin_redemption.bindings SET primary_credential = NULL, spare_credential = NULL WHERE principal_id = $2;
    DELETE FROM admin_redemption.bindings WHERE principal_id = $2;
    UPDATE admin_auth.principals SET status = 'active', authorization_version = authorization_version + 1 WHERE id = $2;
    INSERT INTO admin_issuance.activations(principal_id, case_id, authorization_version, primary_credential, spare_credential)
        VALUES ($2,$1,binding.authorization_version + 1,binding.primary_credential,binding.spare_credential);
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,$2,'restore_principal_activated','success',$1);
    RETURN true;
END $$;

RESET ROLE;
