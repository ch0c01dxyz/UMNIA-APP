RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

CREATE OR REPLACE FUNCTION admin_signin.begin_key_replacement(session_digest bytea,csrf_digest bytea,challenge_digest bytea)
RETURNS bytea LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    survivor bytea;
    issued timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    IF $3 IS NULL OR octet_length($3)<>32 OR $3 IN ($1,$2) THEN RETURN NULL; END IF;
    principal := admin_signin.lock_key_loss_session($1,$2);
    IF principal IS NULL THEN RETURN NULL; END IF;
    issued := clock_timestamp();
    DELETE FROM admin_signin.replacement_challenges ch WHERE ch.principal_id=principal AND ch.issued_at<=issued-interval '5 minutes';
    IF (SELECT count(*) FROM admin_signin.replacement_challenges ch WHERE ch.principal_id=principal AND ch.purpose='authorize'
        AND ch.issued_at>issued-interval '1 minute')>=5 THEN RETURN NULL; END IF;
    INSERT INTO admin_signin.replacement_challenges(challenge_digest,principal_id,session_digest,csrf_digest,authorization_version,
        purpose,surviving_credential,issued_at,expires_at)
        SELECT $3,principal,$1,$2,s.authorization_version,'authorize',k.credential_id,issued,
            least(s.idle_expires_at,s.expires_at,issued+interval '5 minutes')
        FROM admin_auth.sessions s JOIN admin_signin.session_keys k ON k.session_digest=s.session_digest
        WHERE s.session_digest=$1 AND s.idle_expires_at>issued AND s.expires_at>issued
          AND admin_signin.replacement_eligible(principal,k.credential_id)
        ON CONFLICT DO NOTHING RETURNING surviving_credential INTO survivor;
    IF NOT FOUND THEN RETURN NULL; END IF;
    -- The latest options win across every tab and browser of the principal.
    UPDATE admin_signin.replacement_challenges ch SET consumed_at=issued
        WHERE ch.principal_id=principal AND ch.challenge_digest<>$3 AND ch.consumed_at IS NULL;
    -- L2: an active principal holding a session can only have live unverified keys from an earlier replacement
    -- (recovery needs a disabled principal, activation a verified pair, and initial keys are verified or staged).
    -- Every open row was just consumed, so such a key can never be proven and is retired here.
    WITH abandoned AS (UPDATE admin_auth.credentials c SET revoked_at=issued
        WHERE c.principal_id=principal AND c.verified_at IS NULL AND c.revoked_at IS NULL RETURNING c.principal_id)
    INSERT INTO admin_auth.audit_events(operator_identity,actor_principal_id,target_principal_id,action,outcome,correlation_id)
        SELECT session_user,a.principal_id,a.principal_id,'admin_key_replacement_abandoned','success',gen_random_uuid() FROM abandoned a;
    RETURN survivor;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.register_key_replacement(session_digest bytea,csrf_digest bytea,challenge_digest bytea,
    credential_id bytea,public_key_cose bytea,sign_count bigint,next_challenge bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    challenge admin_signin.replacement_challenges%ROWTYPE;
    issued timestamptz;
    deadline timestamptz;
    failure text;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_key_loss_session($1,$2);
    IF principal IS NULL THEN RETURN false; END IF;
    issued := clock_timestamp();
    UPDATE admin_signin.replacement_challenges ch SET consumed_at=issued
        WHERE ch.principal_id=principal AND ch.session_digest=$1 AND ch.csrf_digest=$2 AND ch.challenge_digest=$3
          AND ch.purpose='register' AND ch.consumed_at IS NULL AND ch.expires_at>issued RETURNING ch.* INTO challenge;
    IF NOT FOUND THEN RETURN false; END IF;
    IF $7 IS NOT NULL AND octet_length($7)=32 AND $7 NOT IN ($1,$2,$3) THEN
        deadline := admin_signin.replacement_deadline($1,$7,issued);
    END IF;
    IF $4 IS NULL OR octet_length($4) NOT BETWEEN 1 AND 1023 OR $5 IS NULL OR octet_length($5) NOT BETWEEN 1 AND 1024
       OR $6 IS NULL OR $6 NOT BETWEEN 0 AND 4294967295 OR deadline IS NULL THEN failure := 'verification failed';
    ELSIF NOT admin_signin.replacement_eligible(principal,challenge.surviving_credential) THEN failure := 'credential state changed';
    ELSE
        -- Same public-key then ID advisory order as recovery and initial registration.
        PERFORM admin_initial.lock_key($4,$5);
        IF EXISTS (SELECT FROM admin_auth.credentials c WHERE c.credential_id=$4 OR c.public_key_cose=$5) THEN
            failure := 'credential already registered';
        ELSE
            -- reserve_admin_key silently skips keys that are staged for initial activation.
            INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,sign_count)
                VALUES ($4,principal,$5,$6) ON CONFLICT DO NOTHING;
            IF NOT FOUND THEN failure := 'credential already registered'; END IF;
        END IF;
    END IF;
    IF failure IS NOT NULL THEN PERFORM admin_signin.replacement_failure(principal,failure); RETURN false; END IF;
    -- D4: begin already retires abandoned pending keys; this also catches one added in the middle of a ceremony.
    WITH abandoned AS (UPDATE admin_auth.credentials c SET revoked_at=issued
        WHERE c.principal_id=principal AND c.credential_id<>$4 AND c.verified_at IS NULL AND c.revoked_at IS NULL RETURNING c.principal_id)
    INSERT INTO admin_auth.audit_events(operator_identity,actor_principal_id,target_principal_id,action,outcome,correlation_id)
        SELECT session_user,a.principal_id,a.principal_id,'admin_key_replacement_abandoned','success',gen_random_uuid() FROM abandoned a;
    INSERT INTO admin_signin.replacement_challenges(challenge_digest,principal_id,session_digest,csrf_digest,authorization_version,
        purpose,surviving_credential,new_credential,issued_at,expires_at)
        VALUES ($7,principal,$1,$2,challenge.authorization_version,'prove',challenge.surviving_credential,$4,issued,deadline);
    INSERT INTO admin_auth.audit_events(operator_identity,actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,principal,'admin_key_replacement_registered','success',gen_random_uuid());
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.finish_key_replacement(session_digest bytea,csrf_digest bytea,challenge_digest bytea,
    credential_id bytea,expected_key bytea,expected_version bigint,new_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    challenge admin_signin.replacement_challenges%ROWTYPE;
    credential admin_auth.credentials%ROWTYPE;
    verified timestamptz;
    failure text;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_key_loss_session($1,$2);
    IF principal IS NULL THEN RETURN false; END IF;
    verified := clock_timestamp();
    UPDATE admin_signin.replacement_challenges ch SET consumed_at=verified
        WHERE ch.principal_id=principal AND ch.session_digest=$1 AND ch.csrf_digest=$2 AND ch.challenge_digest=$3
          AND ch.purpose='prove' AND ch.consumed_at IS NULL AND ch.expires_at>verified RETURNING ch.* INTO challenge;
    IF NOT FOUND THEN RETURN false; END IF;
    SELECT c.* INTO credential FROM admin_auth.credentials c
        WHERE c.credential_id=$4 AND c.credential_id=challenge.new_credential AND c.principal_id=principal
          AND c.public_key_cose=$5 AND c.verified_at IS NULL AND c.revoked_at IS NULL;
    IF credential.credential_id IS NULL OR $6 IS DISTINCT FROM challenge.authorization_version
       OR $7 IS NULL OR $7 NOT BETWEEN 0 AND 4294967295 THEN failure := 'verification failed';
    ELSIF NOT ((credential.sign_count=0 AND $7=0) OR $7>credential.sign_count) THEN failure := 'signature counter did not advance';
    ELSIF NOT admin_signin.replacement_eligible(principal,challenge.surviving_credential) THEN failure := 'credential state changed';
    END IF;
    IF failure IS NOT NULL THEN PERFORM admin_signin.replacement_failure(principal,failure); RETURN false; END IF;
    -- D5: one transaction; a broken pair invariant or a failed audit write rolls everything back.
    UPDATE admin_auth.credentials c SET verified_at=verified,sign_count=$7 WHERE c.credential_id=challenge.new_credential;
    IF NOT admin_issuance.verified_pair(principal,challenge.surviving_credential,challenge.new_credential) THEN
        RAISE EXCEPTION 'Replacement key pair invariant failed';
    END IF;
    UPDATE admin_auth.principals p SET authorization_version=p.authorization_version+1 WHERE p.id=principal;
    UPDATE admin_auth.sessions s SET revoked_at=verified WHERE s.principal_id=principal AND s.revoked_at IS NULL;
    INSERT INTO admin_auth.audit_events(operator_identity,actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,principal,'admin_key_replacement_verified','success',gen_random_uuid());
    RETURN true;
END $$;

DO $privileges$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    fn regprocedure;
BEGIN
    FOREACH fn IN ARRAY ARRAY[
        'admin_signin.begin_key_replacement(bytea,bytea,bytea)'::regprocedure,
        'admin_signin.register_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bytea)'::regprocedure,
        'admin_signin.finish_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bigint)'::regprocedure
    ] LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',fn);
        EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO umnia_admin_signin',fn);
        IF NOT EXISTS (SELECT FROM pg_proc p WHERE p.oid=fn AND p.proowner=owner_id AND p.prosecdef)
           OR EXISTS (SELECT FROM pg_proc p,LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE p.oid=fn AND a.grantee<>owner_id AND (a.grantee<>'umnia_admin_signin'::regrole OR a.is_grantable))
        THEN RAISE EXCEPTION 'Unexpected key replacement function owner or privileges'; END IF;
    END LOOP;
END $privileges$;
