RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regprocedure('admin_signin.begin_key_replacement(bytea,bytea,bytea)') IS NULL AS install_key_replacement
\gset
\if :install_key_replacement
CREATE TABLE admin_signin.replacement_challenges (
    challenge_digest bytea PRIMARY KEY CHECK (octet_length(challenge_digest)=32),
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    session_digest bytea NOT NULL REFERENCES admin_signin.session_keys(session_digest) ON DELETE CASCADE,
    csrf_digest bytea NOT NULL CHECK (octet_length(csrf_digest)=32),
    authorization_version bigint NOT NULL,
    purpose text NOT NULL CHECK (purpose IN ('authorize','register','prove')),
    surviving_credential bytea NOT NULL REFERENCES admin_auth.credentials(credential_id),
    new_credential bytea REFERENCES admin_auth.credentials(credential_id),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    CHECK ((purpose='prove')=(new_credential IS NOT NULL)),
    CHECK (surviving_credential<>new_credential AND challenge_digest NOT IN (session_digest,csrf_digest)),
    CHECK (issued_at<expires_at AND expires_at<=issued_at+interval '5 minutes')
);
CREATE INDEX replacement_principal_time ON admin_signin.replacement_challenges(principal_id,issued_at);
\endif

-- D1: the survivor is the sole live verified key and at most one pending key exists.
CREATE OR REPLACE FUNCTION admin_signin.replacement_eligible(principal uuid,survivor bytea)
RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT count(*) FILTER (WHERE c.verified_at IS NOT NULL)=1
        AND count(*) FILTER (WHERE c.verified_at IS NOT NULL AND c.credential_id=$2)=1
        AND count(*) FILTER (WHERE c.verified_at IS NULL)<=1
    FROM admin_auth.credentials c WHERE c.principal_id=$1 AND c.revoked_at IS NULL
$$;
REVOKE ALL ON FUNCTION admin_signin.replacement_eligible(uuid,bytea) FROM PUBLIC;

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
    RETURN survivor;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.replacement_key(session_digest bytea,csrf_digest bytea,challenge_digest bytea,credential_id bytea)
RETURNS TABLE(public_key_cose bytea,user_handle bytea,authorization_version bigint)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_key_loss_session($1,$2);
    RETURN QUERY SELECT c.public_key_cose,p.user_handle,p.authorization_version
        FROM admin_signin.replacement_challenges ch JOIN admin_auth.principals p ON p.id=ch.principal_id
        JOIN admin_signin.session_keys k ON k.session_digest=ch.session_digest AND k.credential_id=ch.surviving_credential
        JOIN admin_auth.credentials c ON c.credential_id=$4 AND c.principal_id=p.id AND c.revoked_at IS NULL
        WHERE p.id=principal AND ch.authorization_version=p.authorization_version AND ch.session_digest=$1 AND ch.csrf_digest=$2
          AND ch.challenge_digest=$3 AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp()
          AND ((ch.purpose='authorize' AND c.credential_id=ch.surviving_credential AND c.verified_at IS NOT NULL)
            OR (ch.purpose='prove' AND c.credential_id=ch.new_credential AND c.verified_at IS NULL));
END $$;

-- Deadline for a chained row; NULL once the session can no longer back a new challenge.
CREATE OR REPLACE FUNCTION admin_signin.replacement_deadline(session_digest bytea,next_challenge bytea,issued timestamptz)
RETURNS timestamptz LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT least(s.idle_expires_at,s.expires_at,$3+interval '5 minutes') FROM admin_auth.sessions s
        WHERE s.session_digest=$1 AND s.idle_expires_at>$3 AND s.expires_at>$3
          AND NOT EXISTS (SELECT FROM admin_signin.replacement_challenges ch WHERE ch.challenge_digest=$2)
$$;
REVOKE ALL ON FUNCTION admin_signin.replacement_deadline(bytea,bytea,timestamptz) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_signin.replacement_failure(principal uuid,failure text)
RETURNS void LANGUAGE sql SET search_path = pg_catalog, pg_temp AS $$
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id,reason)
        VALUES (session_user,$1,'admin_key_replacement_proof','failure',gen_random_uuid(),$2)
$$;
REVOKE ALL ON FUNCTION admin_signin.replacement_failure(uuid,text) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_signin.authorize_key_replacement(session_digest bytea,csrf_digest bytea,challenge_digest bytea,
    credential_id bytea,expected_key bytea,expected_version bigint,new_count bigint,next_challenge bytea)
RETURNS TABLE(user_handle bytea,exclude_ids bytea[])
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    challenge admin_signin.replacement_challenges%ROWTYPE;
    credential admin_auth.credentials%ROWTYPE;
    issued timestamptz;
    deadline timestamptz;
    failure text;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_key_loss_session($1,$2);
    IF principal IS NULL THEN RETURN; END IF;
    issued := clock_timestamp();
    UPDATE admin_signin.replacement_challenges ch SET consumed_at=issued
        WHERE ch.principal_id=principal AND ch.session_digest=$1 AND ch.csrf_digest=$2 AND ch.challenge_digest=$3
          AND ch.purpose='authorize' AND ch.consumed_at IS NULL AND ch.expires_at>issued RETURNING ch.* INTO challenge;
    IF NOT FOUND THEN RETURN; END IF;
    SELECT c.* INTO credential FROM admin_auth.credentials c JOIN admin_signin.session_keys k ON k.credential_id=c.credential_id
        WHERE c.credential_id=$4 AND c.credential_id=challenge.surviving_credential AND c.principal_id=principal
          AND k.session_digest=$1 AND c.public_key_cose=$5 AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL;
    IF $8 IS NOT NULL AND octet_length($8)=32 AND $8 NOT IN ($1,$2,$3) THEN
        deadline := admin_signin.replacement_deadline($1,$8,issued);
    END IF;
    IF credential.credential_id IS NULL OR $6 IS DISTINCT FROM challenge.authorization_version
       OR $7 IS NULL OR $7 NOT BETWEEN 0 AND 4294967295 OR deadline IS NULL THEN failure := 'verification failed';
    ELSIF NOT ((credential.sign_count=0 AND $7=0) OR $7>credential.sign_count) THEN failure := 'signature counter did not advance';
    ELSIF NOT admin_signin.replacement_eligible(principal,challenge.surviving_credential) THEN failure := 'credential state changed';
    END IF;
    IF failure IS NOT NULL THEN PERFORM admin_signin.replacement_failure(principal,failure); RETURN; END IF;
    INSERT INTO admin_signin.replacement_challenges(challenge_digest,principal_id,session_digest,csrf_digest,authorization_version,
        purpose,surviving_credential,issued_at,expires_at)
        VALUES ($8,principal,$1,$2,challenge.authorization_version,'register',challenge.surviving_credential,issued,deadline);
    UPDATE admin_auth.credentials c SET sign_count=$7 WHERE c.credential_id=challenge.surviving_credential;
    RETURN QUERY SELECT p.user_handle,ARRAY(SELECT c.credential_id FROM admin_auth.credentials c
            WHERE c.principal_id=principal AND c.verified_at IS NOT NULL ORDER BY c.credential_id)
        FROM admin_auth.principals p WHERE p.id=principal;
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
    -- D4: an earlier pending key from an abandoned ceremony is retired only by a successful register.
    WITH abandoned AS (UPDATE admin_auth.credentials c SET revoked_at=issued
        WHERE c.principal_id=principal AND c.credential_id<>$4 AND c.verified_at IS NULL AND c.revoked_at IS NULL RETURNING c.principal_id)
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        SELECT a.principal_id,a.principal_id,'admin_key_replacement_abandoned','success',gen_random_uuid() FROM abandoned a;
    INSERT INTO admin_signin.replacement_challenges(challenge_digest,principal_id,session_digest,csrf_digest,authorization_version,
        purpose,surviving_credential,new_credential,issued_at,expires_at)
        VALUES ($7,principal,$1,$2,challenge.authorization_version,'prove',challenge.surviving_credential,$4,issued,deadline);
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (principal,principal,'admin_key_replacement_registered','success',gen_random_uuid());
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
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (principal,principal,'admin_key_replacement_verified','success',gen_random_uuid());
    RETURN true;
END $$;

DO $privileges$
DECLARE
    tbl regclass := 'admin_signin.replacement_challenges'::regclass;
    owner_id oid := 'umnia_admin_migrator'::regrole;
    fn record;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c,LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c,LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected key replacement challenge table privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_signin.replacement_eligible(uuid,bytea)'::regprocedure,false),
        ('admin_signin.replacement_deadline(bytea,bytea,timestamptz)'::regprocedure,false),
        ('admin_signin.replacement_failure(uuid,text)'::regprocedure,false),
        ('admin_signin.begin_key_replacement(bytea,bytea,bytea)'::regprocedure,true),
        ('admin_signin.replacement_key(bytea,bytea,bytea,bytea)'::regprocedure,true),
        ('admin_signin.authorize_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bigint,bytea)'::regprocedure,true),
        ('admin_signin.register_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bytea)'::regprocedure,true),
        ('admin_signin.finish_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bigint)'::regprocedure,true)
    ) v(proc,callable) LOOP
        IF fn.callable THEN
            EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',fn.proc);
            EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO umnia_admin_signin',fn.proc);
        END IF;
        IF EXISTS (SELECT FROM pg_proc p,LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE p.oid=fn.proc AND (p.proowner<>owner_id OR (a.grantee<>owner_id
            AND (NOT fn.callable OR a.grantee<>'umnia_admin_signin'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected key replacement function owner or privileges'; END IF;
    END LOOP;
END $privileges$;
